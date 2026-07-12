package mcp

import "github.com/saraganabavank/sentinel/internal/resource"

// SSEClient exists to satisfy DataSourceTransportSSE, but the spec that
// requested it didn't define an SSE wire format for MCP beyond "useful for
// streaming responses" — there's no documented event framing, message
// boundary convention, or reconnect semantics to implement against. Rather
// than invent an undocumented protocol, this deliberately falls back to the
// same synchronous JSON-RPC-over-HTTP semantics as HTTPClient. Tool
// discovery and non-streaming calls work identically to "http" transport;
// this is not yet a true SSE streaming implementation.
type SSEClient struct {
	*HTTPClient
}

func NewSSEClient(endpoint string, secret resource.SecretSpec) (*SSEClient, error) {
	httpClient, err := NewHTTPClient(endpoint, secret)
	if err != nil {
		return nil, err
	}
	return &SSEClient{HTTPClient: httpClient}, nil
}

var _ MCPClient = (*SSEClient)(nil)
