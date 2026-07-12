package mcp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/saraganabavank/sentinel/internal/resource"
)

func TestMockMCPServerDiscoverAndCall(t *testing.T) {
	mock := NewMockMCPServer()
	defer mock.Close()

	client, err := NewHTTPClient(mock.URL(), resource.SecretSpec{AuthType: resource.SecretAuthTypeJWT, Token: "t"})
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	tools, err := client.Discover(context.Background())
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(tools) != 2 {
		t.Fatalf("expected 2 tools, got %d", len(tools))
	}

	resp, err := client.Call(context.Background(), MCPCallRequest{
		ToolName: "search_transactions", Arguments: map[string]any{"status": "failed"},
		TenantID: "acme", UserID: "support@example.com", RequestID: "r1",
	})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	var txns []map[string]any
	if err := json.Unmarshal(resp.Result, &txns); err != nil {
		t.Fatalf("unmarshal result: %v", err)
	}
	if len(txns) != 2 {
		t.Fatalf("expected 2 transactions, got %d", len(txns))
	}
	if mock.CallCount() != 1 {
		t.Fatalf("expected 1 recorded call, got %d", mock.CallCount())
	}
	if mock.LastCall().TenantID != "acme" {
		t.Fatalf("expected recorded tenant_id acme, got %q", mock.LastCall().TenantID)
	}
}

func TestMockMCPServerRejectsMissingTenantID(t *testing.T) {
	mock := NewMockMCPServer()
	defer mock.Close()

	client, err := NewHTTPClient(mock.URL(), resource.SecretSpec{})
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	_, err = client.Call(context.Background(), MCPCallRequest{ToolName: "search_transactions"})
	if err == nil {
		t.Fatal("expected an error when _sentinel.tenant_id is missing")
	}
	if mock.CallCount() != 0 {
		t.Fatalf("expected the rejected call to not be recorded, got %d", mock.CallCount())
	}
}

func TestMockMCPServerResetClearsCallHistory(t *testing.T) {
	mock := NewMockMCPServer()
	defer mock.Close()
	client, err := NewHTTPClient(mock.URL(), resource.SecretSpec{})
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	_, _ = client.Call(context.Background(), MCPCallRequest{ToolName: "search_transactions", TenantID: "acme"})
	if mock.CallCount() != 1 {
		t.Fatalf("expected 1 call before reset, got %d", mock.CallCount())
	}
	mock.Reset()
	if mock.CallCount() != 0 {
		t.Fatalf("expected 0 calls after reset, got %d", mock.CallCount())
	}
}
