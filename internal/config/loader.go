package config

import (
	"fmt"
	"strings"

	"github.com/spf13/viper"
)

func Default() Config {
	return Config{
		Server: ServerConfig{
			Address:     "127.0.0.1:8080",
			GRPCAddress: "127.0.0.1:9090",
			Environment: "development",
			UIDir:       "ui",
		},
		Etcd: EtcdConfig{
			Endpoints:          []string{},
			Prefix:             "/sentinel",
			DialTimeoutSeconds: 5,
			// Embedded defaults true: out of the box, sentinel-server runs
			// its own real etcd (see storage.StartEmbedded) rather than the
			// process-local MemoryClient, so state survives a restart with
			// no extra flags. Set --etcd.embedded=false for the old
			// in-memory behavior, or set etcd.endpoints (with embedded
			// false) to point at an external cluster instead.
			Embedded:              true,
			DataDir:               "bin/etcd-data",
			ClientURL:             "http://127.0.0.1:2379",
			PeerURL:               "http://127.0.0.1:2380",
			BackupDir:             "",
			BackupIntervalSeconds: 900,
			BackupRetain:          24,
		},
		NATS: NATSConfig{
			URL:           "",
			SubjectPrefix: "sentinel.audit.request.finished",
		},
		JWT: JWTConfig{
			Issuer:     "sentinel",
			Audience:   "sentinelctl",
			SecretRef:  "sentinel-dev-secret",
			TTLSeconds: 3600,
		},
		Logging: LoggingConfig{Level: "info", Format: "json", Development: true},
		Metrics: MetricsConfig{Enabled: true, Address: "127.0.0.1:9091"},
		RBAC:    RBACConfig{Enabled: true, PolicyRef: "default"},
		RateLimit: RateLimitConfig{
			Enabled:           true,
			RequestsPerMinute: 60,
			Burst:             10,
		},
		TLS: TLSConfig{Enabled: false, CADir: "bin/pki"},
		PII: PIIConfig{
			GLiNEREndpoint:      "",
			GLiNERTimeoutMillis: 800,
		},
		GitBackup: GitBackupConfig{
			Enabled:     false,
			Branch:      "main",
			Username:    "x-access-token",
			WorkDirRoot: "bin/git-backup",
		},
	}
}

