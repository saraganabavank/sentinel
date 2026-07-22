// Package cmd registers every sentinelctl subcommand, one file and one
// NewCmdXxx(f *Factory) constructor per verb, mirroring kubectl's
// cmd/kubectl/cmd/ pattern (NewKubectlCommand assembling NewCmdGet,
// NewCmdApply, etc. via cmds.AddCommand).
package cmd

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/saraganabavank/sentinel/internal/clientconfig"
	"github.com/saraganabavank/sentinel/internal/config"
	"github.com/saraganabavank/sentinel/pkg/sdk"
)

// Factory threads the resolved server/token/provider (flag > env >
// sentinelconfig context > default, in that precedence order) into every
// subcommand, the way kubectl threads cmdutil.Factory into each NewCmdXxx
// constructor.
type Factory struct {
	Viper      *viper.Viper
	ConfigPath string
	// Config is the full multi-context sentinelconfig file as loaded at
	// startup. Commands that rewrite it (login, use-provider, config
	// set-*) start from this so they only touch their own cluster/user/
	// context and never clobber the rest of it.
	Config *clientconfig.Config
	// ContextName is whichever context actually got resolved for this
	// invocation (the --context flag if set, else Config.CurrentContext).
	ContextName string
	// TLSConfig is non-nil only when the resolved context authenticates via
	// an mTLS client certificate instead of a bearer token (see
	// cmd/sentinelctl/cmd/serviceaccount_credential.go) -- decoded once in
	// NewSentinelctlCommand's PersistentPreRunE, where a malformed
	// cert/key can be reported as a normal command error (Client() itself
	// has no error return, matching every existing call site).
	TLSConfig *tls.Config
}

func (f *Factory) Client() *sdk.HTTPClient {
	server := strings.TrimRight(f.Viper.GetString("server"), "/")
	if f.TLSConfig != nil {
		return sdk.NewHTTPClientWithTLS(server, f.TLSConfig)
	}
	token := strings.TrimSpace(f.Viper.GetString("token"))
	return sdk.NewHTTPClient(server, token)
}

