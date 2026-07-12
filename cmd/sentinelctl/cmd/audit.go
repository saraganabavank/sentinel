package cmd

import (
	"encoding/json"

	"github.com/spf13/cobra"

	"github.com/saraganabavank/sentinel/internal/resource"
)

func NewCmdAudit(f *Factory) *cobra.Command {
	var tail int
	var tenant string
	cmd := &cobra.Command{
		Use:   "audit",
		Short: "Show recent Sentinel audit events",
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := f.RequireToken(); err != nil {
				return err
			}
			resp, err := f.Client().Audit(cmd.Context(), tail, tenant)
			if err != nil {
				return err
			}
			var records []resource.AuditRecord
			if err := json.Unmarshal(resp.Payload, &records); err != nil {
				return err
			}
			tw := newTableWriter("TIMESTAMP", "TENANT", "USER", "ROLE", "TOOL", "ACTION", "STATUS")
			for _, r := range records {
				tw.Row(r.Spec.Timestamp, r.Spec.Tenant, r.Spec.User, r.Spec.Role, r.Spec.Tool, r.Spec.Action, r.Spec.Status)
			}
			return tw.Flush()
		},
	}
	cmd.Flags().IntVar(&tail, "tail", 20, "number of recent audit events to show")
	cmd.Flags().StringVar(&tenant, "tenant", "", "restrict to a single tenant (default: all tenants)")
	return cmd
}
