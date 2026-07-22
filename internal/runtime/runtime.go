// Package runtime wires every Sentinel subsystem into one running App.
package runtime

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	"go.etcd.io/etcd/server/v3/embed"
	"go.uber.org/zap"

	"github.com/saraganabavank/sentinel/internal/admission"
	"github.com/saraganabavank/sentinel/internal/apiserver"
	"github.com/saraganabavank/sentinel/internal/audit"
	"github.com/saraganabavank/sentinel/internal/auth"
	"github.com/saraganabavank/sentinel/internal/cache"
	"github.com/saraganabavank/sentinel/internal/classifier"
	"github.com/saraganabavank/sentinel/internal/config"
	"github.com/saraganabavank/sentinel/internal/controllers"
	"github.com/saraganabavank/sentinel/internal/dataplane"
	"github.com/saraganabavank/sentinel/internal/gitbackup"
	"github.com/saraganabavank/sentinel/internal/llm"
	"github.com/saraganabavank/sentinel/internal/masking"
	"github.com/saraganabavank/sentinel/internal/mcp"
	"github.com/saraganabavank/sentinel/internal/pii"
	"github.com/saraganabavank/sentinel/internal/pki"
	"github.com/saraganabavank/sentinel/internal/policy"
	"github.com/saraganabavank/sentinel/internal/rbac"
	"github.com/saraganabavank/sentinel/internal/resource"
	"github.com/saraganabavank/sentinel/internal/storage"
	"github.com/saraganabavank/sentinel/internal/tokenizer"
	"github.com/saraganabavank/sentinel/internal/tools"
)

// serverCertValidity is shorter than a CA's (see internal/pki's
// caValidity): a listener cert is cheap to regenerate (just delete
// server.crt/server.key under tls.ca-dir and restart), unlike rotating the
// CA itself, which requires re-issuing every client certificate that trusts it.
const serverCertValidity = 2 * 365 * 24 * time.Hour

// localProviderName is a synthetic, always-available planner fallback used
// only when a request doesn't select a provider (e.g. a direct API caller,
// or tests). It's seeded straight into the ProviderCache, never through
// etcd, and is deliberately not exposed via `sentinelctl get providers` —
// real providers are applied as LLMProvider resources and selected by name.
const localProviderName = "local"

type App struct {
	Server    *apiserver.HTTPServer
	Manager   *controllers.Manager
	JWT       *auth.Manager
	Storage   storage.Client
	AuditSink *audit.MemorySink
	Logger    *zap.Logger
	Config    config.Config
	NATSConn  *nats.Conn
	// MLDetector is the PII Layer 2 detector (nil unless
	// cfg.PII.GLiNEREndpoint is set) — held here only so Close can release
	// its gRPC connection, the same "check if this thing knows how to close
	// itself" pattern already used for Storage below.
	MLDetector pii.MLDetector
	// EmbeddedEtcd is non-nil only when cfg.Etcd.Embedded is set — the
	// in-process etcd server backing Storage in that mode (see
	// storage.StartEmbedded). Held here so Close can shut it down after
	// the client connection to it (Storage) is closed first.
	EmbeddedEtcd *embed.Etcd
	// CACertPEM/CAKeyPEM are non-nil only when cfg.TLS.Enabled -- the same
	// CA material the server's own listener certificate was signed with
	// (see ensureCA), exposed so main.go's writeClientConfig can sign a
	// bootstrap admin client certificate with pki.SignCert. Never written
	// anywhere by this package other than tls.ca-dir/ca.key on disk.
	CACertPEM []byte
	CAKeyPEM  []byte

	stopBackground context.CancelFunc
}