// tlsConfigFromResolved decodes the base64 PEM cert/key/CA material a mTLS
// context carries (see clientconfig.Resolved) into a real *tls.Config: the
// client certificate goes in Certificates (proving this identity to the
// server, which is mandatory once tls.enabled is set -- see
// internal/apiserver's authenticate()), and the CA cert goes in RootCAs
// (so this client trusts the server's self-signed TLS certificate, which
// isn't in any public trust store). Returns nil, nil when resolved carries
// no cert material at all -- the ordinary bearer-token case.
func tlsConfigFromResolved(resolved *clientconfig.Resolved) (*tls.Config, error) {
	if resolved.ClientCertificateData == "" {
		return nil, nil
	}
	certPEM, err := base64.StdEncoding.DecodeString(resolved.ClientCertificateData)
	if err != nil {
		return nil, fmt.Errorf("decode client-certificate-data: %w", err)
	}
	keyPEM, err := base64.StdEncoding.DecodeString(resolved.ClientKeyData)
	if err != nil {
		return nil, fmt.Errorf("decode client-key-data: %w", err)
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("parse client certificate/key: %w", err)
	}
	tlsConfig := &tls.Config{Certificates: []tls.Certificate{cert}}
	if resolved.CertificateAuthorityData != "" {
		caPEM, err := base64.StdEncoding.DecodeString(resolved.CertificateAuthorityData)
		if err != nil {
			return nil, fmt.Errorf("decode certificate-authority-data: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(caPEM) {
			return nil, fmt.Errorf("parse certificate-authority-data")
		}
		tlsConfig.RootCAs = pool
	}
	return tlsConfig, nil
}

// RequireToken gives commands that need a session a clear error instead of
// a bare 401 from the server when no credential is configured yet -- either
// a bearer token or an mTLS client certificate (f.TLSConfig, see
// cmd/sentinelctl/cmd/serviceaccount_credential.go) satisfies this.
func (f *Factory) RequireToken() error {
	if f.TLSConfig != nil {
		return nil
	}
	if strings.TrimSpace(f.Viper.GetString("token")) == "" {
		return fmt.Errorf("not logged in: run `sentinelctl login --server <url> --token <jwt>`, or pass --token")
	}
	return nil
}

// RequireProvider gives `ask` a clear error instead of silently falling
// back to the server's default provider when nothing has been selected.
func (f *Factory) RequireProvider() (string, error) {
	provider := strings.TrimSpace(f.Viper.GetString("provider"))
	if provider == "" {
		return "", fmt.Errorf("no provider selected: run `sentinelctl use-provider <name>` (see `sentinelctl get providers`), or pass --provider")
	}
	return provider, nil
}

func NewSentinelctlCommand() *cobra.Command {
	v := viper.New()
	factory := &Factory{Viper: v}

	root := &cobra.Command{
		Use:   "sentinelctl",
		Short: "sentinelctl controls the Sentinel AI governance control plane",
		Long: "sentinelctl controls the Sentinel AI governance control plane: apply resources,\n" +
			"inspect providers/datasources/policies, ask governed questions, and\n" +
			"review the audit trail.",
		SilenceUsage:  true,
		SilenceErrors: false,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			configPath, _ := cmd.Flags().GetString("sentinelconfig")
			if configPath == "" {
				configPath = clientconfig.DefaultPath()
			}
			factory.ConfigPath = configPath
			cfg, err := clientconfig.Load(configPath)
			if err != nil {
				return fmt.Errorf("load sentinelconfig: %w", err)
			}
			factory.Config = cfg
			contextName, _ := cmd.Flags().GetString("context")
			resolved, err := cfg.Resolve(contextName)
			if err != nil {
				return fmt.Errorf("resolve sentinelconfig: %w", err)
			}
			factory.ContextName = resolved.ContextName
			v.SetDefault("server", firstNonEmpty(resolved.Server, "http://127.0.0.1:8080"))
			v.SetDefault("token", resolved.Token)
			v.SetDefault("provider", resolved.Provider)
			tlsConfig, err := tlsConfigFromResolved(resolved)
			if err != nil {
				return fmt.Errorf("resolve mTLS credentials: %w", err)
			}
			factory.TLSConfig = tlsConfig
			return nil
		},
	}

	flags := root.PersistentFlags()
	flags.String("server", "", "Sentinel API server URL (overrides sentinelconfig)")
	flags.String("token", "", "bearer token (overrides sentinelconfig)")
	flags.String("provider", "", "LLM provider name to use (overrides sentinelconfig; see `sentinelctl use-provider`)")
	flags.String("sentinelconfig", "", "path to the sentinelctl config file (default $SENTINELCONFIG or ~/.sentinel/config.yaml)")
	flags.String("context", "", "name of the sentinelconfig context to use (default: current-context)")
	_ = v.BindPFlag("server", flags.Lookup("server"))
	_ = v.BindPFlag("token", flags.Lookup("token"))
	_ = v.BindPFlag("provider", flags.Lookup("provider"))
	v.SetEnvPrefix("SENTINEL")
	v.AutomaticEnv()

	root.AddCommand(NewCmdLogin(factory))
	root.AddCommand(NewCmdUseProvider(factory))
	root.AddCommand(NewCmdApply(factory))
	root.AddCommand(NewCmdGet(factory))
	root.AddCommand(NewCmdDescribe(factory))
	root.AddCommand(NewCmdEdit(factory))
	root.AddCommand(NewCmdAsk(factory))
	root.AddCommand(NewCmdAudit(factory))
	root.AddCommand(NewCmdToken(config.Default()))
	root.AddCommand(NewCmdServiceAccounts())
	root.AddCommand(NewCmdConfig(factory))
	root.AddCommand(NewCmdGitBackup())
	return root
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
