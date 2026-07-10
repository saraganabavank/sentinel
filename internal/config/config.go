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

type TLSConfig struct {
	Enabled bool
	CertRef string
	KeyRef  string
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
