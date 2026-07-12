package cmd

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/saraganabavank/sentinel/internal/auth"
	"github.com/saraganabavank/sentinel/internal/config"
)

// NewCmdToken is the operator/dev tool for minting a JWT directly from the
// server's signing secret, independent of the running server (it doesn't
// need --server/--token). `sentinelctl login` consumes tokens minted here.
func NewCmdToken(defaultCfg config.Config) *cobra.Command {
	parent := &cobra.Command{
		Use:   "token",
		Short: "Manage Sentinel JWTs (operator tool)",
	}
	parent.AddCommand(newTokenIssueCommand(defaultCfg))
	return parent
}

func newTokenIssueCommand(defaultCfg config.Config) *cobra.Command {
	var secret string
	var subject string
	var tenant string
	var roles []string
	var issuer string
	var audience string
	var ttlSeconds int

	cmd := &cobra.Command{
		Use:   "issue",
		Short: "Issue a Sentinel JWT for testing or automation",
		RunE: func(cmd *cobra.Command, args []string) error {
			if secret == "" {
				secret = defaultCfg.JWT.SecretRef
			}
			manager := auth.NewManager(secret, issuer, audience, time.Duration(ttlSeconds)*time.Second)
			token, err := manager.Issue(cmd.Context(), auth.Identity{
				Subject: subject,
				Tenant:  tenant,
				Roles:   roles,
				Claims:  map[string]any{"issued_by": "sentinelctl"},
			})
			if err != nil {
				return err
			}
			fmt.Println(token)
			return nil
		},
	}
	cmd.Flags().StringVar(&secret, "secret", "", "JWT signing secret")
	cmd.Flags().StringVar(&subject, "subject", "support@example.com", "JWT subject")
	cmd.Flags().StringVar(&tenant, "tenant", "default", "JWT tenant")
	cmd.Flags().StringSliceVar(&roles, "roles", []string{"support"}, "JWT roles")
	cmd.Flags().StringVar(&issuer, "issuer", defaultCfg.JWT.Issuer, "JWT issuer")
	cmd.Flags().StringVar(&audience, "audience", defaultCfg.JWT.Audience, "JWT audience")
	cmd.Flags().IntVar(&ttlSeconds, "ttl-seconds", defaultCfg.JWT.TTLSeconds, "JWT TTL in seconds")
	return cmd
}
