package main

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"go.uber.org/zap"

	"github.com/saraganabavank/sentinel/internal/auth"
	"github.com/saraganabavank/sentinel/internal/clientconfig"
	"github.com/saraganabavank/sentinel/internal/config"
	"github.com/saraganabavank/sentinel/internal/pki"
	"github.com/saraganabavank/sentinel/internal/resource"
	"github.com/saraganabavank/sentinel/internal/runtime"
	"github.com/saraganabavank/sentinel/internal/storage"
)

// adminPolicyName/adminRole are the fixed names writeClientConfig's
// ensureAdminRBAC seeds so the bootstrap identity has somewhere to actually
// point a PolicyBinding at -- "admin" is the specific role name
// policy.Evaluate/mcp.GetToolsForRole both special-case as an unconditional
// full-access bypass (see internal/policy/policy.go), the only practical
// way to grant "every datasource, every tool" without enumerating
// datasources that don't exist yet.
const (
	adminPolicyName = "admin-policy"
	adminRole       = "admin"
)

// bootstrapCertValidity is how long the bootstrap admin's mTLS client
// certificate (see writeClientConfig) is valid for -- a year is generous
// for a local dev/bootstrap identity; re-running sentinel-server with
// --client-config.enabled re-issues it well before expiry in practice.
const bootstrapCertValidity = 365 * 24 * time.Hour

