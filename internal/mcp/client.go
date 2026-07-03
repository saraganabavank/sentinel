// Package mcp is Sentinel's Model Context Protocol client: it discovers and
// invokes tools exposed by external MCP servers over JSON-RPC 2.0, so
// DataSource resources can point at real MCP servers instead of requiring a
// native Go Tool implementation for every integration.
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
	"time"

	"github.com/google/uuid"

	"github.com/example/sentinel/internal/resource"
)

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
	ID      string `json:"id"`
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
			Type        string   `json:"type"`
			Description string   `json:"description"`
			Enum        []string `json:"enum,omitempty"`
		} `json:"properties"`
		Required []string `json:"required"`
	} `json:"inputSchema"`
}

func decodeTools(result toolListResult) []MCPTool {
	tools := make([]MCPTool, 0, len(result.Tools))
	for _, wire := range result.Tools {
		params := make([]MCPParameter, 0, len(wire.InputSchema.Properties))
		for name, prop := range wire.InputSchema.Properties {
			params = append(params, MCPParameter{
				Name:        name,
				Type:        prop.Type,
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

// HTTPClient speaks MCP's JSON-RPC 2.0 over a plain HTTP POST per call —
// covers Type "mcp" DataSources with Transport "http".
type HTTPClient struct {
	endpoint   string
	authHeader string
	authValue  string
	client     *http.Client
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

func (c *HTTPClient) doRPC(ctx context.Context, method string, params any, out any) error {
	body, err := json.Marshal(jsonRPCRequest{JSONRPC: "2.0", ID: uuid.NewString(), Method: method, Params: params})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.authHeader != "" {
		req.Header.Set(c.authHeader, c.authValue)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("mcp server returned %s: %s", resp.Status, strings.TrimSpace(string(payload)))
	}
	var rpcResp jsonRPCResponse
	if err := json.Unmarshal(payload, &rpcResp); err != nil {
		return fmt.Errorf("decode mcp response: %w", err)
	}
	if rpcResp.Error != nil {
		return fmt.Errorf("mcp error %d: %s", rpcResp.Error.Code, rpcResp.Error.Message)
	}
	if out != nil && len(rpcResp.Result) > 0 {
		return json.Unmarshal(rpcResp.Result, out)
	}
	return nil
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
	return MCPCallResponse{Result: decodeCallResult(result)}, nil
}

// Ping only confirms the HTTP round trip succeeds — it deliberately doesn't
// require the server to recognize a "ping" JSON-RPC method (MCP doesn't
// mandate one), since a JSON-RPC-level "method not found" still proves the
// server is reachable and authenticated.
func (c *HTTPClient) Ping(ctx context.Context) error {
	body, err := json.Marshal(jsonRPCRequest{JSONRPC: "2.0", ID: uuid.NewString(), Method: "ping", Params: map[string]any{}})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.authHeader != "" {
		req.Header.Set(c.authHeader, c.authValue)
	}
	resp, err := c.client.Do(req)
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

func (c *HTTPClient) Close() error { return nil }

var _ MCPClient = (*HTTPClient)(nil)
