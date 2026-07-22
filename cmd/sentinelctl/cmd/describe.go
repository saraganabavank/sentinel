package cmd

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/saraganabavank/sentinel/internal/apiserver"
	"github.com/saraganabavank/sentinel/internal/resource"
	"github.com/saraganabavank/sentinel/pkg/sdk"
)

func NewCmdDescribe(f *Factory) *cobra.Command {
	return &cobra.Command{
		Use:   "describe TYPE NAME",
		Short: "Show detailed information about a Sentinel resource",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := f.RequireToken(); err != nil {
				return err
			}
			plural, err := normalizeResourceType(args[0])
			if err != nil {
				return err
			}
			name := args[1]
			client := f.Client()
			// Secrets have no GET-by-name route (they're write-only — see
			// newSecretApplyEndpoint) — describe them from the redacted
			// list instead, same as `get secrets` does.
			if plural == "secrets" {
				return describeSecret(cmd, client, name)
			}
			resp, err := client.Get(cmd.Context(), plural, name)
			if err != nil {
				return err
			}
			return printDescribe(plural, resp.Payload)
		},
	}
}

func describeSecret(cmd *cobra.Command, client *sdk.HTTPClient, name string) error {
	resp, err := client.List(cmd.Context(), "secrets")
	if err != nil {
		return fmt.Errorf("list secrets: %w", err)
	}
	items, err := decodeList[apiserver.RedactedSecret](resp.Payload, false)
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.Name != name {
			continue
		}
		fmt.Printf("Name:         %s\n", item.Name)
		fmt.Printf("Kind:         Secret\n")
		fmt.Printf("Auth Type:    %s\n", item.AuthType)
		fmt.Printf("Age:          %s\n", ageString(item.CreationTimestamp))
		fmt.Println("(values are write-only — Sentinel never returns them over HTTP)")
		return nil
	}
	return fmt.Errorf("secret %q not found", name)
}

