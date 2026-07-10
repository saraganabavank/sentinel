package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/example/sentinel/internal/apiserver"
	"github.com/example/sentinel/internal/auth"
	"github.com/example/sentinel/internal/config"
	"github.com/example/sentinel/internal/mcp"
	"github.com/example/sentinel/internal/resource"
)

// newScriptedLLMServer is a fake OpenAI-compatible endpoint that scripts its
// reply from the system/user prompt content, the same way the manual smoke
// test did — a "refund" query asks for the denied tool, otherwise it picks
// search_transactions; hybrid/knowledge system prompts get a plain-text reply.
func newScriptedLLMServer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		var system, user string
		for _, m := range req.Messages {
			if m.Role == "system" {
				system = m.Content
			}
			if m.Role == "user" {
				user = m.Content
			}
		}
		var content string
		switch {
		case strings.Contains(system, "Choose exactly one tool"):
			lower := strings.ToLower(user)
			switch {
			case strings.Contains(lower, "refund"):
				content = `{"tool":"refund_payment","args":{"transaction_id":"txn_001"}}`
			default:
				content = `{"tool":"search_transactions","args":{"status":"failed","time_range":"last_10h"}}`
			}
		case strings.Contains(system, "real data fetched"):
			content = fmt.Sprintf("Combined analysis based on the data and regulations for: %s", user)
		default:
			content = fmt.Sprintf("Knowledge answer for: %s", user)
		}
		resp := map[string]any{"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": content}}}}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
}

type mcpTestEnv struct {
	app       *App
	server    *httptest.Server
	llmServer *httptest.Server
	mockMCP   *mcp.MockMCPServer
	token     string
}

func (e *mcpTestEnv) close() {
	e.server.Close()
	e.llmServer.Close()
	e.mockMCP.Close()
	_ = e.app.Close(context.Background())
}

