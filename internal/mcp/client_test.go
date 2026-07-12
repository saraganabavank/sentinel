package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/saraganabavank/sentinel/internal/resource"
)

func TestHTTPClientDiscover(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req jsonRPCRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch req.Method {
		case "initialize":
			result, _ := json.Marshal(map[string]any{"protocolVersion": mcpProtocolVersion})
			_ = json.NewEncoder(w).Encode(jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: result})
			return
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
			return
		case "tools/list":
			// falls through below
		default:
			t.Fatalf("unexpected method %s", req.Method)
		}
		result := map[string]any{
			"tools": []map[string]any{
				{
					"name":        "search_transactions",
					"description": "Search transactions by status and time range",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"status":     map[string]any{"type": "string", "enum": []string{"failed", "success"}},
							"time_range": map[string]any{"type": "string", "description": "e.g. last_10h"},
						},
						"required": []string{"status"},
					},
				},
			},
		}
		resultRaw, _ := json.Marshal(result)
		_ = json.NewEncoder(w).Encode(jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: resultRaw})
	}))
	defer server.Close()

	client, err := NewHTTPClient(server.URL, resource.SecretSpec{})
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	tools, err := client.Discover(context.Background())
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(tools) != 1 || tools[0].Name != "search_transactions" {
		t.Fatalf("unexpected tools: %#v", tools)
	}
	if len(tools[0].Parameters) != 2 {
		t.Fatalf("expected 2 parameters, got %d", len(tools[0].Parameters))
	}
	var statusParam *MCPParameter
	for i := range tools[0].Parameters {
		if tools[0].Parameters[i].Name == "status" {
			statusParam = &tools[0].Parameters[i]
		}
	}
	if statusParam == nil || !statusParam.Required {
		t.Fatalf("expected status parameter to be required")
	}
}

func TestHTTPClientCallSendsSentinelMetadata(t *testing.T) {
	var gotParams toolCallParams
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req jsonRPCRequest
		raw := struct {
			Params toolCallParams `json:"params"`
			ID     string         `json:"id"`
		}{}
		_ = json.NewDecoder(r.Body).Decode(&raw)
		gotParams = raw.Params
		req.ID = raw.ID
		result := map[string]any{"content": []map[string]any{{"type": "text", "text": `[{"id":"txn_001"}]`}}}
		resultRaw, _ := json.Marshal(result)
		_ = json.NewEncoder(w).Encode(jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: resultRaw})
	}))
	defer server.Close()

	client, err := NewHTTPClient(server.URL, resource.SecretSpec{AuthType: resource.SecretAuthTypeJWT, Token: "test-token"})
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	resp, err := client.Call(context.Background(), MCPCallRequest{
		ToolName:  "search_transactions",
		Arguments: map[string]any{"status": "failed"},
		TenantID:  "acme",
		UserID:    "support@example.com",
		RequestID: "req-1",
	})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if gotParams.Sentinel.TenantID != "acme" {
		t.Fatalf("expected tenant_id acme in _sentinel metadata, got %#v", gotParams.Sentinel)
	}
	if gotParams.Name != "search_transactions" {
		t.Fatalf("unexpected tool name sent: %q", gotParams.Name)
	}
	if string(resp.Result) != `[{"id":"txn_001"}]` {
		t.Fatalf("unexpected result: %s", resp.Result)
	}
}

func TestHTTPClientCallPropagatesJSONRPCError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req jsonRPCRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		_ = json.NewEncoder(w).Encode(jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCError{Code: 403, Message: "tool not permitted"}})
	}))
	defer server.Close()

	client, err := NewHTTPClient(server.URL, resource.SecretSpec{})
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	resp, err := client.Call(context.Background(), MCPCallRequest{ToolName: "refund_payment"})
	if err == nil {
		t.Fatal("expected an error for a JSON-RPC error response")
	}
	if !resp.IsError {
		t.Fatal("expected IsError to be true")
	}
}

func TestHTTPClientPingToleratesUnknownMethod(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req jsonRPCRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		_ = json.NewEncoder(w).Encode(jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCError{Code: -32601, Message: "method not found"}})
	}))
	defer server.Close()

	client, err := NewHTTPClient(server.URL, resource.SecretSpec{})
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	if err := client.Ping(context.Background()); err != nil {
		t.Fatalf("Ping should tolerate a JSON-RPC 'method not found' error, got: %v", err)
	}
}

func TestHTTPClientPingFailsOnUnauthorized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	client, err := NewHTTPClient(server.URL, resource.SecretSpec{})
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	if err := client.Ping(context.Background()); err == nil {
		t.Fatal("expected Ping to fail on 401")
	}
}

func TestHTTPClientBasicAuthHeader(t *testing.T) {
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		var req jsonRPCRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		result, _ := json.Marshal(map[string]any{"tools": []any{}})
		_ = json.NewEncoder(w).Encode(jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: result})
	}))
	defer server.Close()

	client, err := NewHTTPClient(server.URL, resource.SecretSpec{
		AuthType: resource.SecretAuthTypeBasic,
		Username: "svc",
		Password: "secret",
	})
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	if _, err := client.Discover(context.Background()); err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if gotAuth == "" || gotAuth == "svc:secret" {
		t.Fatalf("expected base64-encoded Basic credential, got %q", gotAuth)
	}
}

func TestHTTPClientMTLSRejectsInvalidCert(t *testing.T) {
	_, err := NewHTTPClient("https://example.invalid", resource.SecretSpec{
		AuthType:   resource.SecretAuthTypeMTLS,
		ClientCert: "not a real cert",
		ClientKey:  "not a real key",
	})
	if err == nil {
		t.Fatal("expected an error constructing an mtls client with an invalid cert/key pair")
	}
}
