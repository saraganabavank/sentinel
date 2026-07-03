// Package clientconfig manages sentinelctl's on-disk config file: a single
// cached server URL + bearer token, in the spirit of kubeconfig but without
// kubeconfig's multi-context machinery. That's deliberately deferred — this
// is the "core" version; named contexts (multiple servers/tenants) can layer
// on top of this file format later without breaking it.
package clientconfig

import (
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server   string   `yaml:"server"`
	Token    string   `yaml:"token"`
	Provider string   `yaml:"provider,omitempty"`
	Subject  string   `yaml:"subject,omitempty"`
	Tenant   string   `yaml:"tenant,omitempty"`
	Roles    []string `yaml:"roles,omitempty"`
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

// Load reads the config file at path, returning a zero-value Config (not an
// error) if the file doesn't exist yet, e.g. before the first `login`.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Config{}, nil
		}
		return nil, err
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// Save writes cfg to path, creating parent directories as needed. The file
// is written 0600 since it holds a bearer token.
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
