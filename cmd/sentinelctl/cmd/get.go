package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/example/sentinel/internal/apiserver"
	"github.com/example/sentinel/internal/resource"
	"github.com/example/sentinel/pkg/sdk"
)

func NewCmdGet(f *Factory) *cobra.Command {
	var watch bool
	cmd := &cobra.Command{
		Use:   "get TYPE [NAME]",
		Short: "Display one or many Sentinel resources",
		Long: "get TYPE lists every resource of that type; get TYPE NAME shows just one.\n" +
			"TYPE is one of: providers, datasources, tools, policies, secrets (singular forms also work).\n" +
			"--watch/-w prints the current list, then keeps streaming further changes\n" +
			"(put/delete) until interrupted — the same convention `kubectl get --watch` uses.",
		Args: cobra.RangeArgs(1, 2),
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
			if watch {
				if single {
					return fmt.Errorf("--watch doesn't support a single NAME yet; run `sentinelctl get %s --watch` and filter client-side", plural)
				}
				return runWatch(cmd, client, plural)
			}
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
	cmd.Flags().BoolVarP(&watch, "watch", "w", false, "watch for changes after listing")
	return cmd
}

// runWatch prints the current list, then streams further put/delete events
// as they arrive, one line each, until the connection ends (server restart,
// or the user interrupts with Ctrl-C).
func runWatch(cmd *cobra.Command, client *sdk.HTTPClient, plural string) error {
	resp, err := client.List(cmd.Context(), plural)
	if err != nil {
		return err
	}
	if err := printResourceTable(plural, resp.Payload, false); err != nil {
		return err
	}
	events, err := client.Watch(cmd.Context(), plural)
	if err != nil {
		return fmt.Errorf("watch failed: %w", err)
	}
	for event := range events {
		if err := printWatchEvent(plural, event); err != nil {
			fmt.Fprintf(os.Stderr, "warning: %v\n", err)
		}
	}
	return nil
}

// printWatchEvent prints one line per event: EVENT, NAME, and whatever
// summary columns printResourceTable shows for that kind — Object is nil
// for a delete, so there's nothing beyond EVENT/NAME to print then.
func printWatchEvent(plural string, event sdk.WatchEvent) error {
	eventType := event.Type
	if len(event.Object) == 0 {
		fmt.Printf("%-8s %-30s\n", eventType, event.Name)
		return nil
	}
	switch plural {
	case "providers":
		var p resource.LLMProvider
		if err := json.Unmarshal(event.Object,&p); err != nil {
			return err
		}
		fmt.Printf("%-8s %-30s %-12s %-16s %s\n", eventType, p.Metadata.Name, p.Spec.Provider, p.Spec.Model, p.Status.Phase)
	case "datasources":
		var d resource.DataSource
		if err := json.Unmarshal(event.Object,&d); err != nil {
			return err
		}
		fmt.Printf("%-8s %-30s %-12s %s\n", eventType, d.Metadata.Name, d.Spec.Type, d.Status.Phase)
	case "tools":
		var t resource.Tool
		if err := json.Unmarshal(event.Object,&t); err != nil {
			return err
		}
		fmt.Printf("%-8s %-30s %-16s %s\n", eventType, t.Metadata.Name, t.Spec.Datasource, t.Status.Phase)
	case "policies":
		var p resource.Policy
		if err := json.Unmarshal(event.Object,&p); err != nil {
			return err
		}
		fmt.Printf("%-8s %-30s %s\n", eventType, p.Metadata.Name, p.Spec.Role)
	case "secrets":
		var s apiserver.RedactedSecret
		if err := json.Unmarshal(event.Object,&s); err != nil {
			return err
		}
		fmt.Printf("%-8s %-30s %s\n", eventType, s.Name, s.AuthType)
	case "piipolicies":
		var p resource.PIIPolicy
		if err := json.Unmarshal(event.Object, &p); err != nil {
			return err
		}
		fmt.Printf("%-8s %-30s %-12s %-6d %s\n", eventType, p.Metadata.Name, p.Spec.Domain, len(p.Spec.Rules), p.Status.Phase)
	default:
		fmt.Printf("%-8s %-30s\n", eventType, event.Name)
	}
	return nil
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
	case "piipolicies":
		items, err := decodeList[resource.PIIPolicy](payload, single)
		if err != nil {
			return err
		}
		tw := newTableWriter("NAME", "DOMAIN", "RULES", "PHASE", "AGE")
		for _, p := range items {
			tw.Row(p.Metadata.Name, p.Spec.Domain, fmt.Sprintf("%d", len(p.Spec.Rules)), string(p.Status.Phase), ageString(p.Metadata.CreationTimestamp))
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
