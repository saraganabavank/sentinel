// Package runtime exercises the first end-to-end Sentinel slice.
package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/saraganabavank/sentinel/internal/apiserver"
	"github.com/saraganabavank/sentinel/internal/auth"
	"github.com/saraganabavank/sentinel/internal/config"
	"github.com/saraganabavank/sentinel/internal/resource"
	"github.com/saraganabavank/sentinel/internal/storage"
)

// testConfig returns config.Default() with embedded etcd turned back off:
// config.Default() enables it (see loader.go) so a production sentinel-server
// persists out of the box, but unit tests should stay on the fast,
// hermetic, side-effect-free MemoryClient — a real embedded etcd is already
// exercised for real in internal/storage/embed_test.go, on non-default
// ports so it can't collide with a developer's own etcd.
func testConfig() config.Config {
	cfg := config.Default()
	cfg.Etcd.Embedded = false
	return cfg
}

func TestAskFlow(t *testing.T) {
	ctx := context.Background()
	app, err := Build(ctx, testConfig())
	if err != nil {
		t.Fatalf("build app: %v", err)
	}
	defer func() {
		if err := app.Close(context.Background()); err != nil {
			t.Fatalf("close app: %v", err)
		}
	}()

	server := httptest.NewServer(app.Server.Handler())
	defer server.Close()

	token, err := app.JWT.Issue(ctx, auth.Identity{
		Subject: "support@example.com",
		Tenant:  "acme",
		Roles:   []string{"support"},
	})
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	payload, err := json.Marshal(apiserver.AskRequest{Prompt: "show failed transactions last 10 hours"})
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/v1/ask", bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unexpected status: %s", resp.Status)
	}

	var out apiserver.AskResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if out.Tool != "SearchTransactions" {
		t.Fatalf("unexpected tool: %s", out.Tool)
	}
	if out.AuditID == "" {
		t.Fatal("expected audit id")
	}
	// /v1/ask's caller is already the authenticated, authorized human this
	// query was made on behalf of, so the answer carries real data, not
	// vault tokens or masking's irreversible "****"/"[REDACTED]" — see
	// DefaultResponseBuilder.Build in internal/dataplane/service.go.
	if !strings.Contains(out.Answer, "1234567812345678") {
		t.Fatalf("expected real account number in answer: %s", out.Answer)
	}
	if strings.Contains(out.Answer, "ACCT-") || strings.Contains(out.Answer, "SSN-") {
		t.Fatalf("vault token leaked into the human-facing answer instead of the real value: %s", out.Answer)
	}

	mem, ok := app.Storage.(*storage.MemoryClient)
	if !ok {
		t.Fatalf("expected memory storage client")
	}
	snapshot := mem.Snapshot()
	found := false
	for key, raw := range snapshot {
		if strings.HasPrefix(key, "/sentinel/audit/acme/") {
			found = true
			var record resource.AuditRecord
			if err := json.Unmarshal(raw, &record); err != nil {
				t.Fatalf("unmarshal audit record: %v", err)
			}
			if record.Spec.Tool != "SearchTransactions" {
				t.Fatalf("unexpected audit record tool: %#v", record.Spec.Tool)
			}
			if record.Spec.Status != "succeeded" {
				t.Fatalf("unexpected audit record status: %#v", record.Spec.Status)
			}
		}
	}
	if !found {
		t.Fatal("expected audit record persisted in storage")
	}
}
