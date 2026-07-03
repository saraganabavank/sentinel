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
			app.Logger.Info("starting sentinel server", zap.String("address", cfg.Server.Address))
			return app.Server.Run(cmd.Context())
		},
	}
	cmd.Flags().StringVar(&configFile, "config", "", "path to a Sentinel config file")
	cmd.Flags().String("server.address", defaultCfg.Server.Address, "HTTP listen address")
	cmd.Flags().String("server.grpc-address", defaultCfg.Server.GRPCAddress, "gRPC listen address")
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

	_ = v.BindPFlag("server.address", cmd.Flags().Lookup("server.address"))
	_ = v.BindPFlag("server.grpc-address", cmd.Flags().Lookup("server.grpc-address"))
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
	v.SetEnvPrefix("SENTINEL")
	v.AutomaticEnv()
	cmd.SetContext(signalContext())
	return cmd
}

func signalContext() context.Context {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-ctx.Done()
		stop()
	}()
	return ctx
}
