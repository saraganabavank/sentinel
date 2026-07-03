package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/example/sentinel/cmd/sentinelctl/clientconfig"
	"github.com/example/sentinel/pkg/sdk"
)

func NewCmdLogin(f *Factory) *cobra.Command {
	var server string
	var token string

	cmd := &cobra.Command{
		Use:   "login",
		Short: "Authenticate sentinelctl against a Sentinel server",
		Long: "login validates a bearer token against the server's /v1/whoami endpoint and\n" +
			"caches it (with the server URL) to the sentinelconfig file, so later commands\n" +
			"don't need --token. Tokens are minted out-of-band by a Sentinel operator via\n" +
			"`sentinelctl token issue`.",
		RunE: func(cmd *cobra.Command, args []string) error {
			if server == "" {
				server = f.Viper.GetString("server")
			}
			if token == "" {
				return fmt.Errorf("--token is required (an operator can mint one with `sentinelctl token issue`)")
			}
			identity, err := sdk.NewHTTPClient(server, token).Whoami(cmd.Context())
			if err != nil {
				return fmt.Errorf("login failed: %w", err)
			}
			cfg := &clientconfig.Config{
				Server:  server,
				Token:   token,
				Subject: identity.Subject,
				Tenant:  identity.Tenant,
				Roles:   identity.Roles,
			}
			// Keep a previously selected provider only if we're logging
			// back into the same server; switching servers invalidates it.
			if f.Config != nil && f.Config.Server == server {
				cfg.Provider = f.Config.Provider
			}
			if err := clientconfig.Save(f.ConfigPath, cfg); err != nil {
				return fmt.Errorf("save sentinelconfig: %w", err)
			}
			fmt.Printf("Logged in as %s (tenant %q, roles %v)\n", identity.Subject, identity.Tenant, identity.Roles)
			fmt.Printf("Config written to %s\n", f.ConfigPath)
			return nil
		},
	}
	cmd.Flags().StringVar(&server, "server", "", "Sentinel API server URL")
	cmd.Flags().StringVar(&token, "token", "", "bearer token to validate and save")
	return cmd
}
