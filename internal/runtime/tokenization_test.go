package runtime

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
)

var accountTokenPattern = regexp.MustCompile(`ACCT-[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

type capturedPrompt struct {
	System string
	User   string
}

// newCapturingLLMServer is a scripted fake LLM endpoint, like
// newScriptedLLMServer, but it also records every prompt it receives so
// tests can assert on exactly what text reached "the LLM" — the entire
// point of the Tokenization Gateway is that this is never the raw query.
// When the tool-selection system prompt's user turn contains an ACCT
// token, the tool call it scripts back references that same token as an
// argument, mimicking how a real model would echo back an identifier it
// was given.
func newCapturingLLMServer() (server *httptest.Server, prompts func() []capturedPrompt) {
	var mu sync.Mutex
	var captured []capturedPrompt

	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		mu.Lock()
		captured = append(captured, capturedPrompt{System: system, User: user})
		mu.Unlock()

		var content string
		switch {
		case strings.Contains(system, "Choose exactly one tool"):
			if token := accountTokenPattern.FindString(user); token != "" {
				content = fmt.Sprintf(`{"tool":"search_transactions","args":{"status":"failed","account_id":%q}}`, token)
			} else {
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

	return server, func() []capturedPrompt {
		mu.Lock()
		defer mu.Unlock()
		out := make([]capturedPrompt, len(captured))
		copy(out, captured)
		return out
	}
}

// TestTokenizationGatewayGroundedQuery is the manual-test scenario from the
// spec, automated: a query containing a real account number should reach
// the LLM only as a token, reach the MCP server only as the real value, and
// reach the user (the caller of /v1/ask, already authenticated and
// authorized for this query) as real, human-readable data — see
// DefaultResponseBuilder.Build in internal/dataplane/service.go.
func TestTokenizationGatewayGroundedQuery(t *testing.T) {
	llmServer, prompts := newCapturingLLMServer()
	env := buildMCPTestEnv(t, llmServer)
	defer env.close()

	resp, status := env.ask(t, "show transactions for account 1234567890")
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d: %+v", status, resp)
	}

	// What the LLM received: tokenized, never the raw account number.
	seen := prompts()
	if len(seen) == 0 {
		t.Fatal("expected at least one captured LLM call")
	}
	var sawToken bool
	for _, p := range seen {
		if strings.Contains(p.User, "1234567890") {
			t.Fatalf("raw account number leaked into an LLM prompt: %q", p.User)
		}
		if accountTokenPattern.MatchString(p.User) {
			sawToken = true
		}
	}
	if !sawToken {
		t.Fatalf("expected at least one LLM prompt to contain an ACCT- token, got: %+v", seen)
	}

	// What the MCP server received: the real value, detokenized, inside
	// the network boundary.
	if env.mockMCP.CallCount() != 1 {
		t.Fatalf("expected exactly 1 MCP call, got %d", env.mockMCP.CallCount())
	}
	lastCall := env.mockMCP.LastCall()
	if lastCall.Arguments["account_id"] != "1234567890" {
		t.Fatalf("expected the MCP server to receive the real account number, got %v", lastCall.Arguments["account_id"])
	}

	// What the user received: the real value — /v1/ask's caller is the
	// authorized human this query was for, not a third party to protect
	// the response from.
	if !strings.Contains(resp.Answer, "1234567890") {
		t.Fatalf("expected the real account number in the final answer, got: %s", resp.Answer)
	}
	if accountTokenPattern.MatchString(resp.Answer) {
		t.Fatalf("a vault token leaked into the human-facing answer instead of the real value: %s", resp.Answer)
	}

	// Audit log: tokenized query, token IDs only, purge confirmed.
	record := env.latestAuditRecord(t)
	if record.TokenizedQuery == "" {
		t.Fatal("expected a non-empty tokenized_query on the audit record")
	}
	if strings.Contains(record.TokenizedQuery, "1234567890") {
		t.Fatalf("audit record's tokenized_query must never contain the raw value, got: %s", record.TokenizedQuery)
	}
	if record.EntitiesTokenized < 1 {
		t.Fatalf("expected entities_tokenized >= 1, got %d", record.EntitiesTokenized)
	}
	if !record.VaultPurged {
		t.Fatal("expected vault_purged to be true on the audit record")
	}
	for _, used := range record.TokensUsed {
		if strings.Contains(used, "1234567890") {
			t.Fatal("audit record's tokens_used must contain token IDs only, never real values")
		}
	}
}

// TestTokenizationGatewayKnowledgeQuerySkipsVaultEntirely confirms Step 2's
// bypass: a knowledge query with no sensitive entities in it produces an
// audit record with no tokenization fields set at all, because
// handleTokenizedFlow (and therefore vault.New) is never even called for
// the knowledge branch.
func TestTokenizationGatewayKnowledgeQuerySkipsVaultEntirely(t *testing.T) {
	llmServer, _ := newCapturingLLMServer()
	env := buildMCPTestEnv(t, llmServer)
	defer env.close()

	resp, status := env.ask(t, "what is AML compliance and what are the RBI reporting rules?")
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d: %+v", status, resp)
	}
	record := env.latestAuditRecord(t)
	if record.QueryType != "knowledge" {
		t.Fatalf("expected query_type knowledge, got %q", record.QueryType)
	}
	if record.TokenizedQuery != "" {
		t.Fatalf("expected no tokenized_query for a knowledge query, got %q", record.TokenizedQuery)
	}
	if record.EntitiesTokenized != 0 {
		t.Fatalf("expected 0 entities_tokenized for a knowledge query, got %d", record.EntitiesTokenized)
	}
	if record.VaultPurged {
		t.Fatal("expected vault_purged to be false for a knowledge query — no vault was ever created")
	}
}

// TestTokenizationGatewaySameValueTwiceOneToken exercises idempotency
// end-to-end: the same account number appearing twice in one query must
// reach the LLM as the same token both times.
func TestTokenizationGatewaySameValueTwiceOneToken(t *testing.T) {
	llmServer, prompts := newCapturingLLMServer()
	env := buildMCPTestEnv(t, llmServer)
	defer env.close()

	resp, status := env.ask(t, "compare account 1234567890 against account 1234567890 last month")
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d: %+v", status, resp)
	}
	seen := prompts()
	var tokens []string
	for _, p := range seen {
		tokens = append(tokens, accountTokenPattern.FindAllString(p.User, -1)...)
	}
	if len(tokens) < 2 {
		t.Fatalf("expected the account token to appear at least twice across prompts, got: %v", tokens)
	}
	for _, tok := range tokens[1:] {
		if tok != tokens[0] {
			t.Fatalf("expected the same token every time, got %v", tokens)
		}
	}
	record := env.latestAuditRecord(t)
	if record.EntitiesTokenized != 1 {
		t.Fatalf("expected exactly 1 distinct entity for a repeated value, got %d", record.EntitiesTokenized)
	}
}
