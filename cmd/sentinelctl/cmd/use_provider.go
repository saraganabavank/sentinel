package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/example/sentinel/cmd/sentinelctl/clientconfig"
	"github.com/example/sentinel/internal/resource"
)

func NewCmdUseProvider(f *Factory) *cobra.Command {
	return &cobra.Command{
		Use:   "use-provider NAME",
		Short: "Select which LLMProvider sentinelctl ask talks to",
		Long: "use-provider validates that NAME exists (see `sentinelctl get providers`) and\n" +
			"saves it to the sentinelconfig file. Every later `ask` uses it automatically\n" +
			"until you run use-provider again.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := f.RequireToken(); err != nil {
				return err
			}
			name := args[0]
			resp, err := f.Client().Get(cmd.Context(), "providers", name)
			if err != nil {
				return fmt.Errorf("provider %q not found: %w", name, err)
			}
			items, err := decodeList[resource.LLMProvider](resp.Payload, true)
			if err != nil {
				return err
			}
			provider := items[0]
			if provider.Status.Phase != resource.PhaseReady {
				fmt.Printf("Warning: provider %q is not Ready yet (phase=%q) — ask may fail until its controller finishes reconciling.\n", name, provider.Status.Phase)
			}
			cfg := &clientconfig.Config{Server: f.Config.Server, Token: f.Config.Token, Subject: f.Config.Subject, Tenant: f.Config.Tenant, Roles: f.Config.Roles, Provider: name}
			if err := clientconfig.Save(f.ConfigPath, cfg); err != nil {
				return fmt.Errorf("save sentinelconfig: %w", err)
			}
			fmt.Printf("Using provider %q\n", name)
			return nil
		},
	}
}