func main() {
	if err := newRootCommand().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func newRootCommand() *cobra.Command {
	v := viper.New()
	var configFile string
	defaultCfg := config.Default()
	cmd := &cobra.Command{
		Use:   "sentinel-server",
		Short: "Run the Sentinel API server",
		RunE: func(cmd *cobra.Command, args []string) error {
			if configFile != "" {
				v.SetConfigFile(configFile)
				if err := v.ReadInConfig(); err != nil {
					return err
				}
			}
			cfg := config.FromViper(v)
			app, err := runtime.Build(cmd.Context(), cfg)
			if err != nil {
				return err
			}
			defer app.Close(context.Background())
			if v.GetBool("client-config.enabled") {
				if err := writeClientConfig(cmd.Context(), app, cfg, v); err != nil {
					return fmt.Errorf("write sentinelctl config: %w", err)
				}
			}
			app.Logger.Info("starting sentinel server", zap.String("address", cfg.Server.Address))
			return app.Server.Run(cmd.Context())
		},
	}
	cmd.Flags().StringVar(&configFile, "config", "", "path to a Sentinel config file")
	cmd.Flags().String("server.address", defaultCfg.Server.Address, "HTTP listen address")
	cmd.Flags().String("server.grpc-address", defaultCfg.Server.GRPCAddress, "gRPC listen address")
	cmd.Flags().String("server.ui-dir", defaultCfg.Server.UIDir, "directory to serve the web UI from at /ui/ (empty disables UI serving)")
	cmd.Flags().String("jwt.secret", defaultCfg.JWT.SecretRef, "JWT signing secret")
	cmd.Flags().String("jwt.issuer", defaultCfg.JWT.Issuer, "JWT issuer")
	cmd.Flags().String("jwt.audience", defaultCfg.JWT.Audience, "JWT audience")
	cmd.Flags().Int("jwt.ttl-seconds", defaultCfg.JWT.TTLSeconds, "JWT token TTL in seconds (0 = tokens never expire)")
	cmd.Flags().StringSlice("etcd.endpoints", defaultCfg.Etcd.Endpoints, "etcd endpoints (ignored when --etcd.embedded is set)")
	cmd.Flags().String("etcd.prefix", defaultCfg.Etcd.Prefix, "etcd key prefix")
	// etcd.embedded runs a real etcd server in-process (go.etcd.io/etcd/
	// server/v3/embed) instead of connecting to an external cluster — the
	// same "no external etcd required" approach k3s uses. Storage still
	// goes through the exact same storage.EtcdClient either way; only how
	// its endpoint came to exist differs. See internal/storage/embed.go.
	cmd.Flags().Bool("etcd.embedded", defaultCfg.Etcd.Embedded, "run sentinel-server's own in-process etcd server instead of connecting to external etcd.endpoints")
	cmd.Flags().String("etcd.data-dir", defaultCfg.Etcd.DataDir, "data directory for the embedded etcd server (only used with --etcd.embedded)")
	cmd.Flags().String("etcd.client-url", defaultCfg.Etcd.ClientURL, "client URL for the embedded etcd server (only used with --etcd.embedded)")
	cmd.Flags().String("etcd.peer-url", defaultCfg.Etcd.PeerURL, "peer URL for the embedded etcd server (only used with --etcd.embedded)")
	// etcd.backup-*: periodic snapshotting of whichever etcd Endpoints ends
	// up pointing at (embedded or external) — the same Maintenance.Snapshot
	// call `etcdctl snapshot save` makes, just run on a timer in-process
	// instead of from a cron job. Empty backup-dir (the default) disables it.
	cmd.Flags().String("etcd.backup-dir", defaultCfg.Etcd.BackupDir, "directory to write periodic etcd snapshots to (empty disables backups)")
	cmd.Flags().Int("etcd.backup-interval-seconds", defaultCfg.Etcd.BackupIntervalSeconds, "interval in seconds between etcd snapshot backups")
	cmd.Flags().Int("etcd.backup-retain", defaultCfg.Etcd.BackupRetain, "number of etcd snapshot backups to retain before pruning the oldest")
	cmd.Flags().String("nats.url", defaultCfg.NATS.URL, "NATS URL")
	cmd.Flags().String("nats.subject-prefix", defaultCfg.NATS.SubjectPrefix, "NATS subject prefix")
	cmd.Flags().String("logging.level", defaultCfg.Logging.Level, "logging level")
	cmd.Flags().String("logging.format", defaultCfg.Logging.Format, "logging format")
	cmd.Flags().Bool("logging.development", defaultCfg.Logging.Development, "development logging")
	cmd.Flags().Bool("metrics.enabled", defaultCfg.Metrics.Enabled, "enable metrics")
	cmd.Flags().String("metrics.address", defaultCfg.Metrics.Address, "metrics listen address")
	cmd.Flags().Bool("rbac.enabled", defaultCfg.RBAC.Enabled, "enable RBAC")
	cmd.Flags().String("rbac.policy-ref", defaultCfg.RBAC.PolicyRef, "RBAC policy reference")
	cmd.Flags().Bool("rate-limit.enabled", defaultCfg.RateLimit.Enabled, "enable request rate limiting")
	cmd.Flags().Int("rate-limit.requests-per-minute", defaultCfg.RateLimit.RequestsPerMinute, "rate limit per minute")
	cmd.Flags().Int("rate-limit.burst", defaultCfg.RateLimit.Burst, "rate limit burst")
	// tls.enabled turns on mandatory mTLS: every connection must present a
	// client certificate signed by this server's own CA (generated under
	// tls.ca-dir on first startup if not already there) -- there is no
	// bearer-token fallback once this is on. See internal/pki and
	// internal/apiserver's authenticate(). Off by default, so every existing
	// plain-HTTP/JWT deployment (including hack/demo/demo.sh) is unaffected.
	cmd.Flags().Bool("tls.enabled", defaultCfg.TLS.Enabled, "require mTLS client certificates on every connection instead of JWT bearer tokens")
	cmd.Flags().String("tls.ca-dir", defaultCfg.TLS.CADir, "directory holding (or to generate) this server's CA and listener certificate (only used with --tls.enabled)")
	cmd.Flags().String("pii.gliner-endpoint", defaultCfg.PII.GLiNEREndpoint, "gRPC target (host:port) of the GLiNER PII detection service (see services/gliner/); empty disables ML-based (RuleML) entity detection")
	cmd.Flags().Int("pii.gliner-timeout-ms", defaultCfg.PII.GLiNERTimeoutMillis, "timeout in milliseconds for a GLiNER detect call")
	// git-backup.*: a one-shot, opt-in bootstrap restore -- see
	// internal/gitbackup.RestoreIfEmpty and GitBackupConfig's doc comment.
	// Ongoing backup/sync is configured entirely via applied GitBackup
	// resources, not these flags; these only cover a genuinely fresh, empty
	// server finding its way back to a previous backup with no manual
	// replay. Off by default. --git-backup.token-file (a file path, not a
	// raw token flag) keeps the credential off the process command
	// line/shell history.
	cmd.Flags().Bool("git-backup.enabled", defaultCfg.GitBackup.Enabled, "on a genuinely fresh/empty server, restore resources from --git-backup.repo-url before starting normal operation")
	cmd.Flags().String("git-backup.repo-url", defaultCfg.GitBackup.RepoURL, "git repo URL to restore from on empty startup (required with --git-backup.enabled)")
	cmd.Flags().String("git-backup.branch", defaultCfg.GitBackup.Branch, "git branch to restore from")
	cmd.Flags().String("git-backup.path", defaultCfg.GitBackup.Path, "subdirectory within the repo the backup was written under (empty means repo root)")
	cmd.Flags().String("git-backup.username", defaultCfg.GitBackup.Username, "git username for HTTP Basic Auth (default: x-access-token, the GitHub/GitLab PAT convention)")
	cmd.Flags().String("git-backup.token-file", defaultCfg.GitBackup.TokenFile, "path to a file containing the git credential (never pass the token itself as a flag value)")
	cmd.Flags().String("git-backup.work-dir", defaultCfg.GitBackup.WorkDirRoot, "root directory for each GitBackup resource's persistent local working tree")
	// client-config.*: on startup, mint a bootstrap identity token and write
	// it (with the server URL) to a sentinelctl config file — the same
	// kubeadm-init-writes-admin.conf handoff kubeconfig does, so a freshly
	// started server is immediately usable from sentinelctl with no manual
	// `token issue`/`login` step. Disable with --client-config.enabled=false
	// for a server an operator doesn't want minting tokens onto local disk.
	cmd.Flags().Bool("client-config.enabled", true, "write a sentinelctl config file (with a bootstrap token) on startup")
	cmd.Flags().String("client-config.path", clientconfig.DefaultPath(), "where to write the sentinelctl config file")
	cmd.Flags().String("client-config.context", "default", "name of the cluster/user/context to write into the sentinelctl config file")
	cmd.Flags().String("client-config.subject", "admin", "subject of the bootstrap token")
	cmd.Flags().String("client-config.tenant", "default", "tenant of the bootstrap token")
	cmd.Flags().StringSlice("client-config.roles", []string{"support", "auditor"}, "roles of the bootstrap token")

	_ = v.BindPFlag("server.address", cmd.Flags().Lookup("server.address"))
	_ = v.BindPFlag("server.grpc-address", cmd.Flags().Lookup("server.grpc-address"))
	_ = v.BindPFlag("server.ui-dir", cmd.Flags().Lookup("server.ui-dir"))
	_ = v.BindPFlag("jwt.secret", cmd.Flags().Lookup("jwt.secret"))
	_ = v.BindPFlag("jwt.issuer", cmd.Flags().Lookup("jwt.issuer"))
	_ = v.BindPFlag("jwt.audience", cmd.Flags().Lookup("jwt.audience"))
	_ = v.BindPFlag("jwt.ttl-seconds", cmd.Flags().Lookup("jwt.ttl-seconds"))
	_ = v.BindPFlag("etcd.endpoints", cmd.Flags().Lookup("etcd.endpoints"))
	_ = v.BindPFlag("etcd.prefix", cmd.Flags().Lookup("etcd.prefix"))
	_ = v.BindPFlag("etcd.embedded", cmd.Flags().Lookup("etcd.embedded"))
	_ = v.BindPFlag("etcd.data-dir", cmd.Flags().Lookup("etcd.data-dir"))
	_ = v.BindPFlag("etcd.client-url", cmd.Flags().Lookup("etcd.client-url"))
	_ = v.BindPFlag("etcd.peer-url", cmd.Flags().Lookup("etcd.peer-url"))
	_ = v.BindPFlag("etcd.backup-dir", cmd.Flags().Lookup("etcd.backup-dir"))
	_ = v.BindPFlag("etcd.backup-interval-seconds", cmd.Flags().Lookup("etcd.backup-interval-seconds"))
	_ = v.BindPFlag("etcd.backup-retain", cmd.Flags().Lookup("etcd.backup-retain"))
	_ = v.BindPFlag("nats.url", cmd.Flags().Lookup("nats.url"))
	_ = v.BindPFlag("nats.subject-prefix", cmd.Flags().Lookup("nats.subject-prefix"))
	_ = v.BindPFlag("logging.level", cmd.Flags().Lookup("logging.level"))
	_ = v.BindPFlag("logging.format", cmd.Flags().Lookup("logging.format"))
	_ = v.BindPFlag("logging.development", cmd.Flags().Lookup("logging.development"))
	_ = v.BindPFlag("metrics.enabled", cmd.Flags().Lookup("metrics.enabled"))
	_ = v.BindPFlag("metrics.address", cmd.Flags().Lookup("metrics.address"))
	_ = v.BindPFlag("rbac.enabled", cmd.Flags().Lookup("rbac.enabled"))
	_ = v.BindPFlag("rbac.policy-ref", cmd.Flags().Lookup("rbac.policy-ref"))
	_ = v.BindPFlag("rate-limit.enabled", cmd.Flags().Lookup("rate-limit.enabled"))
	_ = v.BindPFlag("rate-limit.requests-per-minute", cmd.Flags().Lookup("rate-limit.requests-per-minute"))
	_ = v.BindPFlag("rate-limit.burst", cmd.Flags().Lookup("rate-limit.burst"))
	_ = v.BindPFlag("tls.enabled", cmd.Flags().Lookup("tls.enabled"))
	_ = v.BindPFlag("tls.ca-dir", cmd.Flags().Lookup("tls.ca-dir"))
	_ = v.BindPFlag("pii.gliner-endpoint", cmd.Flags().Lookup("pii.gliner-endpoint"))
	_ = v.BindPFlag("pii.gliner-timeout-ms", cmd.Flags().Lookup("pii.gliner-timeout-ms"))
	_ = v.BindPFlag("git-backup.enabled", cmd.Flags().Lookup("git-backup.enabled"))
	_ = v.BindPFlag("git-backup.repo-url", cmd.Flags().Lookup("git-backup.repo-url"))
	_ = v.BindPFlag("git-backup.branch", cmd.Flags().Lookup("git-backup.branch"))
	_ = v.BindPFlag("git-backup.path", cmd.Flags().Lookup("git-backup.path"))
	_ = v.BindPFlag("git-backup.username", cmd.Flags().Lookup("git-backup.username"))
	_ = v.BindPFlag("git-backup.token-file", cmd.Flags().Lookup("git-backup.token-file"))
	_ = v.BindPFlag("git-backup.work-dir", cmd.Flags().Lookup("git-backup.work-dir"))
	_ = v.BindPFlag("client-config.enabled", cmd.Flags().Lookup("client-config.enabled"))
	_ = v.BindPFlag("client-config.path", cmd.Flags().Lookup("client-config.path"))
	_ = v.BindPFlag("client-config.context", cmd.Flags().Lookup("client-config.context"))
	_ = v.BindPFlag("client-config.subject", cmd.Flags().Lookup("client-config.subject"))
	_ = v.BindPFlag("client-config.tenant", cmd.Flags().Lookup("client-config.tenant"))
	_ = v.BindPFlag("client-config.roles", cmd.Flags().Lookup("client-config.roles"))
	v.SetEnvPrefix("SENTINEL")
	v.AutomaticEnv()
	cmd.SetContext(signalContext())
	return cmd
}

// ensureAdminRBAC seeds a ServiceAccount for subject, an admin-role Policy,
// and a PolicyBinding tying them together -- idempotently (only creates
// what's missing, same "never clobber an existing resource" contract
// runtime.seedDefaultPolicies already uses for the default support/auditor
// policies), so a fresh install has a working, revocable admin identity in
// the resource model itself rather than only a bearer token/certificate
// that happens to decode to roles nothing else references. This matters
// most under mTLS (internal/apiserver's authenticate() derives identity
// purely from the certificate's CommonName, with no Roles claim at all --
// without a real PolicyBinding, the bootstrap admin would authenticate
// fine and then be denied everything), but runs unconditionally so
// `sentinelctl get serviceaccounts/policies/policybindings` always shows a
// complete picture regardless of which auth mode is active.
func ensureAdminRBAC(ctx context.Context, store *storage.TypedStore, subject string) error {
	if subject == "" {
		return nil
	}
	if _, err := store.GetServiceAccount(ctx, subject); err != nil {
		if err := store.PutServiceAccount(ctx, &resource.ServiceAccount{
			TypeMeta: resource.TypeMeta{APIVersion: "sentinel.io/v1", Kind: "ServiceAccount"},
			Metadata: resource.ObjectMeta{Name: subject},
			Spec:     resource.ServiceAccountSpec{Description: "bootstrap admin identity, seeded on server startup"},
		}); err != nil {
			return fmt.Errorf("seed ServiceAccount %q: %w", subject, err)
		}
	}
	if _, err := store.GetPolicy(ctx, adminPolicyName); err != nil {
		if err := store.PutPolicy(ctx, &resource.Policy{
			TypeMeta: resource.TypeMeta{APIVersion: "sentinel.io/v1", Kind: "Policy"},
			Metadata: resource.ObjectMeta{Name: adminPolicyName},
			// AllowedDataSources is deliberately empty -- the admin role is
			// a full-access bypass in both policy.Evaluate and
			// mcp.GetToolsForRole, not something a static per-datasource
			// list could express (see their doc comments for why).
			Spec: resource.PolicySpec{Role: adminRole},
		}); err != nil {
			return fmt.Errorf("seed Policy %q: %w", adminPolicyName, err)
		}
	}
	bindingName := subject + "-admin-binding"
	if _, err := store.GetPolicyBinding(ctx, bindingName); err != nil {
		if err := store.PutPolicyBinding(ctx, &resource.PolicyBinding{
			TypeMeta: resource.TypeMeta{APIVersion: "sentinel.io/v1", Kind: "PolicyBinding"},
			Metadata: resource.ObjectMeta{Name: bindingName},
			Spec:     resource.PolicyBindingSpec{ServiceAccount: subject, Policy: adminPolicyName},
		}); err != nil {
			return fmt.Errorf("seed PolicyBinding %q: %w", bindingName, err)
		}
	}
	return nil
}

// writeClientConfig mints a bootstrap identity straight from the running
// server's own signing material and merges a cluster/user/context for it
// into the sentinelctl config file, then makes that context current — the
// same kubeadm-init-writes-admin.conf handoff kubeconfig does, except
// merged rather than overwritten, so running a second server (a different
// --client-config.context) doesn't clobber a context you already have
// pointed at another one.
//
// When cfg.TLS.Enabled, mTLS is mandatory (see internal/apiserver's
// authenticate()) and there's no bearer-token fallback, so the bootstrap
// identity is a client certificate signed by the server's own CA
// (app.CACertPEM/CAKeyPEM — the exact same CA the TLS listener trusts,
// via internal/pki.SignCert) rather than a JWT; otherwise it's a JWT from
// app.JWT (the exact same signer ValidateJWT checks incoming requests
// against), unchanged from before. Either way, this doesn't touch or
// weaken authentication itself — it only automates getting a valid
// credential onto disk for sentinelctl to pick up.
func writeClientConfig(ctx context.Context, app *runtime.App, cfg config.Config, v *viper.Viper) error {
	identity := auth.Identity{
		Subject: v.GetString("client-config.subject"),
		Tenant:  v.GetString("client-config.tenant"),
		Roles:   v.GetStringSlice("client-config.roles"),
		Claims:  map[string]any{"issued_by": "sentinel-server"},
	}
	if err := ensureAdminRBAC(ctx, storage.NewTypedStore(app.Storage), identity.Subject); err != nil {
		return fmt.Errorf("seed admin RBAC resources: %w", err)
	}
	scheme := "http"
	user := clientconfig.User{Subject: identity.Subject, Tenant: identity.Tenant, Roles: identity.Roles}
	var caData string
	if cfg.TLS.Enabled {
		scheme = "https"
		certPEM, keyPEM, err := pki.SignCert(app.CACertPEM, app.CAKeyPEM, identity.Subject, bootstrapCertValidity, x509.ExtKeyUsageClientAuth)
		if err != nil {
			return fmt.Errorf("sign bootstrap client certificate: %w", err)
		}
		user.ClientCertificateData = base64.StdEncoding.EncodeToString(certPEM)
		user.ClientKeyData = base64.StdEncoding.EncodeToString(keyPEM)
		caData = base64.StdEncoding.EncodeToString(app.CACertPEM)
	} else {
		token, err := app.JWT.Issue(ctx, identity)
		if err != nil {
			return err
		}
		user.Token = token
	}
	path := v.GetString("client-config.path")
	name := v.GetString("client-config.context")

	fileCfg, err := clientconfig.Load(path)
	if err != nil {
		return fmt.Errorf("load existing sentinelctl config: %w", err)
	}
	fileCfg.UpsertCluster(name, clientconfig.Cluster{Server: scheme + "://" + cfg.Server.Address, CertificateAuthorityData: caData})
	fileCfg.UpsertUser(name, user)
	// Preserve a previously chosen provider for this same context (e.g. the
	// server just restarted) instead of clearing it on every startup.
	provider := ""
	if existing := fileCfg.FindContext(name); existing != nil {
		provider = existing.Provider
	}
	fileCfg.UpsertContext(name, clientconfig.Context{Cluster: name, User: name, Provider: provider})
	fileCfg.CurrentContext = name

	if err := clientconfig.Save(path, fileCfg); err != nil {
		return err
	}
	app.Logger.Info("wrote sentinelctl config", zap.String("path", path), zap.String("context", name))
	fmt.Printf("sentinelctl is ready to use — context %q (admin ServiceAccount %q, full-access via Policy %q)\n", name, identity.Subject, adminPolicyName)
	fmt.Printf("sentinelconfig file: %s\n", path)
	fmt.Printf("(sentinelctl reads this automatically; override with $SENTINELCONFIG or --sentinelconfig, or switch contexts with `sentinelctl config use-context`)\n")
	return nil
}

func signalContext() context.Context {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-ctx.Done()
		stop()
	}()
	return ctx
}
