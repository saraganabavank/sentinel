package llm

import "context"

// GenerateRequest captures the prompt, tool set, and metadata sent to an LLM.
type GenerateRequest struct {
	SystemPrompt string
	UserPrompt   string
	Tools        []string
	Metadata     map[string]any
}

type GenerateResponse struct {
	Text     string
	ToolName string
	Args     map[string]any
}

type LLMProvider interface {
	Generate(ctx context.Context, req *GenerateRequest) (*GenerateResponse, error)
	Name() string
}
