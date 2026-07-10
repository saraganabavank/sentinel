// Package runtime wires every Sentinel subsystem into one running App.
package runtime

import (
	"context"
	"fmt"
	"time"

	"github.com/nats-io/nats.go"
	"go.uber.org/zap"

	"github.com/example/sentinel/internal/admission"
	"github.com/example/sentinel/internal/apiserver"
	"github.com/example/sentinel/internal/audit"
	"github.com/example/sentinel/internal/auth"
	"github.com/example/sentinel/internal/cache"
	"github.com/example/sentinel/internal/classifier"
	"github.com/example/sentinel/internal/config"
	"github.com/example/sentinel/internal/controllers"
	"github.com/example/sentinel/internal/dataplane"
	"github.com/example/sentinel/internal/llm"
	"github.com/example/sentinel/internal/masking"
	"github.com/example/sentinel/internal/mcp"
	"github.com/example/sentinel/internal/pii"
	"github.com/example/sentinel/internal/policy"
	"github.com/example/sentinel/internal/rbac"
	"github.com/example/sentinel/internal/resource"
	"github.com/example/sentinel/internal/storage"
	"github.com/example/sentinel/internal/tokenizer"
	"github.com/example/sentinel/internal/tools"
)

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
	var storageClient storage.Client = storage.NewMemoryClient()
	if len(cfg.Etcd.Endpoints) > 0 {
		etcdClient, err := storage.NewEtcdClient(ctx, storage.EtcdOptions{
			Endpoints:   append([]string(nil), cfg.Etcd.Endpoints...),
			Username:    cfg.Etcd.Username,
			Password:    cfg.Etcd.Password,
			DialTimeout: time.Duration(cfg.Etcd.DialTimeoutSeconds) * time.Second,
			Prefix:      cfg.Etcd.Prefix,
		})
		if err != nil {
			return nil, err
		}
		storageClient = etcdClient
	}
	typedStore := storage.NewTypedStore(storageClient)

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
	authorizer := rbac.NewMemoryAuthorizer([]string{"support", "auditor"})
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
	toolCache := cache.NewToolCache()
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

	server := apiserver.NewHTTPServer(apiserver.Config{Address: cfg.Server.Address, UIDir: cfg.Server.UIDir}, admissionChain, dataService, auditBus, typedStore, jwtManager, mcpRegistry, logger)

	manager := controllers.NewManager(controllers.ManagerOptions{
		Store:           typedStore,
		ProviderCache:   providerCache,
		DatasourceCache: datasourceCache,
		ToolCache:       toolCache,
		MCPRegistry:     mcpRegistry,
		PolicyEngine:    policyEngine,
		Authorizer:      authorizer,
		PIIEngine:       piiEngine,
		NATSConn:        natsConn,
		AuditSubject:    cfg.NATS.SubjectPrefix,
		Logger:          logger,
	})
	// The manager's lifetime is owned by the App, not by whatever context
	// the caller passed into Build (main.go passes a signal-aware context,
	// but e.g. tests pass context.Background()); Close() cancels this
	// explicitly so the controllers' goroutines never outlive the App.
	backgroundCtx, stopBackground := context.WithCancel(context.Background())
	go func() {
		if err := manager.Run(backgroundCtx); err != nil && logger != nil {
			logger.Error("controller manager stopped with error", zap.Error(err))
		}
	}()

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
		stopBackground: stopBackground,
	}, nil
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
