// Package clientconfig defines sentinelctl's on-disk config file format:
// named clusters + users + contexts + a current-context, the same shape as
// a real kubeconfig (clientcmdapi.Config). A "cluster" is just a server URL,
// a "user" is a bearer token (plus cached identity info for display), and a
// "context" ties a cluster+user together along with sentinel-specific
// extras (which LLM provider `ask` should use). Exactly one context is
// "current" at a time, the same way `kubectl config use-context` works.
//
// It lives under internal/ rather than cmd/sentinelctl because both
// binaries use it: sentinel-server writes/merges a bootstrap context here on
// startup (see cmd/sentinel-server/main.go), and sentinelctl reads it on
// every invocation (see cmd/sentinelctl/cmd/cmd.go) — a kubeadm-init-writes-
// admin.conf-style handoff, so a freshly started server is usable from
// sentinelctl with no manual `login`/`token issue` step.
package clientconfig

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config is the top-level file format, mirroring clientcmdapi.Config's
// clusters/users/contexts/current-context shape.
type Config struct {
	APIVersion     string         `yaml:"apiVersion"`
	Kind           string         `yaml:"kind"`
	CurrentContext string         `yaml:"current-context,omitempty"`
	Clusters       []NamedCluster `yaml:"clusters,omitempty"`
	Users          []NamedUser    `yaml:"users,omitempty"`
	Contexts       []NamedContext `yaml:"contexts,omitempty"`
}

type NamedCluster struct {
	Name    string  `yaml:"name"`
	Cluster Cluster `yaml:"cluster"`
}

type Cluster struct {
	Server string `yaml:"server"`
	// CertificateAuthorityData is base64-encoded PEM (same convention and
	// field name as a real kubeconfig's certificate-authority-data) — the
	// self-signed CA sentinel-server's mTLS listener cert was signed with
	// (see internal/pki, internal/runtime's ensureCA). Only set when the
	// cluster's server requires mTLS; a plain-HTTP/JWT cluster leaves it empty.
	CertificateAuthorityData string `yaml:"certificate-authority-data,omitempty"`
}

type NamedUser struct {
	Name string `yaml:"name"`
	User User   `yaml:"user"`
}

// User holds either a bearer token or an mTLS client certificate —
// whichever the cluster this user is used with requires — plus a cache of
// the identity claims a bearer token carries (subject/tenant/roles) purely
// so `sentinelctl config view`/`login` can display them without a round
// trip to /v1/whoami. Nothing re-derives authorization from these — the
// token or certificate itself is what the server validates.
type User struct {
	Token   string   `yaml:"token,omitempty"`
	Subject string   `yaml:"subject,omitempty"`
	Tenant  string   `yaml:"tenant,omitempty"`
	Roles   []string `yaml:"roles,omitempty"`
	// ClientCertificateData/ClientKeyData are base64-encoded PEM (same
	// convention and field names as a real kubeconfig's
	// client-certificate-data/client-key-data) — set instead of Token when
	// this user authenticates via mTLS (see cmd/sentinelctl's
	// `serviceaccounts issue-credential`). The certificate's CommonName is
	// what the server reads back as this identity's Subject.
	ClientCertificateData string `yaml:"client-certificate-data,omitempty"`
	ClientKeyData         string `yaml:"client-key-data,omitempty"`
}

type NamedContext struct {
	Name    string  `yaml:"name"`
	Context Context `yaml:"context"`
}

type Context struct {
	Cluster string `yaml:"cluster"`
	User    string `yaml:"user"`
	// Provider is sentinel-specific (no kubeconfig equivalent): the
	// LLMProvider `sentinelctl use-provider` selected for this context,
	// analogous to a context's default namespace.
	Provider string `yaml:"provider,omitempty"`
}

// Resolved is the flattened view of whichever context is asked for — the
// same collapse clientcmd.DirectClientConfig does when it turns a
// cluster+user+context triple into a single usable rest.Config.
type Resolved struct {
	ContextName string
	Server      string
	Token       string
	Subject     string
	Tenant      string
	Roles       []string
	Provider    string
	// CertificateAuthorityData/ClientCertificateData/ClientKeyData are the
	// same base64-encoded PEM fields as Cluster/User above, flattened the
	// same way Token already is -- see sdk.NewHTTPClientWithTLS, which
	// decodes these into a *tls.Config for the mTLS case.
	CertificateAuthorityData string
	ClientCertificateData    string
	ClientKeyData            string
}

