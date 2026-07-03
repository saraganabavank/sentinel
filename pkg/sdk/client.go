// Package sdk exposes the client surface external callers (including
// sentinelctl itself) use to talk to a Sentinel API server over HTTP.
package sdk

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Request struct {
	Resource string
	Name     string
	Payload  []byte
}

type Response struct {
	Payload []byte
	Error   string
}

type Client interface {
	Apply(ctx context.Context, req *Request) (*Response, error)
	Get(ctx context.Context, resource string, name string) (*Response, error)
	List(ctx context.Context, resource string) (*Response, error)
	Delete(ctx context.Context, resource string, name string) (*Response, error)
}

// HTTPClient is the concrete Client implementation, talking to a Sentinel
// API server's /v1 REST surface.
type HTTPClient struct {
	baseURL string
	token   string
	http    *http.Client
}

func NewHTTPClient(baseURL, token string) *HTTPClient {
	return &HTTPClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   strings.TrimSpace(token),
		http:    &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *HTTPClient) Apply(ctx context.Context, req *Request) (*Response, error) {
	return c.do(ctx, http.MethodPost, "/v1/apply", req.Payload)
}

func (c *HTTPClient) Get(ctx context.Context, resource string, name string) (*Response, error) {
	return c.do(ctx, http.MethodGet, fmt.Sprintf("/v1/%s/%s", resource, name), nil)
}

func (c *HTTPClient) List(ctx context.Context, resource string) (*Response, error) {
	return c.do(ctx, http.MethodGet, "/v1/"+resource, nil)
}

func (c *HTTPClient) Delete(ctx context.Context, resource string, name string) (*Response, error) {
	return c.do(ctx, http.MethodDelete, fmt.Sprintf("/v1/%s/%s", resource, name), nil)
}

// Identity mirrors auth.Identity for wire decoding without importing the
// server-side auth package into every SDK consumer.
type Identity struct {
	Subject string         `json:"subject"`
	Tenant  string         `json:"tenant"`
	Roles   []string       `json:"roles"`
	Claims  map[string]any `json:"claims,omitempty"`
}

func (c *HTTPClient) Whoami(ctx context.Context) (*Identity, error) {
	resp, err := c.do(ctx, http.MethodGet, "/v1/whoami", nil)
	if err != nil {
		return nil, err
	}
	var identity Identity
	if err := json.Unmarshal(resp.Payload, &identity); err != nil {
		return nil, err
	}
	return &identity, nil
}

type AskResult struct {
	Answer    string         `json:"answer"`
	Tool      string         `json:"tool"`
	Masked    bool           `json:"masked"`
	AuditID   string         `json:"auditId"`
	LatencyMS int64          `json:"latencyMs"`
	Metadata  map[string]any `json:"metadata,omitempty"`
}

func (c *HTTPClient) Ask(ctx context.Context, prompt string, provider string) (*AskResult, error) {
	payload, err := json.Marshal(map[string]string{"prompt": prompt, "provider": provider})
	if err != nil {
		return nil, err
	}
	resp, err := c.do(ctx, http.MethodPost, "/v1/ask", payload)
	if err != nil {
		return nil, err
	}
	var result AskResult
	if err := json.Unmarshal(resp.Payload, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *HTTPClient) Audit(ctx context.Context, tail int, tenant string) (*Response, error) {
	path := fmt.Sprintf("/v1/audit?tail=%d", tail)
	if tenant != "" {
		path += "&tenant=" + tenant
	}
	return c.do(ctx, http.MethodGet, path, nil)
}

func (c *HTTPClient) do(ctx context.Context, method, path string, body []byte) (*Response, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return nil, err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		var errBody struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(payload, &errBody)
		message := errBody.Error
		if message == "" {
			message = resp.Status
		}
		return &Response{Payload: payload, Error: message}, fmt.Errorf("%s", message)
	}
	return &Response{Payload: payload}, nil
}

var _ Client = (*HTTPClient)(nil)
