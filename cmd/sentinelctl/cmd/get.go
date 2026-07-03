package cmd

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/example/sentinel/internal/apiserver"
	"github.com/example/sentinel/internal/resource"
)

func NewCmdGet(f *Factory) *cobra.Command {
	return &cobra.Command{
		Use:   "get TYPE [NAME]",
		Short: "Display one or many Sentinel resources",
		Long:  "get TYPE lists every resource of that type; get TYPE NAME shows just one.\nTYPE is one of: providers, datasources, tools, policies, secrets (singular forms also work).",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := f.RequireToken(); err != nil {
				return err
			}
			plural, err := normalizeResourceType(args[0])
			if err != nil {
				return err
			}
			client := f.Client()
			single := len(args) == 2
			var payload []byte
			if single {
				resp, err := client.Get(cmd.Context(), plural, args[1])
				if err != nil {
					return err
				}
				payload = resp.Payload
			} else {
				resp, err := client.List(cmd.Context(), plural)
				if err != nil {
					return err
				}
				payload = resp.Payload
			}
			return printResourceTable(plural, payload, single)
		},
	}
}

func printResourceTable(plural string, payload []byte, single bool) error {
	switch plural {
	case "providers":
		items, err := decodeList[resource.LLMProvider](payload, single)
		if err != nil {
			return err
		}
		tw := newTableWriter("NAME", "PROVIDER", "MODEL", "PHASE")
		for _, p := range items {
			tw.Row(p.Metadata.Name, p.Spec.Provider, p.Spec.Model, string(p.Status.Phase))
		}
		return tw.Flush()
	case "datasources":
		items, err := decodeList[resource.DataSource](payload, single)
		if err != nil {
			return err
		}
		tw := newTableWriter("NAME", "TYPE", "STATUS", "TOOLS", "AGE")
		for _, d := range items {
			tw.Row(d.Metadata.Name, d.Spec.Type, string(d.Status.Phase), fmt.Sprintf("%d", len(d.Spec.Tools)), ageString(d.Metadata.CreationTimestamp))
		}
		return tw.Flush()
	case "tools":
		items, err := decodeList[resource.Tool](payload, single)
		if err != nil {
			return err
		}
		tw := newTableWriter("NAME", "DATASOURCE", "PERMISSION", "PHASE")
		for _, t := range items {
			tw.Row(t.Metadata.Name, t.Spec.Datasource, t.Spec.Permission, string(t.Status.Phase))
		}
		return tw.Flush()
	case "policies":
		items, err := decodeList[resource.Policy](payload, single)
		if err != nil {
			return err
		}
		tw := newTableWriter("NAME", "ROLE", "DATASOURCES", "AGE")
		for _, p := range items {
			names := make([]string, 0, len(p.Spec.AllowedDataSources))
			for _, ds := range p.Spec.AllowedDataSources {
				names = append(names, ds.Name)
			}
			tw.Row(p.Metadata.Name, p.Spec.Role, joinOrDash(names), ageString(p.Metadata.CreationTimestamp))
		}
		return tw.Flush()
	case "secrets":
		items, err := decodeList[apiserver.RedactedSecret](payload, single)
		if err != nil {
			return err
		}
		tw := newTableWriter("NAME", "TYPE", "AGE")
		for _, sec := range items {
			tw.Row(sec.Name, sec.AuthType, ageString(sec.CreationTimestamp))
		}
		return tw.Flush()
	}
	return nil
}

// ageString mirrors kubectl's AGE column: a short relative duration, or
// "<unknown>" for resources created outside the normal apply path (e.g.
// the built-in default policies seeded at server startup) that never got a
// CreationTimestamp set.
func ageString(t time.Time) string {
	if t.IsZero() {
		return "<unknown>"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func joinOrDash(values []string) string {
	if len(values) == 0 {
		return "<none>"
	}
	out := values[0]
	for _, v := range values[1:] {
		out += "," + v
	}
	return out
}
