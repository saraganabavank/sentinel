package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/saraganabavank/sentinel/internal/apiserver"
	"github.com/saraganabavank/sentinel/pkg/sdk"
)

// secretEditTemplate is what `sentinelctl edit secret NAME` opens for a
// non-existent or existing secret: Secrets are write-only (see
// newSecretApplyEndpoint in internal/apiserver/resources.go — there is no
// GET route for one), so unlike every other kind, edit can't pre-populate
// this file with live values. It's a scaffold to fill in and save, not a
// fetched-then-modified copy.
const secretEditTemplate = `# Secrets are write-only: Sentinel never returns a secret's plaintext
# values over HTTP, so this is a blank scaffold, not the live resource.
# Fill in the fields you need and save to apply.
apiVersion: sentinel.io/v1
kind: Secret
metadata:
  name: %s
spec:
  # generic key/value form, used by LLMProvider/DataSource secretRef:
  # data: {apiKey: ...}
  #
  # typed form, used by MCP datasource credentials:
  # authType: jwt | oauth | mtls | apikey | basic
  # token: ...
  # clientCert: ...
  # clientKey: ...
  # username: ...
  # password: ...
  authType: %s
`

func NewCmdEdit(f *Factory) *cobra.Command {
	return &cobra.Command{
		Use:   "edit TYPE NAME",
		Short: "Edit a Sentinel resource in your editor",
		Long: "edit fetches TYPE NAME, opens it as YAML in $SENTINEL_EDITOR (falling back to\n" +
			"$EDITOR, then vi), and re-applies it if you save changes — the same\n" +
			"fetch/edit/apply loop `kubectl edit` uses. Secrets are the one exception:\n" +
			"since they're write-only, edit opens a blank scaffold instead of live values.",
		Args: cobra.ExactArgs(2),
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

			var original []byte
			if plural == "secrets" {
				authType, err := existingSecretAuthType(cmd, client, name)
				if err != nil {
					return err
				}
				original = []byte(fmt.Sprintf(secretEditTemplate, name, authType))
			} else {
				resp, err := client.Get(cmd.Context(), plural, name)
				if err != nil {
					return fmt.Errorf("get %s %q: %w", plural, name, err)
				}
				yamlDoc, err := jsonToYAML(resp.Payload)
				if err != nil {
					return err
				}
				original = yamlDoc
			}

			edited, err := editInEditor(name, original)
			if err != nil {
				return err
			}
			if bytes.Equal(bytes.TrimSpace(original), bytes.TrimSpace(edited)) {
				fmt.Println("Edit cancelled, no changes made.")
				return nil
			}
			// metadata.name is what apply uses to decide "update this
			// resource" vs. "create a new one" (see applyResource in
			// internal/apiserver/resources.go) — real kubectl treats
			// metadata.name as immutable and rejects a rename the same way,
			// rather than silently creating a second resource under the new
			// name and leaving NAME behind, untouched, under the old one.
			editedName, err := peekMetadataName(edited)
			if err != nil {
				return err
			}
			if editedName == "" {
				return fmt.Errorf("metadata.name is required")
			}
			if editedName != name {
				return fmt.Errorf("metadata.name is immutable: cannot rename %q to %q via edit — this would create a new %s %q and leave %q untouched. Delete %q and apply a new resource named %q instead", name, editedName, plural, editedName, name, name, editedName)
			}
			resp, err := client.Apply(cmd.Context(), &sdk.Request{Payload: edited})
			if err != nil {
				return fmt.Errorf("apply failed: %w", err)
			}
			fmt.Println(describeApplied(resp.Payload) + " (edited)")
			return nil
		},
	}
}

// existingSecretAuthType looks up NAME in the redacted secrets list to
// pre-fill the scaffold's authType, falling back to an empty placeholder
// when the secret doesn't exist yet (edit-to-create).
func existingSecretAuthType(cmd *cobra.Command, client *sdk.HTTPClient, name string) (string, error) {
	resp, err := client.List(cmd.Context(), "secrets")
	if err != nil {
		return "", fmt.Errorf("list secrets: %w", err)
	}
	items, err := decodeList[apiserver.RedactedSecret](resp.Payload, false)
	if err != nil {
		return "", err
	}
	for _, item := range items {
		if item.Name == name {
			return item.AuthType, nil
		}
	}
	return "", nil
}

// peekMetadataName reads just metadata.name out of a resource YAML/JSON
// document, without decoding the rest — the same "peek" approach
// HTTPServer.handleApply uses for kind (see internal/apiserver/server.go),
// applied here to metadata.name instead.
func peekMetadataName(data []byte) (string, error) {
	var peek struct {
		Metadata struct {
			Name string `yaml:"name"`
		} `yaml:"metadata"`
	}
	if err := yaml.Unmarshal(data, &peek); err != nil {
		return "", fmt.Errorf("decode edited resource: %w", err)
	}
	return strings.TrimSpace(peek.Metadata.Name), nil
}

// jsonToYAML round-trips through a generic map so the file offered to the
// editor is clean YAML rather than a raw JSON blob.
func jsonToYAML(payload []byte) ([]byte, error) {
	var generic map[string]any
	if err := json.Unmarshal(payload, &generic); err != nil {
		return nil, fmt.Errorf("decode resource: %w", err)
	}
	return yaml.Marshal(generic)
}

// editInEditor writes content to a temp file, opens it in the user's
// editor, waits for it to exit, and returns whatever's on disk afterward —
// unchanged if the editor exits non-zero (e.g. the user aborted) so the
// caller's unchanged-content check still applies.
func editInEditor(name string, content []byte) ([]byte, error) {
	tmp, err := os.CreateTemp("", "sentinelctl-edit-"+strings.ReplaceAll(name, "/", "-")+"-*.yaml")
	if err != nil {
		return nil, err
	}
	path := tmp.Name()
	defer os.Remove(path)
	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}

	editor := firstNonEmpty(os.Getenv("SENTINEL_EDITOR"), os.Getenv("EDITOR"), "vi")
	c := exec.Command("sh", "-c", editor+` "$1"`, "--", path)
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	if err := c.Run(); err != nil {
		return nil, fmt.Errorf("editor %q failed: %w", editor, err)
	}
	return os.ReadFile(path)
}
