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
	"tool": "tools", "tools": "tools",
	"policy": "policies", "policies": "policies",
	"secret": "secrets", "secrets": "secrets",
	"piipolicy": "piipolicies", "piipolicies": "piipolicies",
}

func normalizeResourceType(raw string) (string, error) {
	if plural, ok := resourceAliases[strings.ToLower(strings.TrimSpace(raw))]; ok {
		return plural, nil
	}
	return "", fmt.Errorf("unknown resource type %q (expected providers|datasources|tools|policies|secrets|piipolicies)", raw)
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
