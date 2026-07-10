package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"go.uber.org/zap"

	"github.com/example/sentinel/internal/auth"
	"github.com/example/sentinel/internal/clientconfig"
	"github.com/example/sentinel/internal/config"
	"github.com/example/sentinel/internal/runtime"
)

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
	cmd.Flags().Int("jwt.ttl-seconds", defaultCfg.JWT.TTLSeconds, "JWT token TTL in seconds")
	cmd.Flags().StringSlice("etcd.endpoints", defaultCfg.Etcd.Endpoints, "etcd endpoints")
	cmd.Flags().String("etcd.prefix", defaultCfg.Etcd.Prefix, "etcd key prefix")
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
	cmd.Flags().Bool("tls.enabled", defaultCfg.TLS.Enabled, "enable TLS")
	cmd.Flags().String("tls.cert-ref", defaultCfg.TLS.CertRef, "TLS cert reference")
	cmd.Flags().String("tls.key-ref", defaultCfg.TLS.KeyRef, "TLS key reference")
	cmd.Flags().String("pii.gliner-endpoint", defaultCfg.PII.GLiNEREndpoint, "gRPC target (host:port) of the GLiNER PII detection service (see services/gliner/); empty disables ML-based (RuleML) entity detection")
	cmd.Flags().Int("pii.gliner-timeout-ms", defaultCfg.PII.GLiNERTimeoutMillis, "timeout in milliseconds for a GLiNER detect call")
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
	_ = v.BindPFlag("tls.cert-ref", cmd.Flags().Lookup("tls.cert-ref"))
	_ = v.BindPFlag("tls.key-ref", cmd.Flags().Lookup("tls.key-ref"))
	_ = v.BindPFlag("pii.gliner-endpoint", cmd.Flags().Lookup("pii.gliner-endpoint"))
	_ = v.BindPFlag("pii.gliner-timeout-ms", cmd.Flags().Lookup("pii.gliner-timeout-ms"))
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

// writeClientConfig mints a bootstrap identity token straight from the
// running server's own auth.Manager (app.JWT — the exact same signer
// ValidateJWT checks incoming requests against, so this is a real,
// immediately-usable token, not a separate/parallel auth mechanism) and
// merges a cluster/user/context for it into the sentinelctl config file,
// then makes that context current — the same kubeadm-init-writes-admin.conf
// handoff kubeconfig does, except merged rather than overwritten, so running
// a second server (a different --client-config.context) doesn't clobber a
// context you already have pointed at another one. This doesn't touch or
// weaken authentication in any way: every /v1 request still goes through
// HTTPServer.authenticate exactly as before — this only automates the step
// of getting a valid token onto disk for sentinelctl to pick up.
func writeClientConfig(ctx context.Context, app *runtime.App, cfg config.Config, v *viper.Viper) error {
	identity := auth.Identity{
		Subject: v.GetString("client-config.subject"),
		Tenant:  v.GetString("client-config.tenant"),
		Roles:   v.GetStringSlice("client-config.roles"),
		Claims:  map[string]any{"issued_by": "sentinel-server"},
	}
	token, err := app.JWT.Issue(ctx, identity)
	if err != nil {
		return err
	}
	scheme := "http"
	if cfg.TLS.Enabled {
		scheme = "https"
	}
	path := v.GetString("client-config.path")
	name := v.GetString("client-config.context")

	fileCfg, err := clientconfig.Load(path)
	if err != nil {
		return fmt.Errorf("load existing sentinelctl config: %w", err)
	}
	fileCfg.UpsertCluster(name, clientconfig.Cluster{Server: scheme + "://" + cfg.Server.Address})
	fileCfg.UpsertUser(name, clientconfig.User{
		Token:   token,
		Subject: identity.Subject,
		Tenant:  identity.Tenant,
		Roles:   identity.Roles,
	})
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
	fmt.Printf("sentinelctl is ready to use — context %q written to %s\n", name, path)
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
