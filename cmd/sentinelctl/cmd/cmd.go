// Package cmd registers every sentinelctl subcommand, one file and one
// NewCmdXxx(f *Factory) constructor per verb, mirroring kubectl's
// cmd/kubectl/cmd/ pattern (NewKubectlCommand assembling NewCmdGet,
// NewCmdApply, etc. via cmds.AddCommand).
package cmd

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/example/sentinel/internal/clientconfig"
	"github.com/example/sentinel/internal/config"
	"github.com/example/sentinel/pkg/sdk"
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
}

func (f *Factory) Client() *sdk.HTTPClient {
	server := strings.TrimRight(f.Viper.GetString("server"), "/")
	token := strings.TrimSpace(f.Viper.GetString("token"))
	return sdk.NewHTTPClient(server, token)
}

// RequireToken gives commands that need a session a clear error instead of
// a bare 401 from the server when no token is configured yet.
func (f *Factory) RequireToken() error {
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
			"inspect providers/datasources/tools/policies, ask governed questions, and\n" +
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
	root.AddCommand(NewCmdConfig(factory))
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