func Build(ctx context.Context, cfg config.Config) (*App, error) {
	if err := config.Validate(cfg); err != nil {
		return nil, err
	}
	logger, err := zap.NewProduction()
	if err != nil {
		return nil, err
	}

	// The controller manager goroutine and the embedded-etcd backup loop
	// below both need a lifetime tied to the App, not to whatever context
	// the caller passed in (main.go passes a signal-aware context, but
	// e.g. tests pass context.Background()) — created here, up front, so
	// Close() can cancel it regardless of which of those two ever actually
	// gets started.
	backgroundCtx, stopBackground := context.WithCancel(context.Background())
	var embeddedEtcd *embed.Etcd
	// ok flips true only at the very end, right before the successful
	// return -- every other return in this function is an error path, and
	// this defer makes sure none of them leaks the background context or
	// the embedded etcd server (started, potentially, several steps before
	// Build can actually fail later on for an unrelated reason).
	ok := false
	defer func() {
		if ok {
			return
		}
		stopBackground()
		if embeddedEtcd != nil {
			embeddedEtcd.Close()
		}
	}()

	endpoints := append([]string(nil), cfg.Etcd.Endpoints...)
	if cfg.Etcd.Embedded {
		// A real etcd server running in-process (go.etcd.io/etcd/server/v3/
		// embed) — the same "no external etcd required" approach k3s uses.
		// Its client URL is what the storage.EtcdClient built below
		// connects to, exactly as if it were an external cluster: nothing
		// downstream of storageClient needs to know or care that it's
		// embedded.
		e, err := storage.StartEmbedded(ctx, storage.EmbeddedOptions{
			DataDir:   cfg.Etcd.DataDir,
			ClientURL: cfg.Etcd.ClientURL,
			PeerURL:   cfg.Etcd.PeerURL,
		})
		if err != nil {
			return nil, fmt.Errorf("start embedded etcd: %w", err)
		}
		embeddedEtcd = e
		endpoints = []string{cfg.Etcd.ClientURL}
	}

	var storageClient storage.Client = storage.NewMemoryClient()
	if len(endpoints) > 0 {
		etcdClient, err := storage.NewEtcdClient(ctx, storage.EtcdOptions{
			Endpoints:   endpoints,
			Username:    cfg.Etcd.Username,
			Password:    cfg.Etcd.Password,
			DialTimeout: time.Duration(cfg.Etcd.DialTimeoutSeconds) * time.Second,
			Prefix:      cfg.Etcd.Prefix,
		})
		if err != nil {
			return nil, err
		}
		storageClient = etcdClient
		// Snapshot backups run against whichever etcd Endpoints ends up
		// pointing at (embedded or external) — see storage.BackupManager's
		// doc comment for why this mirrors `etcdctl snapshot save` rather
		// than being embedded-only. Disabled (BackupDir empty) by default.
		if cfg.Etcd.BackupDir != "" {
			backups := storage.NewBackupManager(
				etcdClient,
				cfg.Etcd.BackupDir,
				time.Duration(cfg.Etcd.BackupIntervalSeconds)*time.Second,
				cfg.Etcd.BackupRetain,
			).WithErrorHandler(func(err error) {
				logger.Error("etcd snapshot backup failed", zap.Error(err))
			})
			go backups.Run(backgroundCtx)
		}
	}
	typedStore := storage.NewTypedStore(storageClient)

	if cfg.GitBackup.Enabled {
		token, err := readGitBackupTokenFile(cfg.GitBackup.TokenFile)
		if err != nil {
			return nil, fmt.Errorf("read git-backup token file: %w", err)
		}
		restored, err := gitbackup.RestoreIfEmpty(ctx, typedStore, gitbackup.RestoreOptions{
			RepoURL:  cfg.GitBackup.RepoURL,
			Branch:   cfg.GitBackup.Branch,
			Path:     cfg.GitBackup.Path,
			Username: cfg.GitBackup.Username,
			Token:    token,
		}, logger)
		if err != nil {
			return nil, fmt.Errorf("git-backup restore: %w", err)
		}
		if restored && logger != nil {
			logger.Info("git-backup restore completed on empty startup", zap.String("repo", cfg.GitBackup.RepoURL))
		}
	}

	// "default" stands in for the native (non-MCP) tool registry's implicit
	// datasource: native tools are never tagged with a real datasource by
	// the planner (only MCP-discovered tools are), so the permission engine
	// falls back to scanning every datasource a role can reach when it sees
	// an empty datasource — "default" is what that scan matches here.
	defaultPolicies := []policy.PolicyDocument{
		{Role: "support", AllowedDataSources: []policy.DataSourceAccess{{Name: "default", AllowedTools: []string{"SearchTransactions"}}}},
		{Role: "auditor", AllowedDataSources: []policy.DataSourceAccess{{Name: "default", AllowedTools: []string{"SearchTransactions"}}}},
	}
	// Seed the same defaults into the in-memory engine/authorizer AND into
	// etcd (idempotently): the in-memory seed makes the admission chain
	// correct the instant Build returns, so the first request never races
	// PolicyController's async initial reconcile; the etcd seed is what
	// that reconcile then converges to (a no-op once it catches up), and
	// it's what makes the defaults visible/editable via `sentinelctl get
	// policies` instead of being an invisible Go-literal.
	masker := masking.DefaultEngine()
	policyEngine := policy.NewMemoryEngine(defaultPolicies)
	authorizer := rbac.NewMemoryAuthorizer(typedStore, []string{"support", "auditor"})
	if err := seedDefaultPolicies(ctx, typedStore, defaultPolicies); err != nil {
		return nil, err
	}
	// piiEngine holds every reconciled PIIPolicy resource's rules, consulted
	// by both entityExtractor (input-side vaulting) and masking's
	// package-level free-text sweep (output-side redact/mask/hash) below —
	// see internal/pii's package doc for why Action only applies on the
	// output side.
	piiEngine := pii.NewMemoryEngine()
	masking.UsePIIEngine(piiEngine)

	jwtManager := auth.NewManager(cfg.JWT.SecretRef, cfg.JWT.Issuer, cfg.JWT.Audience, time.Duration(cfg.JWT.TTLSeconds)*time.Second)
	toolRegistry := tools.NewMemoryRegistry()
	fakeDB := tools.DefaultFakePostgres(time.Now().UTC())
	if err := toolRegistry.Register(tools.NewSearchTransactionsTool(fakeDB)); err != nil {
		return nil, err
	}

	providerCache := cache.NewProviderCache()
	providerCache.Set(localProviderName, &cache.ProviderEntry{
		Spec:      resource.LLMProviderSpec{Provider: "local-rule-based"},
		Provider:  llm.NewLocalProvider(),
		Healthy:   true,
		CheckedAt: time.Now().UTC(),
	})
	datasourceCache := cache.NewDatasourceCache()
	mcpRegistry := mcp.NewRegistry()

	promptBuilder := dataplane.NewDefaultPromptBuilder(masker)
	planner := dataplane.NewLLMPlanner(providerCache, localProviderName, toolRegistry.List()).WithMCP(mcpRegistry, policyEngine)
	permissions := dataplane.NewPolicyPermissionEngine(policyEngine)
	executor := dataplane.NewRegistryExecutor(toolRegistry).WithMCP(mcpRegistry)
	// SentinelMCPServer wraps the executor so every grounded/hybrid tool
	// call is detokenized (real values back in, inside this process only)
	// immediately before it leaves toward a data provider, and masked
	// immediately on the way back — see internal/dataplane/gateway.go.
	tokenizingExecutor := dataplane.NewSentinelMCPServer(executor)
	responseBuilder := dataplane.NewDefaultResponseBuilder()
	queryClassifier := classifier.NewHybridClassifier(nil, logger)
	// entityExtractor's LLM layer (contextual entities like customer names)
	// has no model wired in yet, same known limitation as queryClassifier
	// above — Layer 1 (pattern matching: account numbers, SSNs, cards,
	// IBANs, PANs, IFSCs, phone numbers, emails) is always active. Its ML
	// layer (contextual entities driven by RuleML PIIPolicy rules, e.g.
	// person/address) is wired to a GLiNER service when configured; empty
	// cfg.PII.GLiNEREndpoint leaves it nil, the same "optional enhancement"
	// contract as the LLM layer.
	var mlDetector pii.MLDetector
	if cfg.PII.GLiNEREndpoint != "" {
		client, err := pii.NewGLiNERClient(cfg.PII.GLiNEREndpoint, time.Duration(cfg.PII.GLiNERTimeoutMillis)*time.Millisecond)
		if err != nil {
			return nil, fmt.Errorf("gliner client: %w", err)
		}
		mlDetector = client
	}
	entityExtractor := tokenizer.NewExtractor(nil, logger).UsePIIEngine(piiEngine).UseMLDetector(mlDetector)
	// Same Extractor instance as the input-side WithTokenizer call below, so
	// a value tokenized in the query and one tokenized in the response it
	// produced share one request vault and collapse to the same token when
	// they're the same real value -- see DefaultResponseBuilder's doc
	// comment in internal/dataplane/service.go.
	responseBuilder.WithTokenizer(entityExtractor)
	dataService := dataplane.NewService(promptBuilder, planner, permissions, tokenizingExecutor, responseBuilder).
		WithClassifier(queryClassifier).
		WithTokenizer(entityExtractor)
	admissionChain := admission.NewChain(
		admission.NewAuthHandler(jwtManager),
		admission.NewAuthorizationHandler(authorizer),
		admission.NewPolicyHandler(policyEngine),
		admission.NewRateLimitHandler(admission.NewMemoryRateLimiter(cfg.RateLimit.RequestsPerMinute, time.Minute)),
		admission.NewPIIScannerHandler(),
		admission.NewPromptBuilderHandler(masker, toolNames(toolRegistry.List())),
	)

	var natsConn *nats.Conn
	if cfg.NATS.URL != "" {
		natsConn, err = nats.Connect(cfg.NATS.URL)
		if err != nil {
			return nil, err
		}
	}
	auditMemory := audit.NewMemorySink()
	sinks := []audit.Sink{audit.NewStorageSink(typedStore), auditMemory}
	if natsConn != nil {
		sinks = append(sinks, audit.NewNATSSink(natsConn, cfg.NATS.SubjectPrefix))
	}
	auditBus := audit.NewBus(sinks...)

	var tlsConfig *tls.Config
	var caCertPEM, caKeyPEM []byte
	if cfg.TLS.Enabled {
		caCertPEM, caKeyPEM, err = ensureCA(cfg.TLS.CADir)
		if err != nil {
			return nil, fmt.Errorf("prepare TLS CA: %w", err)
		}
		host, _, splitErr := net.SplitHostPort(cfg.Server.Address)
		if splitErr != nil {
			host = cfg.Server.Address
		}
		serverCert, err := ensureServerCert(cfg.TLS.CADir, caCertPEM, caKeyPEM, host)
		if err != nil {
			return nil, fmt.Errorf("prepare TLS server certificate: %w", err)
		}
		caPool := x509.NewCertPool()
		if !caPool.AppendCertsFromPEM(caCertPEM) {
			return nil, errors.New("parse TLS CA certificate for client trust pool")
		}
		// RequireAndVerifyClientCert is mandatory by design (per the mTLS
		// decision this implements) -- there is no bearer-token fallback
		// once tls.enabled is set. See internal/apiserver's authenticate().
		tlsConfig = &tls.Config{
			Certificates: []tls.Certificate{serverCert},
			ClientAuth:   tls.RequireAndVerifyClientCert,
			ClientCAs:    caPool,
		}
	}

	server := apiserver.NewHTTPServer(apiserver.Config{Address: cfg.Server.Address, UIDir: cfg.Server.UIDir, TLS: tlsConfig}, admissionChain, dataService, auditBus, typedStore, jwtManager, mcpRegistry, logger)

	manager := controllers.NewManager(controllers.ManagerOptions{
		Store:                typedStore,
		ProviderCache:        providerCache,
		DatasourceCache:      datasourceCache,
		MCPRegistry:          mcpRegistry,
		PolicyEngine:         policyEngine,
		Authorizer:           authorizer,
		PIIEngine:            piiEngine,
		GitBackupWorkDirRoot: cfg.GitBackup.WorkDirRoot,
		NATSConn:             natsConn,
		AuditSubject:         cfg.NATS.SubjectPrefix,
		Logger:               logger,
	})
	// The manager's lifetime is owned by the App, not by whatever context
	// the caller passed into Build (main.go passes a signal-aware context,
	// but e.g. tests pass context.Background()); Close() cancels
	// backgroundCtx (created up front, alongside embedded etcd/backups
	// above) explicitly so the controllers' goroutines never outlive the App.
	go func() {
		if err := manager.Run(backgroundCtx); err != nil && logger != nil {
			logger.Error("controller manager stopped with error", zap.Error(err))
		}
	}()

	ok = true
	return &App{
		Server:         server,
		Manager:        manager,
		JWT:            jwtManager,
		Storage:        storageClient,
		AuditSink:      auditMemory,
		Logger:         logger,
		Config:         cfg,
		NATSConn:       natsConn,
		MLDetector:     mlDetector,
		EmbeddedEtcd:   embeddedEtcd,
		CACertPEM:      caCertPEM,
		CAKeyPEM:       caKeyPEM,
		stopBackground: stopBackground,
	}, nil
}

