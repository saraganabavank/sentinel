package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/saraganabavank/sentinel/internal/clientconfig"
	"github.com/saraganabavank/sentinel/pkg/sdk"
)

func NewCmdLogin(f *Factory) *cobra.Command {
	var server string
	var token string
	var contextName string

	cmd := &cobra.Command{
		Use:   "login",
		Short: "Authenticate sentinelctl against a Sentinel server",
		Long: "login validates a bearer token against the server's /v1/whoami endpoint and\n" +
			"saves it as a cluster+user+context in the sentinelconfig file (making that\n" +
			"context current), so later commands don't need --token. Tokens are minted\n" +
			"out-of-band by a Sentinel operator via `sentinelctl token issue`. Use\n" +
			"--context to log into a named context other than the current one, without\n" +
			"disturbing any others already in the file.",
		RunE: func(cmd *cobra.Command, args []string) error {
			if server == "" {
				server = f.Viper.GetString("server")
			}
			if token == "" {
				return fmt.Errorf("--token is required (an operator can mint one with `sentinelctl token issue`)")
			}
			if contextName == "" {
				contextName = firstNonEmpty(f.ContextName, "default")
			}
			identity, err := sdk.NewHTTPClient(server, token).Whoami(cmd.Context())
			if err != nil {
				return fmt.Errorf("login failed: %w", err)
			}
			cfg := f.Config
			if cfg == nil {
				cfg, err = clientconfig.Load(f.ConfigPath)
				if err != nil {
					return fmt.Errorf("load sentinelconfig: %w", err)
				}
			}
			cfg.UpsertCluster(contextName, clientconfig.Cluster{Server: server})
			cfg.UpsertUser(contextName, clientconfig.User{
				Token:   token,
				Subject: identity.Subject,
				Tenant:  identity.Tenant,
				Roles:   identity.Roles,
			})
			// Keep a previously selected provider for this same context;
			// switching servers under a different context name starts clean.
			provider := ""
			if existing := cfg.FindContext(contextName); existing != nil {
				provider = existing.Provider
			}
			cfg.UpsertContext(contextName, clientconfig.Context{Cluster: contextName, User: contextName, Provider: provider})
			cfg.CurrentContext = contextName
			if err := clientconfig.Save(f.ConfigPath, cfg); err != nil {
				return fmt.Errorf("save sentinelconfig: %w", err)
			}
			fmt.Printf("Logged in as %s (tenant %q, roles %v)\n", identity.Subject, identity.Tenant, identity.Roles)
			fmt.Printf("Context %q written to %s and set as current\n", contextName, f.ConfigPath)
			return nil
		},
	}
	cmd.Flags().StringVar(&server, "server", "", "Sentinel API server URL")
	cmd.Flags().StringVar(&token, "token", "", "bearer token to validate and save")
	cmd.Flags().StringVar(&contextName, "context", "", "name of the context to create/update (default: current-context, or \"default\")")
	return cmd
}