// apply splits a multi-document YAML blob on "---" and posts each document
// separately: /v1/apply only parses the first document in whatever body
// it's given (same as sentinelctl apply, which does this splitting
// client-side before ever calling the endpoint).
func (e *mcpTestEnv) apply(t *testing.T, yamlDoc string) {
	t.Helper()
	for _, doc := range strings.Split(yamlDoc, "\n---\n") {
		doc = strings.TrimSpace(doc)
		if doc == "" {
			continue
		}
		req, err := http.NewRequest(http.MethodPost, e.server.URL+"/v1/apply", bytes.NewReader([]byte(doc)))
		if err != nil {
			t.Fatalf("new apply request: %v", err)
		}
		req.Header.Set("Authorization", "Bearer "+e.token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("apply request: %v", err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("apply failed: %s: %s", resp.Status, string(body))
		}
	}
}

func (e *mcpTestEnv) ask(t *testing.T, prompt string) (*apiserver.AskResponse, int) {
	t.Helper()
	payload, _ := json.Marshal(apiserver.AskRequest{Prompt: prompt, Provider: "test-openai"})
	req, err := http.NewRequest(http.MethodPost, e.server.URL+"/v1/ask", bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("new ask request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+e.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("ask request: %v", err)
	}
	defer resp.Body.Close()
	var out apiserver.AskResponse
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return &out, resp.StatusCode
}

func (e *mcpTestEnv) latestAuditRecord(t *testing.T) resource.AuditRecordSpec {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, e.server.URL+"/v1/audit?tail=1", nil)
	if err != nil {
		t.Fatalf("new audit request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+e.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("audit request: %v", err)
	}
	defer resp.Body.Close()
	var records []resource.AuditRecord
	if err := json.NewDecoder(resp.Body).Decode(&records); err != nil {
		t.Fatalf("decode audit records: %v", err)
	}
	if len(records) == 0 {
		t.Fatal("expected at least one audit record")
	}
	return records[0].Spec
}

func newMCPTestEnv(t *testing.T) *mcpTestEnv {
	t.Helper()
	return buildMCPTestEnv(t, newScriptedLLMServer())
}

// buildMCPTestEnv is newMCPTestEnv's setup, parameterized on the LLM
// server so tests that need to script/capture LLM traffic differently
// (e.g. the tokenization tests) can reuse the same DataSource/Policy/mock
// MCP wiring without duplicating it.
func buildMCPTestEnv(t *testing.T, llmServer *httptest.Server) *mcpTestEnv {
	t.Helper()
	ctx := context.Background()
	app, err := Build(ctx, config.Default())
	if err != nil {
		t.Fatalf("build app: %v", err)
	}
	server := httptest.NewServer(app.Server.Handler())
	mockMCP := mcp.NewMockMCPServer()

	token, err := app.JWT.Issue(ctx, auth.Identity{Subject: "support@example.com", Tenant: "acme", Roles: []string{"support"}})
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	env := &mcpTestEnv{app: app, server: server, llmServer: llmServer, mockMCP: mockMCP, token: token}

	env.apply(t, fmt.Sprintf(`
apiVersion: sentinel.io/v1
kind: Secret
metadata: {name: test-openai-secret}
spec: {data: {apiKey: sk-test}}
---
apiVersion: sentinel.io/v1
kind: Secret
metadata: {name: test-mcp-secret}
spec: {authType: jwt, token: test-mcp-token}
---
apiVersion: sentinel.io/v1
kind: LLMProvider
metadata: {name: test-openai}
spec:
  provider: openai
  model: gpt-4o
  endpoint: %s/v1/chat/completions
  method: POST
  secretRef: test-openai-secret
  authType: Bearer
---
apiVersion: sentinel.io/v1
kind: DataSource
metadata: {name: bankA-payment-mcp}
spec:
  type: mcp
  transport: http
  endpoint: %s
  secretRef: test-mcp-secret
---
apiVersion: sentinel.io/v1
kind: Policy
metadata: {name: support-policy}
spec:
  role: support
  allowedDataSources:
    - name: bankA-payment-mcp
      allowedTools: [search_transactions, get_customer_profile]
      deniedTools: [refund_payment]
    - name: default
      allowedTools: [SearchTransactions]
`, llmServer.URL, mockMCP.URL()))

	waitUntilReady(t, env)
	return env
}

func waitUntilReady(t *testing.T, env *mcpTestEnv) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		provResp, code := doGet(t, env, "/v1/providers/test-openai")
		dsResp, dsCode := doGet(t, env, "/v1/datasources/bankA-payment-mcp")
		if code == http.StatusOK && dsCode == http.StatusOK {
			var provider resource.LLMProvider
			var ds resource.DataSource
			_ = json.Unmarshal(provResp, &provider)
			_ = json.Unmarshal(dsResp, &ds)
			if provider.Status.Phase == resource.PhaseReady && ds.Status.Phase == resource.PhaseReady {
				return
			}
		}
		select {
		case <-deadline:
			t.Fatal("timed out waiting for provider/datasource to become Ready")
		default:
			time.Sleep(20 * time.Millisecond)
		}
	}
}

func doGet(t *testing.T, env *mcpTestEnv, path string) ([]byte, int) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, env.server.URL+path, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+env.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	return buf.Bytes(), resp.StatusCode
}

func TestKnowledgeQuery(t *testing.T) {
	env := newMCPTestEnv(t)
	defer env.close()

	resp, status := env.ask(t, "what is AML compliance and what are the RBI reporting rules?")
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d: %+v", status, resp)
	}
	if env.mockMCP.CallCount() != 0 {
		t.Fatalf("expected no MCP calls for a knowledge query, got %d", env.mockMCP.CallCount())
	}
	if resp.Answer == "" {
		t.Fatal("expected a non-empty answer")
	}
	record := env.latestAuditRecord(t)
	if record.QueryType != "knowledge" {
		t.Fatalf("expected audit query_type knowledge, got %q", record.QueryType)
	}
	if record.MCPSource != "" {
		t.Fatalf("expected empty mcp_source for a knowledge query, got %q", record.MCPSource)
	}
}

