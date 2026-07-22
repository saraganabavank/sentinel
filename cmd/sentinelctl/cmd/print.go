package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"gopkg.in/yaml.v3"
)

// resourceAliases maps both singular and plural spellings to the plural
// route segment the API server registers, e.g. `sentinelctl get provider`
// and `sentinelctl get providers` both resolve to "providers".
var resourceAliases = map[string]string{
	"provider": "providers", "providers": "providers", "llmprovider": "providers",
	"datasource": "datasources", "datasources": "datasources",
	"policy": "policies", "policies": "policies",
	"secret": "secrets", "secrets": "secrets",
	"piipolicy": "piipolicies", "piipolicies": "piipolicies",
	"serviceaccount": "serviceaccounts", "serviceaccounts": "serviceaccounts",
	"policybinding": "policybindings", "policybindings": "policybindings",
	"gitbackup": "gitbackups", "gitbackups": "gitbackups",
}

func normalizeResourceType(raw string) (string, error) {
	if plural, ok := resourceAliases[strings.ToLower(strings.TrimSpace(raw))]; ok {
		return plural, nil
	}
	return "", fmt.Errorf("unknown resource type %q (expected providers|datasources|policies|secrets|piipolicies|serviceaccounts|policybindings|gitbackups)", raw)
}

// printResourceYAML and printResourceJSON back `get -o yaml`/`-o json`.
// They work off the raw JSON payload generically (no per-Kind switch, so
// every resource type — including future ones — gets this for free, the
// same way kubectl's -o yaml doesn't need a printer registered per Kind):
// a single resource prints as itself, a list is wrapped in a "List"
// envelope, matching `kubectl get TYPE -o yaml` with no NAME given.
func printResourceYAML(payload []byte, single bool) error {
	obj, err := decodeGenericManifest(payload, single)
	if err != nil {
		return err
	}
	out, err := yaml.Marshal(obj)
	if err != nil {
		return fmt.Errorf("encode yaml: %w", err)
	}
	fmt.Print(string(out))
	return nil
}

func printResourceJSON(payload []byte, single bool) error {
	obj, err := decodeGenericManifest(payload, single)
	if err != nil {
		return err
	}
	out, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return fmt.Errorf("encode json: %w", err)
	}
	fmt.Println(string(out))
	return nil
}

// decodeGenericManifest decodes into map[string]any / []map[string]any
// rather than a typed resource.* struct: every resource already carries
// its own apiVersion/kind/metadata/spec/status in the JSON payload the
// server sends, so there's nothing type-specific left to add here.
func decodeGenericManifest(payload []byte, single bool) (any, error) {
	if single {
		var obj map[string]any
		if err := json.Unmarshal(payload, &obj); err != nil {
			return nil, err
		}
		return obj, nil
	}
	var items []map[string]any
	if err := json.Unmarshal(payload, &items); err != nil {
		return nil, err
	}
	return map[string]any{
		"apiVersion": "v1",
		"kind":       "List",
		"items":      items,
	}, nil
}

func decodeList[T any](payload []byte, single bool) ([]T, error) {
	if single {
		var item T
		if err := json.Unmarshal(payload, &item); err != nil {
			return nil, err
		}
		return []T{item}, nil
	}
	var items []T
	if err := json.Unmarshal(payload, &items); err != nil {
		return nil, err
	}
	return items, nil
}

type tableWriter struct {
	w *tabwriter.Writer
}

func newTableWriter(headers ...string) *tableWriter {
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, strings.Join(headers, "\t"))
	return &tableWriter{w: w}
}

func (t *tableWriter) Row(cols ...string) {
	fmt.Fprintln(t.w, strings.Join(cols, "\t"))
}

func (t *tableWriter) Flush() error {
	return t.w.Flush()
}

// describeApplied peeks apiVersion/kind/metadata.name out of an apply
// response for a kubectl-style confirmation line, e.g. "llmprovider.sentinel.io/openai-prod applied".
func describeApplied(payload []byte) string {
	var peek struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
		Metadata   struct {
			Name string `json:"name"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(payload, &peek); err != nil || peek.Kind == "" {
		return "resource applied"
	}
	group := "sentinel.io"
	if idx := strings.Index(peek.APIVersion, "/"); idx > 0 {
		group = peek.APIVersion[:idx]
	}
	return fmt.Sprintf("%s.%s/%s applied", strings.ToLower(peek.Kind), group, peek.Metadata.Name)
}

// splitYAMLDocuments splits a multi-document YAML file (separated by "---")
// into individual documents, matching `kubectl apply -f` accepting a file
// with several resources in it.
func splitYAMLDocuments(data []byte) [][]byte {
	var docs [][]byte
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	for {
		var doc yaml.Node
		if err := decoder.Decode(&doc); err != nil {
			break
		}
		encoded, err := yaml.Marshal(&doc)
		if err != nil {
			continue
		}
		if len(strings.TrimSpace(string(encoded))) == 0 {
			continue
		}
		docs = append(docs, encoded)
	}
	return docs
}