// ensureCA loads the CA cert/key from dir, generating and persisting a new
// self-signed CA there (via pki.GenerateCA) if either file is missing --
// the CA has to be created once, unlike e.g. the embedded etcd data dir,
// which etcd itself populates on first run.
func ensureCA(dir string) (certPEM, keyPEM []byte, err error) {
	certPath := filepath.Join(dir, "ca.crt")
	keyPath := filepath.Join(dir, "ca.key")
	if existingCert, certErr := os.ReadFile(certPath); certErr == nil {
		if existingKey, keyErr := os.ReadFile(keyPath); keyErr == nil {
			return existingCert, existingKey, nil
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, fmt.Errorf("create tls.ca-dir %q: %w", dir, err)
	}
	certPEM, keyPEM, err = pki.GenerateCA()
	if err != nil {
		return nil, nil, err
	}
	if err := os.WriteFile(certPath, certPEM, 0o644); err != nil {
		return nil, nil, fmt.Errorf("write %s: %w", certPath, err)
	}
	// 0o600: this is the CA's own private key -- anyone who can read it can
	// mint a certificate for any identity (see cmd/sentinelctl's
	// `serviceaccounts issue-credential`, which needs exactly this file).
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		return nil, nil, fmt.Errorf("write %s: %w", keyPath, err)
	}
	return certPEM, keyPEM, nil
}