func TestGroundedQueryViaMCP(t *testing.T) {
	env := newMCPTestEnv(t)
	defer env.close()

	resp, status := env.ask(t, "show failed transactions in the last 10 hours")
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d: %+v", status, resp)
	}
	if env.mockMCP.CallCount() != 1 {
		t.Fatalf("expected exactly 1 MCP call, got %d", env.mockMCP.CallCount())
	}
	lastCall := env.mockMCP.LastCall()
	if lastCall.ToolName != "search_transactions" {
		t.Fatalf("expected search_transactions, got %q", lastCall.ToolName)
	}
	if lastCall.TenantID == "" {
		t.Fatal("expected non-empty tenant_id in the MCP call")
	}
	// /v1/ask's caller is already the authenticated, authorized human this
	// query was made on behalf of, so the answer carries real data, not
	// vault tokens or masking's irreversible "****"/"[REDACTED]". Tokens
	// exist only for a second LLM call (see TestHybridQuery), never for
	// the human-facing response — see DefaultResponseBuilder.Build in
	// internal/dataplane/service.go.
	if !strings.Contains(resp.Answer, "1234567890") || !strings.Contains(resp.Answer, "123-45-6789") {
		t.Fatalf("expected real account_number/ssn in the answer, got: %s", resp.Answer)
	}
	if strings.Contains(resp.Answer, "ACCT-") || strings.Contains(resp.Answer, "SSN-") {
		t.Fatalf("vault token leaked into the human-facing answer instead of the real value: %s", resp.Answer)
	}
	record := env.latestAuditRecord(t)
	if record.QueryType != "grounded" {
		t.Fatalf("expected audit query_type grounded, got %q", record.QueryType)
	}
	if record.MCPSource != "bankA-payment-mcp" {
		t.Fatalf("expected audit mcp_source bankA-payment-mcp, got %q", record.MCPSource)
	}
	if record.Tool != "search_transactions" {
		t.Fatalf("expected audit tool_name search_transactions, got %q", record.Tool)
	}
}

func TestHybridQuery(t *testing.T) {
	env := newMCPTestEnv(t)
	defer env.close()

	resp, status := env.ask(t, "are the failed transactions for customer C001 suspicious according to RBI guidelines?")
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d: %+v", status, resp)
	}
	if env.mockMCP.CallCount() < 1 {
		t.Fatal("expected at least 1 MCP call for a hybrid query")
	}
	if !strings.Contains(resp.Answer, "Combined analysis") {
		t.Fatalf("expected the hybrid follow-up answer, got: %s", resp.Answer)
	}
	// The scripted LLM echoes its own prompt back into the reply (see
	// newScriptedLLMServer's "real data fetched" case), so resp.Answer
	// here doubles as a window into exactly what the second (hybrid) LLM
	// call actually received: it must be the tokenized copy, not real
	// data — same protection the tool-selection call already gets — and
	// since the LLM only ever saw tokens, whatever it echoes back must be
	// detokenized before it reaches the human caller of /v1/ask.
	if !strings.Contains(resp.Answer, "1234567890") || !strings.Contains(resp.Answer, "123-45-6789") {
		t.Fatalf("expected the real account_number/ssn detokenized into the final answer, got: %s", resp.Answer)
	}
	if strings.Contains(resp.Answer, "ACCT-") || strings.Contains(resp.Answer, "SSN-") {
		t.Fatalf("a vault token leaked into the human-facing hybrid answer undetokenized: %s", resp.Answer)
	}
	record := env.latestAuditRecord(t)
	if record.QueryType != "hybrid" {
		t.Fatalf("expected audit query_type hybrid, got %q", record.QueryType)
	}
}

func TestDeniedToolBlocked(t *testing.T) {
	env := newMCPTestEnv(t)
	defer env.close()

	resp, status := env.ask(t, "refund transaction txn_001 for customer C001")
	if status != http.StatusForbidden {
		t.Fatalf("expected 403, got %d: %+v", status, resp)
	}
	if env.mockMCP.CallCount() != 0 {
		t.Fatalf("expected 0 MCP calls for a denied tool, got %d", env.mockMCP.CallCount())
	}
	record := env.latestAuditRecord(t)
	if record.Status != "denied" {
		t.Fatalf("expected audit status denied, got %q", record.Status)
	}
	if record.Tool != "refund_payment" {
		t.Fatalf("expected audit tool_name refund_payment, got %q", record.Tool)
	}
	if record.DenialReason == "" {
		t.Fatal("expected a non-empty denial_reason")
	}
}
