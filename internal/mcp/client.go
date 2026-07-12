// Package mcp is Sentinel's Model Context Protocol client: it discovers and
// invokes tools exposed by external MCP servers over JSON-RPC 2.0, so
// DataSource resources can point at real MCP servers instead of requiring a
// native Go Tool implementation for every integration. HTTPClient speaks the
// real MCP Streamable HTTP transport (initialize handshake, session
// tracking, SSE-framed responses) -- see its doc comment.
package mcp

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/saraganabavank/sentinel/internal/resource"
)

// mcpProtocolVersion is the protocol version HTTPClient advertises during
// the initialize handshake -- see the Streamable HTTP transport spec at
// modelcontextprotocol.io/specification/2025-06-18/basic/transports.
const mcpProtocolVersion = "2025-06-18"

type MCPParameter struct {
	Name        string
	Type        string // "string" | "number" | "boolean"
	Description string
	Required    bool
	Enum        []string
}

// MCPTool describes one tool an MCP server exposes. DataSource and
// Permission are populated by the registry/PolicyController, never by the
// MCP server itself.
type MCPTool struct {
	Name        string
	Description string
	Parameters  []MCPParameter
	Permission  string
	DataSource  string
}

type MCPCallRequest struct {
	ToolName  string
	Arguments map[string]any
	TenantID  string
	UserID    string
	RequestID string
}

type MCPCallResponse struct {
	Result  []byte
	IsError bool
	Error   string
}

// MCPClient is transport-agnostic: HTTPClient, SSEClient, and StdioClient
// all implement it the same way callers use it.
type MCPClient interface {
	Discover(ctx context.Context) ([]MCPTool, error)
	Call(ctx context.Context, req MCPCallRequest) (MCPCallResponse, error)
	Ping(ctx context.Context) error
	Close() error
}

// --- JSON-RPC 2.0 wire types, shared by every transport ---

type jsonRPCRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      string `json:"id,omitempty"` // omitted entirely -> a JSON-RPC notification (e.g. notifications/initialized)
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      string          `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type toolListResult struct {
	Tools []toolWire `json:"tools"`
}

type toolWire struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	InputSchema struct {
		Type       string `json:"type"`
		Properties map[string]struct {
			Type        schemaType `json:"type"`
			Description string     `json:"description"`
			Enum        []string   `json:"enum,omitempty"`
		} `json:"properties"`
		Required []string `json:"required"`
	} `json:"inputSchema"`
}

// schemaType decodes a JSON Schema "type" keyword, which per spec is
// either a single string ("number") or an array of strings for a union/
// nullable type (["null","number"] — what jsonschema-go emits for a Go
// pointer field, a common way to express an optional parameter). Sentinel
// only ever renders this as descriptive text for the LLM prompt (see
// formatToolCatalog in internal/dataplane/service.go), so it's normalized
// to one string here, dropping "null" since optionality is already
// conveyed separately via the parameter's Required flag.
type schemaType string

func (t *schemaType) UnmarshalJSON(data []byte) error {
	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		*t = schemaType(single)
		return nil
	}
	var list []string
	if err := json.Unmarshal(data, &list); err != nil {
		return fmt.Errorf("decode schema type: %w", err)
	}
	kept := list[:0:0]
	for _, v := range list {
		if v != "null" {
			kept = append(kept, v)
		}
	}
	if len(kept) == 0 {
		kept = list
	}
	*t = schemaType(strings.Join(kept, "|"))
	return nil
}

func decodeTools(result toolListResult) []MCPTool {
	tools := make([]MCPTool, 0, len(result.Tools))
	for _, wire := range result.Tools {
		params := make([]MCPParameter, 0, len(wire.InputSchema.Properties))
		for name, prop := range wire.InputSchema.Properties {
			params = append(params, MCPParameter{
				Name:        name,
				Type:        string(prop.Type),
				Description: prop.Description,
				Required:    containsStr(wire.InputSchema.Required, name),
				Enum:        prop.Enum,
			})
		}
		tools = append(tools, MCPTool{Name: wire.Name, Description: wire.Description, Parameters: params})
	}
	return tools
}

type sentinelMeta struct {
	TenantID  string `json:"tenant_id"`
	UserID    string `json:"user_id"`
	RequestID string `json:"request_id"`
}

type toolCallParams struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
	Sentinel  sentinelMeta   `json:"_sentinel"`
}

type toolCallResult struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	// IsError distinguishes "the tool ran and reported an error" (this
	// field) from "the JSON-RPC call itself failed" (jsonRPCResponse.Error)
	// — MCP's CallToolResult carries both, and a validation failure comes
	// back as a *successful* JSON-RPC response with IsError:true and the
	// error message as plain-text Content, not JSON. Without checking this,
	// that plain-text message gets treated as the tool's real result and
	// fails downstream JSON decoding with a confusing "invalid character"
	// error instead of a clean tool-error message.
	IsError bool `json:"isError,omitempty"`
}

func decodeCallResult(result toolCallResult) []byte {
	var combined strings.Builder
	for _, item := range result.Content {
		combined.WriteString(item.Text)
	}
	return []byte(combined.String())
}

func containsStr(values []string, target string) bool {
	for _, v := range values {
		if strings.EqualFold(v, target) {
			return true
		}
	}
	return false
}

// HTTPClient speaks MCP's real Streamable HTTP transport — covers Type
// "mcp" DataSources with Transport "http". Every session starts with an
// initialize handshake (capturing the server's Mcp-Session-Id, when it
// issues one) followed by a notifications/initialized notification, per
// the MCP spec; ordinary tools/list and tools/call requests only flow
// after that. The handshake runs once per client instance and is cached —
// see ensureInitialized — since one HTTPClient is held for the lifetime of
// a DataSource (see internal/controllers/datasource_controller.go) and
// reused across many requests. Responses may come back as a single JSON
// body or as an SSE-framed stream (Content-Type: text/event-stream);
// parseRPCResponse handles both, so this also still works unmodified
// against MockMCPServer's plain-JSON test double.
type HTTPClient struct {
	endpoint   string
	authHeader string
	authValue  string
	client     *http.Client

	mu          sync.Mutex
	sessionID   string
	initialized bool
}

// NewHTTPClient builds the auth header from secret, per its AuthType:
// jwt/apikey -> Bearer <token>, basic -> Basic base64(user:pass),
// mtls -> a client certificate on the transport (no Authorization header).
func NewHTTPClient(endpoint string, secret resource.SecretSpec) (*HTTPClient, error) {
	transport := &http.Transport{
		MaxIdleConns:        10,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}
	authHeader, authValue := "", ""
	switch strings.ToLower(secret.AuthType) {
	case resource.SecretAuthTypeJWT, resource.SecretAuthTypeAPIKey:
		authHeader, authValue = "Authorization", "Bearer "+secret.Token
	case resource.SecretAuthTypeBasic:
		authHeader = "Authorization"
		authValue = "Basic " + base64.StdEncoding.EncodeToString([]byte(secret.Username+":"+secret.Password))
	case resource.SecretAuthTypeMTLS:
		cert, err := tls.X509KeyPair([]byte(secret.ClientCert), []byte(secret.ClientKey))
		if err != nil {
			return nil, fmt.Errorf("load mtls client certificate: %w", err)
		}
		transport.TLSClientConfig = &tls.Config{Certificates: []tls.Certificate{cert}}
	}
	return &HTTPClient{
		endpoint:   endpoint,
		authHeader: authHeader,
		authValue:  authValue,
		client:     &http.Client{Timeout: 30 * time.Second, Transport: transport},
	}, nil
}

// roundTrip does the actual POST: id == "" produces a JSON-RPC notification
// (no response body expected in the JSON-RPC sense, even though the HTTP
// call itself still returns a response). sessionID, when non-empty, is
// attached as Mcp-Session-Id per the Streamable HTTP session protocol.
func (c *HTTPClient) roundTrip(ctx context.Context, method string, params any, id, sessionID string) (*http.Response, error) {
	body, err := json.Marshal(jsonRPCRequest{JSONRPC: "2.0", ID: id, Method: method, Params: params})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	// Both media types are required by the MCP spec: the server may answer
	// with a single JSON body or an SSE-framed stream, and won't know which
	// until it starts responding.
	req.Header.Set("Accept", "application/json, text/event-stream")
	if c.authHeader != "" {
		req.Header.Set(c.authHeader, c.authValue)
	}
	if sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}
	return c.client.Do(req)
}

// request sends a real JSON-RPC request (expects a response) and returns
// any Mcp-Session-Id the server handed back, so callers can persist it.
func (c *HTTPClient) request(ctx context.Context, method string, params any, sessionID string, out any) (respSessionID string, err error) {
	resp, err := c.roundTrip(ctx, method, params, uuid.NewString(), sessionID)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	respSessionID = resp.Header.Get("Mcp-Session-Id")
	if resp.StatusCode >= 300 {
		return respSessionID, fmt.Errorf("mcp server returned %s: %s", resp.Status, strings.TrimSpace(string(payload)))
	}
	rpcResp, err := parseRPCResponse(resp.Header.Get("Content-Type"), payload)
	if err != nil {
		return respSessionID, err
	}
	if rpcResp.Error != nil {
		return respSessionID, fmt.Errorf("mcp error %d: %s", rpcResp.Error.Code, rpcResp.Error.Message)
	}
	if out != nil && len(rpcResp.Result) > 0 {
		if err := json.Unmarshal(rpcResp.Result, out); err != nil {
			return respSessionID, err
		}
	}
	return respSessionID, nil
}

// notify sends a JSON-RPC notification (no id, no expected response body)
// — used for notifications/initialized, the second half of the handshake.
func (c *HTTPClient) notify(ctx context.Context, method string, params any, sessionID string) error {
	resp, err := c.roundTrip(ctx, method, params, "", sessionID)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("mcp server returned %s for notification %q", resp.Status, method)
	}
	return nil
}

// ensureInitialized performs the initialize -> notifications/initialized
// handshake exactly once per client, per the MCP spec: every other method
// is rejected until it completes. Safe for concurrent callers — the lock
// is held for the whole handshake, so only the first caller pays for it.
func (c *HTTPClient) ensureInitialized(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.initialized {
		return nil
	}
	params := map[string]any{
		"protocolVersion": mcpProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "sentinel", "version": "1.0.0"},
	}
	sessionID, err := c.request(ctx, "initialize", params, "", nil)
	if err != nil {
		return fmt.Errorf("mcp initialize handshake: %w", err)
	}
	if sessionID != "" {
		c.sessionID = sessionID
	}
	if err := c.notify(ctx, "notifications/initialized", map[string]any{}, c.sessionID); err != nil {
		return fmt.Errorf("mcp notifications/initialized: %w", err)
	}
	c.initialized = true
	return nil
}

// parseRPCResponse decodes a JSON-RPC response body, transparently
// handling both a real MCP server's SSE-framed stream and a plain JSON
// body (what Sentinel's own MockMCPServer test double still returns).
func parseRPCResponse(contentType string, payload []byte) (jsonRPCResponse, error) {
	if strings.Contains(contentType, "text/event-stream") {
		return parseSSERPCResponse(payload)
	}
	var resp jsonRPCResponse
	if err := json.Unmarshal(payload, &resp); err != nil {
		return jsonRPCResponse{}, fmt.Errorf("decode mcp response: %w", err)
	}
	return resp, nil
}

// parseSSERPCResponse extracts the JSON-RPC response from an SSE-framed
// body ("event: message\ndata: {...}\n\n", possibly several events in one
// stream). It returns the last event that decodes into a JSON-RPC
// response, since a Streamable HTTP POST response's final event is the
// actual method result.
func parseSSERPCResponse(payload []byte) (jsonRPCResponse, error) {
	normalized := strings.ReplaceAll(string(payload), "\r\n", "\n")
	var last jsonRPCResponse
	found := false
	for _, event := range strings.Split(normalized, "\n\n") {
		var dataLines []string
		for _, line := range strings.Split(event, "\n") {
			if data, ok := strings.CutPrefix(strings.TrimSpace(line), "data:"); ok {
				dataLines = append(dataLines, strings.TrimSpace(data))
			}
		}
		if len(dataLines) == 0 {
			continue
		}
		var resp jsonRPCResponse
		if err := json.Unmarshal([]byte(strings.Join(dataLines, "\n")), &resp); err != nil {
			continue
		}
		last, found = resp, true
	}
	if !found {
		return jsonRPCResponse{}, fmt.Errorf("decode mcp sse response: no data event found in %d bytes", len(payload))
	}
	return last, nil
}

func (c *HTTPClient) doRPC(ctx context.Context, method string, params any, out any) error {
	if err := c.ensureInitialized(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	sessionID := c.sessionID
	c.mu.Unlock()
	respSessionID, err := c.request(ctx, method, params, sessionID, out)
	if respSessionID != "" && respSessionID != sessionID {
		c.mu.Lock()
		c.sessionID = respSessionID
		c.mu.Unlock()
	}
	return err
}

func (c *HTTPClient) Discover(ctx context.Context) ([]MCPTool, error) {
	var result toolListResult
	if err := c.doRPC(ctx, "tools/list", map[string]any{}, &result); err != nil {
		return nil, err
	}
	return decodeTools(result), nil
}

func (c *HTTPClient) Call(ctx context.Context, req MCPCallRequest) (MCPCallResponse, error) {
	params := toolCallParams{
		Name:      req.ToolName,
		Arguments: req.Arguments,
		Sentinel:  sentinelMeta{TenantID: req.TenantID, UserID: req.UserID, RequestID: req.RequestID},
	}
	var result toolCallResult
	if err := c.doRPC(ctx, "tools/call", params, &result); err != nil {
		return MCPCallResponse{IsError: true, Error: err.Error()}, err
	}
	resultBytes := decodeCallResult(result)
	if result.IsError {
		msg := string(resultBytes)
		return MCPCallResponse{IsError: true, Error: msg}, fmt.Errorf("mcp tool %q returned an error: %s", req.ToolName, msg)
	}
	return MCPCallResponse{Result: resultBytes}, nil
}

// Ping only confirms the HTTP round trip succeeds — it deliberately
// doesn't go through the initialize handshake or require the server to
// recognize a "ping" JSON-RPC method (MCP doesn't mandate one), since even
// a "session not initialized" or "method not found" JSON-RPC-level error
// still proves the server is reachable and authenticated.
func (c *HTTPClient) Ping(ctx context.Context) error {
	resp, err := c.roundTrip(ctx, "ping", map[string]any{}, uuid.NewString(), "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("mcp server rejected credentials: %s", resp.Status)
	}
	return nil
}

// Close best-effort terminates the MCP session per spec ("clients that no
// longer need a particular session SHOULD send an HTTP DELETE") — a server
// that doesn't support it (405, or no session concept at all) is fine to
// ignore, the session simply expires server-side on its own.
func (c *HTTPClient) Close() error {
	c.mu.Lock()
	sessionID := c.sessionID
	c.mu.Unlock()
	if sessionID == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodDelete, c.endpoint, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Mcp-Session-Id", sessionID)
	if c.authHeader != "" {
		req.Header.Set(c.authHeader, c.authValue)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

var _ MCPClient = (*HTTPClient)(nil)