// DefaultPath returns $SENTINELCONFIG if set, otherwise ~/.sentinel/config.yaml
// (mirroring kubectl's $KUBECONFIG / ~/.kube/config resolution).
func DefaultPath() string {
	if path := strings.TrimSpace(os.Getenv("SENTINELCONFIG")); path != "" {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".sentinel/config.yaml"
	}
	return filepath.Join(home, ".sentinel", "config.yaml")
}

// Load reads the config file at path, returning an empty (but well-formed)
// Config if the file doesn't exist yet, e.g. before the first `login`.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Config{APIVersion: "sentinel.io/v1", Kind: "Config"}, nil
		}
		return nil, err
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	if cfg.APIVersion == "" {
		cfg.APIVersion = "sentinel.io/v1"
	}
	if cfg.Kind == "" {
		cfg.Kind = "Config"
	}
	return &cfg, nil
}

// Save writes cfg to path, creating parent directories as needed. The file
// is written 0600 since it holds bearer tokens.
func Save(path string, cfg *Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func (c *Config) FindCluster(name string) *Cluster {
	for i := range c.Clusters {
		if c.Clusters[i].Name == name {
			return &c.Clusters[i].Cluster
		}
	}
	return nil
}

func (c *Config) FindUser(name string) *User {
	for i := range c.Users {
		if c.Users[i].Name == name {
			return &c.Users[i].User
		}
	}
	return nil
}

func (c *Config) FindContext(name string) *Context {
	for i := range c.Contexts {
		if c.Contexts[i].Name == name {
			return &c.Contexts[i].Context
		}
	}
	return nil
}

// Resolve flattens contextName (or CurrentContext if empty) into a single
// usable set of values. It returns a zero Resolved, not an error, when
// there's no context configured yet at all — the pre-login state — so
// callers that fall back to flags/env/defaults don't need a special case.
func (c *Config) Resolve(contextName string) (*Resolved, error) {
	if contextName == "" {
		contextName = c.CurrentContext
	}
	if contextName == "" {
		return &Resolved{}, nil
	}
	ctx := c.FindContext(contextName)
	if ctx == nil {
		return nil, fmt.Errorf("context %q not found in sentinelconfig", contextName)
	}
	cluster := c.FindCluster(ctx.Cluster)
	if cluster == nil {
		return nil, fmt.Errorf("cluster %q (used by context %q) not found in sentinelconfig", ctx.Cluster, contextName)
	}
	user := c.FindUser(ctx.User)
	if user == nil {
		return nil, fmt.Errorf("user %q (used by context %q) not found in sentinelconfig", ctx.User, contextName)
	}
	return &Resolved{
		ContextName:              contextName,
		Server:                   cluster.Server,
		Token:                    user.Token,
		Subject:                  user.Subject,
		Tenant:                   user.Tenant,
		Roles:                    user.Roles,
		Provider:                 ctx.Provider,
		CertificateAuthorityData: cluster.CertificateAuthorityData,
		ClientCertificateData:    user.ClientCertificateData,
		ClientKeyData:            user.ClientKeyData,
	}, nil
}

// UpsertCluster inserts or updates the named cluster, mirroring
// `kubectl config set-cluster`.
func (c *Config) UpsertCluster(name string, cluster Cluster) {
	for i := range c.Clusters {
		if c.Clusters[i].Name == name {
			c.Clusters[i].Cluster = cluster
			return
		}
	}
	c.Clusters = append(c.Clusters, NamedCluster{Name: name, Cluster: cluster})
}

// UpsertUser inserts or updates the named user, mirroring
// `kubectl config set-credentials`.
func (c *Config) UpsertUser(name string, user User) {
	for i := range c.Users {
		if c.Users[i].Name == name {
			c.Users[i].User = user
			return
		}
	}
	c.Users = append(c.Users, NamedUser{Name: name, User: user})
}

// UpsertContext inserts or updates the named context, mirroring
// `kubectl config set-context`.
func (c *Config) UpsertContext(name string, context Context) {
	for i := range c.Contexts {
		if c.Contexts[i].Name == name {
			c.Contexts[i].Context = context
			return
		}
	}
	c.Contexts = append(c.Contexts, NamedContext{Name: name, Context: context})
}

// UseContext sets CurrentContext, failing if name isn't defined — the same
// guard `kubectl config use-context` applies.
func (c *Config) UseContext(name string) error {
	if c.FindContext(name) == nil {
		return fmt.Errorf("no such context %q", name)
	}
	c.CurrentContext = name
	return nil
}