// ensureServerCert loads (or generates and persists, signed by the CA) the
// server's own TLS listener certificate -- the one presented to every
// connecting client during the TLS handshake, distinct from the client
// certificates ServiceAccounts authenticate with.
func ensureServerCert(dir string, caCertPEM, caKeyPEM []byte, host string) (tls.Certificate, error) {
	certPath := filepath.Join(dir, "server.crt")
	keyPath := filepath.Join(dir, "server.key")
	if certPEM, certErr := os.ReadFile(certPath); certErr == nil {
		if keyPEM, keyErr := os.ReadFile(keyPath); keyErr == nil {
			if cert, err := tls.X509KeyPair(certPEM, keyPEM); err == nil {
				return cert, nil
			}
		}
	}
	sans := []string{"localhost", "127.0.0.1"}
	if host != "" {
		sans = append(sans, host)
	}
	certPEM, keyPEM, err := pki.SignCert(caCertPEM, caKeyPEM, "sentinel-server", serverCertValidity, x509.ExtKeyUsageServerAuth, sans...)
	if err != nil {
		return tls.Certificate{}, err
	}
	if err := os.WriteFile(certPath, certPEM, 0o644); err != nil {
		return tls.Certificate{}, fmt.Errorf("write %s: %w", certPath, err)
	}
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		return tls.Certificate{}, fmt.Errorf("write %s: %w", keyPath, err)
	}
	return tls.X509KeyPair(certPEM, keyPEM)
}