func FromViper(v *viper.Viper) Config {
	cfg := Default()
	if v == nil {
		return cfg
	}
	if value := strings.TrimSpace(v.GetString("server.address")); value != "" {
		cfg.Server.Address = value
	}
	if value := strings.TrimSpace(v.GetString("server.grpc-address")); value != "" {
		cfg.Server.GRPCAddress = value
	}
	if value := strings.TrimSpace(v.GetString("server.environment")); value != "" {
		cfg.Server.Environment = value
	}
	if value := strings.TrimSpace(v.GetString("server.ui-dir")); value != "" {
		cfg.Server.UIDir = value
	}
	if endpoints := v.GetStringSlice("etcd.endpoints"); len(endpoints) > 0 {
		cfg.Etcd.Endpoints = endpoints
	}
	if value := strings.TrimSpace(v.GetString("etcd.prefix")); value != "" {
		cfg.Etcd.Prefix = value
	}
	cfg.Etcd.Embedded = v.GetBool("etcd.embedded") || cfg.Etcd.Embedded
	if value := strings.TrimSpace(v.GetString("etcd.data-dir")); value != "" {
		cfg.Etcd.DataDir = value
	}
	if value := strings.TrimSpace(v.GetString("etcd.client-url")); value != "" {
		cfg.Etcd.ClientURL = value
	}
	if value := strings.TrimSpace(v.GetString("etcd.peer-url")); value != "" {
		cfg.Etcd.PeerURL = value
	}
	if value := strings.TrimSpace(v.GetString("etcd.backup-dir")); value != "" {
		cfg.Etcd.BackupDir = value
	}
	if value := v.GetInt("etcd.backup-interval-seconds"); value > 0 {
		cfg.Etcd.BackupIntervalSeconds = value
	}
	if value := v.GetInt("etcd.backup-retain"); value > 0 {
		cfg.Etcd.BackupRetain = value
	}
	if value := strings.TrimSpace(v.GetString("jwt.issuer")); value != "" {
		cfg.JWT.Issuer = value
	}
	if value := strings.TrimSpace(v.GetString("jwt.audience")); value != "" {
		cfg.JWT.Audience = value
	}
	if value := strings.TrimSpace(v.GetString("jwt.secret")); value != "" {
		cfg.JWT.SecretRef = value
	}
	// >= 0, not > 0: 0 is a real, intentional value here ("never expire" --
	// see auth.Manager.Issue), not "flag unset". Unlike every other Int flag
	// in this file, --jwt.ttl-seconds is always bound via BindPFlag with its
	// Default()-matching value already wired in as the pflag default, so
	// v.GetInt still resolves correctly (3600) when the flag isn't passed at
	// all -- this branch only needs to stop discarding an explicit 0.
	if value := v.GetInt("jwt.ttl-seconds"); value >= 0 {
		cfg.JWT.TTLSeconds = value
	}
	if value := strings.TrimSpace(v.GetString("nats.url")); value != "" {
		cfg.NATS.URL = value
	}
	if value := strings.TrimSpace(v.GetString("nats.subject-prefix")); value != "" {
		cfg.NATS.SubjectPrefix = value
	}
	if value := strings.TrimSpace(v.GetString("logging.level")); value != "" {
		cfg.Logging.Level = value
	}
	if value := strings.TrimSpace(v.GetString("logging.format")); value != "" {
		cfg.Logging.Format = value
	}
	cfg.Logging.Development = v.GetBool("logging.development") || cfg.Logging.Development
	cfg.Metrics.Enabled = v.GetBool("metrics.enabled") || cfg.Metrics.Enabled
	if value := strings.TrimSpace(v.GetString("metrics.address")); value != "" {
		cfg.Metrics.Address = value
	}
	cfg.RBAC.Enabled = v.GetBool("rbac.enabled") || cfg.RBAC.Enabled
	if value := strings.TrimSpace(v.GetString("rbac.policy-ref")); value != "" {
		cfg.RBAC.PolicyRef = value
	}
	cfg.RateLimit.Enabled = v.GetBool("rate-limit.enabled") || cfg.RateLimit.Enabled
	if value := v.GetInt("rate-limit.requests-per-minute"); value > 0 {
		cfg.RateLimit.RequestsPerMinute = value
	}
	if value := v.GetInt("rate-limit.burst"); value > 0 {
		cfg.RateLimit.Burst = value
	}
	cfg.TLS.Enabled = v.GetBool("tls.enabled") || cfg.TLS.Enabled
	if value := strings.TrimSpace(v.GetString("tls.ca-dir")); value != "" {
		cfg.TLS.CADir = value
	}
	if value := strings.TrimSpace(v.GetString("pii.gliner-endpoint")); value != "" {
		cfg.PII.GLiNEREndpoint = value
	}
	if value := v.GetInt("pii.gliner-timeout-ms"); value > 0 {
		cfg.PII.GLiNERTimeoutMillis = value
	}
	cfg.GitBackup.Enabled = v.GetBool("git-backup.enabled") || cfg.GitBackup.Enabled
	if value := strings.TrimSpace(v.GetString("git-backup.repo-url")); value != "" {
		cfg.GitBackup.RepoURL = value
	}
	if value := strings.TrimSpace(v.GetString("git-backup.branch")); value != "" {
		cfg.GitBackup.Branch = value
	}
	if value := strings.TrimSpace(v.GetString("git-backup.path")); value != "" {
		cfg.GitBackup.Path = value
	}
	if value := strings.TrimSpace(v.GetString("git-backup.username")); value != "" {
		cfg.GitBackup.Username = value
	}
	if value := strings.TrimSpace(v.GetString("git-backup.token-file")); value != "" {
		cfg.GitBackup.TokenFile = value
	}
	if value := strings.TrimSpace(v.GetString("git-backup.work-dir")); value != "" {
		cfg.GitBackup.WorkDirRoot = value
	}
	return cfg
}

func Validate(cfg Config) error {
	if cfg.Server.Address == "" {
		return fmt.Errorf("server.address is required")
	}
	if cfg.JWT.SecretRef == "" {
		return fmt.Errorf("jwt.secret is required")
	}
	if cfg.Etcd.Embedded {
		if cfg.Etcd.DataDir == "" {
			return fmt.Errorf("etcd.data-dir is required when etcd.embedded is set")
		}
		if cfg.Etcd.ClientURL == "" {
			return fmt.Errorf("etcd.client-url is required when etcd.embedded is set")
		}
		if cfg.Etcd.PeerURL == "" {
			return fmt.Errorf("etcd.peer-url is required when etcd.embedded is set")
		}
		if len(cfg.Etcd.Endpoints) > 0 {
			return fmt.Errorf("etcd.endpoints is ignored while etcd.embedded is set (default) — pass --etcd.embedded=false to connect to an external cluster instead")
		}
	}
	if cfg.TLS.Enabled && cfg.TLS.CADir == "" {
		return fmt.Errorf("tls.ca-dir is required when tls.enabled is set")
	}
	if cfg.GitBackup.Enabled && cfg.GitBackup.RepoURL == "" {
		return fmt.Errorf("git-backup.repo-url is required when git-backup.enabled is set")
	}
	return nil
}
