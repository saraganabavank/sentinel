package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPProviderSendsAuthAndParsesToolIntent(t *testing.T) {
	var gotMethod, gotAuth, gotContentType string
	var gotBody chatRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotAuth = r.Header.Get("Authorization")
		gotContentType = r.Header.Get("Content-Type")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		resp := chatResponse{Choices: []chatChoice{{Message: chatMessage{
			Role:    "assistant",
			Content: `{"tool":"SearchTransactions","args":{"status":"failed","hours":10}}`,
		}}}}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	provider := NewHTTPProvider(HTTPProviderConfig{
		Name:       "openai-prod",
		Endpoint:   server.URL,
		Model:      "gpt-4o",
		AuthType:   "Bearer",
		AuthHeader: "Authorization",
		Credential: "sk-test-key",
	})

	resp, err := provider.Generate(context.Background(), &GenerateRequest{
		SystemPrompt: "Return tool intent only.",
		UserPrompt:   "show failed transactions",
		Tools:        []string{"SearchTransactions"},
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if gotMethod != http.MethodPost {
		t.Fatalf("expected POST, got %s", gotMethod)
	}
	if gotAuth != "Bearer sk-test-key" {
		t.Fatalf("expected Bearer auth header, got %q", gotAuth)
	}
	if gotContentType != "application/json" {
		t.Fatalf("expected application/json content type, got %q", gotContentType)
	}
	if gotBody.Model != "gpt-4o" {
		t.Fatalf("expected model gpt-4o in request body, got %q", gotBody.Model)
	}
	if len(gotBody.Messages) != 2 || gotBody.Messages[1].Content != "show failed transactions" {
		t.Fatalf("unexpected request messages: %#v", gotBody.Messages)
	}
	if resp.ToolName != "SearchTransactions" {
		t.Fatalf("expected tool SearchTransactions, got %q", resp.ToolName)
	}
	if resp.Args["status"] != "failed" {
		t.Fatalf("unexpected args: %#v", resp.Args)
	}
}

func TestHTTPProviderBasicAuth(t *testing.T) {
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("X-Api-Key")
		resp := chatResponse{Choices: []chatChoice{{Message: chatMessage{Content: `{"tool":"SearchLogs","args":{}}`}}}}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	provider := NewHTTPProvider(HTTPProviderConfig{
		Name:       "internal-gateway",
		Endpoint:   server.URL,
		AuthType:   "Basic",
		AuthHeader: "X-Api-Key",
		Credential: "svc-user:svc-pass",
	})

	if _, err := provider.Generate(context.Background(), &GenerateRequest{SystemPrompt: "sys", UserPrompt: "user"}); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if gotAuth == "" || gotAuth == "svc-user:svc-pass" {
		t.Fatalf("expected base64-encoded Basic credential in X-Api-Key, got %q", gotAuth)
	}
}

// A non-JSON reply is not an error: HTTPProvider is a general chat-completion
// primitive, not just a tool planner (e.g. the query classifier asks for a
// plain single-word reply). Callers that need a tool call check ToolName
// themselves, same as before.
func TestHTTPProviderPlainTextResponseIsNotAnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := chatResponse{Choices: []chatChoice{{Message: chatMessage{Content: "just a plain sentence, not JSON"}}}}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	provider := NewHTTPProvider(HTTPProviderConfig{Name: "flaky", Endpoint: server.URL})
	resp, err := provider.Generate(context.Background(), &GenerateRequest{SystemPrompt: "sys", UserPrompt: "user"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if resp.Text != "just a plain sentence, not JSON" {
		t.Fatalf("expected raw text preserved, got %q", resp.Text)
	}
	if resp.ToolName != "" {
		t.Fatalf("expected empty ToolName for a non-JSON reply, got %q", resp.ToolName)
	}
}

func TestHTTPProviderPropagatesServerError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid api key"}`))
	}))
	defer server.Close()

	provider := NewHTTPProvider(HTTPProviderConfig{Name: "unauthed", Endpoint: server.URL})
	_, err := provider.Generate(context.Background(), &GenerateRequest{SystemPrompt: "sys", UserPrompt: "user"})
	if err == nil {
		t.Fatal("expected an error for a non-2xx response")
	}
}
