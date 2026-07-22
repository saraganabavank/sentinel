package config

// TODO: keep typed configuration close to the binary entrypoints.

type Config struct {
	Server    ServerConfig
	Etcd      EtcdConfig
	NATS      NATSConfig
	JWT       JWTConfig
	Logging   LoggingConfig
	Metrics   MetricsConfig
	RBAC      RBACConfig
	RateLimit RateLimitConfig
	TLS       TLSConfig
	PII       PIIConfig
	GitBackup GitBackupConfig
}

type ServerConfig struct {
	Address     string
	GRPCAddress string
	Environment string
	// UIDir is the directory the web UI's static files are served from
	// (see internal/apiserver's "/ui/" route). Empty disables UI serving.
	UIDir string
}

type EtcdConfig struct {
	Endpoints          []string
	Prefix             string
	Username           string
	Password           string
	DialTimeoutSeconds int
	// Embedded, DataDir, ClientURL, PeerURL configure sentinel-server's own
	// in-process etcd server (go.etcd.io/etcd/server/v3/embed) -- the same
	// approach k3s uses for its "no external etcd required" mode. When
	// Embedded is true, Endpoints above is overwritten at startup with
	// ClientURL once the embedded server is ready (see
	// runtime.Build/storage.StartEmbedded), so the rest of the storage
	// layer treats it exactly like any other etcd cluster.
	Embedded  bool
	DataDir   string
	ClientURL string
	PeerURL   string
	// BackupDir/BackupIntervalSeconds/BackupRetain configure periodic
	// snapshotting of whichever etcd Endpoints ends up pointing at
	// (embedded or external) -- see storage.BackupManager. This mirrors
	// what `etcdctl snapshot save` does under the hood (both call etcd's
	// same Maintenance.Snapshot API); Kubernetes/kubeadm doesn't automate
	// this step itself, operators are expected to cron it, which is what
	// BackupManager does in-process instead. Empty BackupDir disables it.
	BackupDir             string
	BackupIntervalSeconds int
	BackupRetain          int
}

type NATSConfig struct {
	URL           string
	SubjectPrefix string
}

type JWTConfig struct {
	Issuer     string
	Audience   string
	SecretRef  string
	TTLSeconds int
}

type LoggingConfig struct {
	Level       string
	Format      string
	Development bool
}

type MetricsConfig struct {
	Enabled bool
	Address string
}

type RBACConfig struct {
	Enabled   bool
	PolicyRef string
}

type RateLimitConfig struct {
	Enabled           bool
	RequestsPerMinute int
	Burst             int
}

// TLSConfig turns on mandatory mTLS: when Enabled, sentinel-server generates
// (or loads, if already present) a self-signed CA and its own listener
// certificate under CADir, requires every client to present a certificate
// signed by that CA, and derives identity from the certificate's
// CommonName instead of a JWT bearer token — see internal/pki and
// internal/apiserver's authenticate(). Off by default: every existing
// plain-HTTP/JWT deployment (including hack/demo/demo.sh) is unaffected
// unless this is explicitly turned on.
type TLSConfig struct {
	Enabled bool
	CADir   string
}

type PIIConfig struct {
	// GLiNEREndpoint is the gRPC target (host:port, no scheme) of the GLiNER
	// NER microservice (see services/gliner/, urchade/gliner_large-v2.1)
	// used for contextual entity detection (person, address, ...) that no
	// regex can express. Empty disables this layer entirely — Layer 1
	// (regex/Luhn) always runs regardless, and any RuleML PIIPolicy rule
	// simply never fires.
	GLiNEREndpoint      string
	GLiNERTimeoutMillis int
}

// GitBackupConfig configures the one-shot bootstrap restore performed by
// internal/gitbackup.RestoreIfEmpty (see runtime.Build) -- it does NOT
// configure ongoing backup/sync, which is entirely owned by applied
// GitBackup resources (see internal/resource.GitBackupSpec) and
// internal/controllers.GitBackupController; this only covers how a
// genuinely fresh, empty server finds its way back to a previous backup
// with zero manual replay. Off by default (Enabled false): no server that
// hasn't explicitly opted in ever clones/applies arbitrary remote content
// at startup. TokenFile (not a raw token flag) keeps the credential out of
// the process command line/shell history, the same reasoning behind
// sentinelctl's own offline cert-signing flags never taking a raw key
// inline.
type GitBackupConfig struct {
	Enabled  bool
	RepoURL  string
	Branch   string
	Path     string
	// Username defaults to "x-access-token" (the GitHub/GitLab
	// personal-access-token convention) when empty -- see
	// internal/gitbackup's basicAuth. Not a secret itself, unlike
	// TokenFile, so it's an ordinary flag value.
	Username    string
	TokenFile   string
	WorkDirRoot string
}
