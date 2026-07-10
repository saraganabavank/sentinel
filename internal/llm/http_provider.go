package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/example/sentinel/internal/tracelog"
)

// HTTPProviderConfig configures a generic OpenAI-chat-completions-compatible
// HTTP client. It's built from a resource.LLMProviderSpec plus a resolved
// credential (never the raw spec — the spec only ever carries a secretRef).
type HTTPProviderConfig struct {
	Name       string
	Endpoint   string
	Method     string // default POST
	Model      string
	AuthType   string        // Bearer|Basic, default Bearer
	AuthHeader string        // default "Authorization"
	Credential string        // resolved secret value: raw token for Bearer, "user:pass" for Basic
	Timeout    time.Duration // default 60s
}

// HTTPProvider is the one generic llm.LLMProvider implementation: it speaks
// an OpenAI-compatible chat-completions request/response shape, which
// covers OpenAI itself plus the many gateways/proxies (Ollama, vLLM, and
// most Claude/Gemini fronting proxies) that expose an OpenAI-compatible
// endpoint. Transport details (method, auth, timeout) come entirely from
// LLMProviderSpec so no provider-specific code branches are needed here.
type HTTPProvider struct {
	cfg    HTTPProviderConfig
	client *http.Client
}

func NewHTTPProvider(cfg HTTPProviderConfig) *HTTPProvider {
	if cfg.Method == "" {
		cfg.Method = http.MethodPost
	}
	if cfg.AuthHeader == "" {
		cfg.AuthHeader = "Authorization"
	}
	if cfg.AuthType == "" {
		cfg.AuthType = "Bearer"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 60 * time.Second
	}
	return &HTTPProvider{cfg: cfg, client: &http.Client{Timeout: cfg.Timeout}}
}

func (p *HTTPProvider) Name() string { return p.cfg.Name }

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
}

type chatChoice struct {
	Message chatMessage `json:"message"`
}

type chatResponse struct {
	Choices []chatChoice `json:"choices"`
}

// toolIntent is the JSON shape the system prompt (built by
// admission.PromptBuilderHandler) instructs the model to reply with.
type toolIntent struct {
	Tool string         `json:"tool"`
	Args map[string]any `json:"args"`
}

func (p *HTTPProvider) Generate(ctx context.Context, req *GenerateRequest) (*GenerateResponse, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if p.cfg.Endpoint == "" {
		return nil, fmt.Errorf("provider %q has no endpoint", p.cfg.Name)
	}
	body, err := json.Marshal(chatRequest{
		Model: p.cfg.Model,
		Messages: []chatMessage{
			{Role: "system", Content: req.SystemPrompt},
			{Role: "user", Content: req.UserPrompt},
		},
	})
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, p.cfg.Method, p.cfg.Endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if header, value := p.authHeader(); header != "" && value != "" {
		httpReq.Header.Set(header, value)
	}
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	tracelog.Emit("LLM", fmt.Sprintf("provider=%s model=%s status=%s", p.cfg.Name, p.cfg.Model, resp.Status), body, payload)
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("provider %q returned %s: %s", p.cfg.Name, resp.Status, strings.TrimSpace(string(payload)))
	}
	var decoded chatResponse
	if err := json.Unmarshal(payload, &decoded); err != nil {
		return nil, fmt.Errorf("decode provider response: %w", err)
	}
	if len(decoded.Choices) == 0 {
		return nil, errors.New("provider returned no choices")
	}
	text := decoded.Choices[0].Message.Content
	// HTTPProvider is a general chat-completion primitive, not just a tool
	// planner: only populate ToolName/Args when the reply happens to be
	// valid {tool,args} JSON. Callers that need a tool call (LLMPlanner)
	// already check for an empty ToolName themselves; callers that just
	// want plain text back (the query classifier's single-word replies)
	// get Text populated either way, with no forced error.
	var intent toolIntent
	if err := json.Unmarshal([]byte(stripCodeFence(text)), &intent); err == nil {
		return &GenerateResponse{Text: text, ToolName: intent.Tool, Args: intent.Args}, nil
	}
	return &GenerateResponse{Text: text}, nil
}

// stripCodeFence unwraps a real model's habit of answering a "reply with
// JSON only" instruction as a fenced ```json ... ``` block anyway (unlike
// the demo's fake_llm, which always emits bare JSON) — text is returned
// unchanged if it isn't fenced.
func stripCodeFence(text string) string {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "```") {
		return text
	}
	trimmed = strings.TrimPrefix(trimmed, "```")
	if newline := strings.IndexByte(trimmed, '\n'); newline != -1 && len(strings.TrimSpace(trimmed[:newline])) <= len("json") {
		trimmed = trimmed[newline+1:]
	}
	trimmed = strings.TrimSuffix(strings.TrimSpace(trimmed), "```")
	return strings.TrimSpace(trimmed)
}

func (p *HTTPProvider) authHeader() (header, value string) {
	return BuildAuthHeader(p.cfg.AuthType, p.cfg.AuthHeader, p.cfg.Credential)
}

// BuildAuthHeader is exported so callers outside this package (namely
// ProviderController's health check) can probe an endpoint using the exact
// same auth header a real Generate call would send.
func BuildAuthHeader(authType, authHeaderName, credential string) (header, value string) {
	if credential == "" {
		return "", ""
	}
	if authHeaderName == "" {
		authHeaderName = "Authorization"
	}
	if strings.EqualFold(authType, "Basic") {
		return authHeaderName, "Basic " + base64.StdEncoding.EncodeToString([]byte(credential))
	}
	return authHeaderName, "Bearer " + credential
}

var _ LLMProvider = (*HTTPProvider)(nil)
