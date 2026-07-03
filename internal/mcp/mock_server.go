package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
)

// MockMCPServer is a lightweight in-process MCP server for integration
// tests (internal/mcp's own tests and internal/runtime's cross-package
// tests). It's a regular source file, not _test.go: Go test files aren't
// importable across package boundaries, and internal/runtime's integration
// tests need this same mock server.
type MockMCPServer struct {
	server *httptest.Server
	mu     sync.Mutex
	calls  []MCPCallRequest
}

func NewMockMCPServer() *MockMCPServer {
	m := &MockMCPServer{}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	return m
}

type mockIncomingRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      string          `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func (m *MockMCPServer) handle(w http.ResponseWriter, r *http.Request) {
	var req mockIncomingRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		m.writeError(w, req.ID, -32700, "parse error")
		return
	}
	switch req.Method {
	case "tools/list":
		m.handleToolsList(w, req)
	case "tools/call":
		m.handleToolsCall(w, req)
	default:
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: json.RawMessage(`{}`)})
	}
}

func (m *MockMCPServer) handleToolsList(w http.ResponseWriter, req mockIncomingRequest) {
	result := map[string]any{
		"tools": []map[string]any{
			{
				"name":        "search_transactions",
				"description": "Search transactions by status and time range",
				"inputSchema": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"status":      map[string]any{"type": "string", "enum": []string{"failed", "success", "suspicious", "pending"}},
						"time_range":  map[string]any{"type": "string", "description": "e.g. last_10h, last_24h, last_7d"},
						"customer_id": map[string]any{"type": "string", "description": "optional customer filter"},
					},
					"required": []string{"status"},
				},
			},
			{
				"name":        "get_customer_profile",
				"description": "Get customer profile by customer ID",
				"inputSchema": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"customer_id": map[string]any{"type": "string"},
					},
					"required": []string{"customer_id"},
				},
			},
		},
	}
	resultRaw, _ := json.Marshal(result)
	m.writeResult(w, req.ID, resultRaw)
}

func (m *MockMCPServer) handleToolsCall(w http.ResponseWriter, req mockIncomingRequest) {
	var params toolCallParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		m.writeError(w, req.ID, -32602, "invalid params")
		return
	}
	if params.Sentinel == (sentinelMeta{}) {
		m.writeError(w, req.ID, -32000, "missing _sentinel metadata")
		return
	}
	if params.Sentinel.TenantID == "" {
		m.writeError(w, req.ID, -32000, "missing _sentinel.tenant_id")
		return
	}

	m.mu.Lock()
	m.calls = append(m.calls, MCPCallRequest{
		ToolName:  params.Name,
		Arguments: params.Arguments,
		TenantID:  params.Sentinel.TenantID,
		UserID:    params.Sentinel.UserID,
		RequestID: params.Sentinel.RequestID,
	})
	m.mu.Unlock()

	var text string
	switch params.Name {
	case "search_transactions":
		text = `[{"id":"txn_001","status":"failed","amount":450.00,"account_number":"1234567890","ssn":"123-45-6789","customer_name":"John Smith","timestamp":"2026-07-01T10:00:00Z"},` +
			`{"id":"txn_002","status":"failed","amount":230.00,"account_number":"0987654321","ssn":"987-65-4321","customer_name":"Jane Doe","timestamp":"2026-07-01T11:00:00Z"}]`
	case "get_customer_profile":
		text = `{"customer_id":"C001","name":"John Smith","account_number":"1234567890","ssn":"123-45-6789","email":"john.smith@example.com","phone":"+91-9876543210","kyc_status":"verified","risk_score":0.3}`
	default:
		m.writeError(w, req.ID, -32601, "unknown tool "+params.Name)
		return
	}
	result := map[string]any{"content": []map[string]any{{"type": "text", "text": text}}}
	resultRaw, _ := json.Marshal(result)
	m.writeResult(w, req.ID, resultRaw)
}

func (m *MockMCPServer) writeResult(w http.ResponseWriter, id string, result json.RawMessage) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(jsonRPCResponse{JSONRPC: "2.0", ID: id, Result: result})
}

func (m *MockMCPServer) writeError(w http.ResponseWriter, id string, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(jsonRPCResponse{JSONRPC: "2.0", ID: id, Error: &jsonRPCError{Code: code, Message: message}})
}

func (m *MockMCPServer) CallCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.calls)
}

func (m *MockMCPServer) LastCall() MCPCallRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.calls) == 0 {
		return MCPCallRequest{}
	}
	return m.calls[len(m.calls)-1]
}

func (m *MockMCPServer) AllCalls() []MCPCallRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]MCPCallRequest, len(m.calls))
	copy(out, m.calls)
	return out
}

func (m *MockMCPServer) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = nil
}

func (m *MockMCPServer) URL() string { return m.server.URL }

func (m *MockMCPServer) Close() { m.server.Close() }