// readGitBackupTokenFile reads cfg.GitBackup.TokenFile if set, trimmed of
// surrounding whitespace/newline (the same forgiving convention as reading
// a Kubernetes-style mounted secret file) -- an empty TokenFile is valid
// too, meaning an unauthenticated restore (a public repo, or a local
// file:// remote).
func readGitBackupTokenFile(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

// seedDefaultPolicies writes the default policy set to etcd if a policy of
// that name doesn't already exist, so a fresh install gets working defaults
// without ever clobbering policies a user has since edited via `sentinelctl apply`.
func seedDefaultPolicies(ctx context.Context, store *storage.TypedStore, docs []policy.PolicyDocument) error {
	for _, doc := range docs {
		name := doc.Role + "-policy"
		if _, err := store.GetPolicy(ctx, name); err == nil {
			continue
		}
		access := make([]resource.DataSourceAccess, 0, len(doc.AllowedDataSources))
		for _, ds := range doc.AllowedDataSources {
			access = append(access, resource.DataSourceAccess{
				Name:         ds.Name,
				AllowedTools: append([]string(nil), ds.AllowedTools...),
				DeniedTools:  append([]string(nil), ds.DeniedTools...),
			})
		}
		if err := store.PutPolicy(ctx, &resource.Policy{
			TypeMeta: resource.TypeMeta{APIVersion: "sentinel.io/v1", Kind: "Policy"},
			Metadata: resource.ObjectMeta{Name: name},
			Spec: resource.PolicySpec{
				Role:               doc.Role,
				AllowedDataSources: access,
			},
		}); err != nil {
			return err
		}
	}
	return nil
}

func toolNames(registry []tools.Tool) []string {
	names := make([]string, 0, len(registry))
	for _, tool := range registry {
		names = append(names, tool.Name())
	}
	return names
}

func (a *App) Close(ctx context.Context) error {
	if a == nil {
		return nil
	}
	if a.stopBackground != nil {
		a.stopBackground()
	}
	if a.NATSConn != nil {
		a.NATSConn.Close()
	}
	if closer, ok := a.MLDetector.(interface{ Close() error }); ok {
		_ = closer.Close()
	}
	if closer, ok := a.Storage.(interface{ Close() error }); ok {
		_ = closer.Close()
	}
	// Stopped only after the client connection above (a.Storage) is
	// closed, so the embedded server isn't torn down out from under a
	// live in-process client.
	if a.EmbeddedEtcd != nil {
		a.EmbeddedEtcd.Close()
	}
	if a.Logger != nil {
		_ = a.Logger.Sync()
	}
	if a.Server != nil {
		if stopErr := a.Server.Stop(ctx); stopErr != nil {
			return stopErr
		}
	}
	return nil
}