func printDescribe(plural string, payload []byte) error {
	switch plural {
	case "providers":
		var p resource.LLMProvider
		if err := json.Unmarshal(payload, &p); err != nil {
			return err
		}
		fmt.Printf("Name:         %s\n", p.Metadata.Name)
		fmt.Printf("API Version:  %s\n", p.APIVersion)
		fmt.Printf("Kind:         %s\n", p.Kind)
		fmt.Printf("Provider:     %s\n", p.Spec.Provider)
		fmt.Printf("Model:        %s\n", p.Spec.Model)
		fmt.Printf("Endpoint:     %s\n", p.Spec.Endpoint)
		fmt.Printf("Secret Ref:   %s\n", p.Spec.SecretRef)
		printStatus(p.Status)
	case "datasources":
		var d resource.DataSource
		if err := json.Unmarshal(payload, &d); err != nil {
			return err
		}
		fmt.Printf("Name:         %s\n", d.Metadata.Name)
		fmt.Printf("API Version:  %s\n", d.APIVersion)
		fmt.Printf("Kind:         %s\n", d.Kind)
		fmt.Printf("Type:         %s\n", d.Spec.Type)
		fmt.Printf("Host:         %s\n", d.Spec.Host)
		fmt.Printf("Database:     %s\n", d.Spec.Database)
		fmt.Printf("Transport:    %s\n", d.Spec.Transport)
		fmt.Printf("Endpoint:     %s\n", d.Spec.Endpoint)
		fmt.Printf("Secret Ref:   %s\n", d.Spec.SecretRef)
		fmt.Printf("Tools:        %s\n", joinOrDash(d.Spec.Tools))
		printStatus(d.Status)
	case "policies":
		var p resource.Policy
		if err := json.Unmarshal(payload, &p); err != nil {
			return err
		}
		fmt.Printf("Name:         %s\n", p.Metadata.Name)
		fmt.Printf("API Version:  %s\n", p.APIVersion)
		fmt.Printf("Kind:         %s\n", p.Kind)
		fmt.Printf("Role:         %s\n", p.Spec.Role)
		fmt.Println("Datasources:")
		if len(p.Spec.AllowedDataSources) == 0 {
			fmt.Println("  <none>")
		}
		for _, ds := range p.Spec.AllowedDataSources {
			fmt.Printf("  %s\n", ds.Name)
			fmt.Printf("    Allowed:  %s\n", joinOrDash(ds.AllowedTools))
			fmt.Printf("    Denied:   %s\n", joinOrDash(ds.DeniedTools))
		}
		printStatus(p.Status)
	case "piipolicies":
		var p resource.PIIPolicy
		if err := json.Unmarshal(payload, &p); err != nil {
			return err
		}
		fmt.Printf("Name:         %s\n", p.Metadata.Name)
		fmt.Printf("API Version:  %s\n", p.APIVersion)
		fmt.Printf("Kind:         %s\n", p.Kind)
		fmt.Printf("Domain:       %s\n", p.Spec.Domain)
		fmt.Println("Rules:")
		if len(p.Spec.Rules) == 0 {
			fmt.Println("  <none>")
		}
		for _, rule := range p.Spec.Rules {
			fmt.Printf("  %s\n", rule.Name)
			fmt.Printf("    Type:     %s\n", rule.Type)
			fmt.Printf("    Pattern:  %s\n", rule.Pattern)
			fmt.Printf("    Action:   %s\n", rule.Action)
		}
		printStatus(p.Status)
	case "serviceaccounts":
		var sa resource.ServiceAccount
		if err := json.Unmarshal(payload, &sa); err != nil {
			return err
		}
		fmt.Printf("Name:            %s\n", sa.Metadata.Name)
		fmt.Printf("API Version:     %s\n", sa.APIVersion)
		fmt.Printf("Kind:            %s\n", sa.Kind)
		fmt.Printf("Description:     %s\n", sa.Spec.Description)
		printStatus(sa.Status)
	case "policybindings":
		var pb resource.PolicyBinding
		if err := json.Unmarshal(payload, &pb); err != nil {
			return err
		}
		fmt.Printf("Name:            %s\n", pb.Metadata.Name)
		fmt.Printf("API Version:     %s\n", pb.APIVersion)
		fmt.Printf("Kind:            %s\n", pb.Kind)
		fmt.Printf("Service Account: %s\n", pb.Spec.ServiceAccount)
		fmt.Printf("Policy:          %s\n", pb.Spec.Policy)
		printStatus(pb.Status)
	case "gitbackups":
		var gb resource.GitBackup
		if err := json.Unmarshal(payload, &gb); err != nil {
			return err
		}
		fmt.Printf("Name:              %s\n", gb.Metadata.Name)
		fmt.Printf("API Version:       %s\n", gb.APIVersion)
		fmt.Printf("Kind:              %s\n", gb.Kind)
		fmt.Printf("Repo URL:          %s\n", gb.Spec.RepoURL)
		fmt.Printf("Branch:            %s\n", branchOrDefault(gb.Spec.Branch))
		fmt.Printf("Path:              %s\n", gb.Spec.Path)
		fmt.Printf("Secret Ref:        %s\n", gb.Spec.SecretRef)
		fmt.Printf("Sync Interval:     %ds\n", gb.Spec.SyncIntervalSeconds)
		fmt.Printf("Include Secrets:   %v\n", gb.Spec.IncludeSecretsOrDefault())
		printStatus(gb.Status)
	}
	return nil
}

func printStatus(status resource.Status) {
	fmt.Printf("Phase:        %s\n", status.Phase)
	fmt.Println("Conditions:")
	if len(status.Conditions) == 0 {
		fmt.Println("  <none>")
		return
	}
	tw := newTableWriter("  TYPE", "STATUS", "REASON", "MESSAGE", "LAST TRANSITION")
	for _, c := range status.Conditions {
		tw.Row("  "+c.Type, string(c.Status), c.Reason, c.Message, c.LastTransitionTime.Format("2006-01-02T15:04:05Z"))
	}
	_ = tw.Flush()
}
