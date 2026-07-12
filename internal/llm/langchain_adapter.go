package llm

import (
	"context"
	"fmt"
	"time"

	"github.com/tmc/langchaingo/llms"

	"github.com/saraganabavank/sentinel/internal/tracelog"
)

// langchainAdapter makes any github.com/tmc/langchaingo/llms.Model satisfy
// LLMProvider. Every provider kind NewProvider builds (see factory.go) is
// wrapped in one of these, so tool-intent parsing (parseToolIntent, shared
// with every kind so a tool-calling reply is recognized identically no
// matter which model answered) and request tracing only need to be written
// once.
type langchainAdapter struct {
	name    string
	model   llms.Model
	timeout time.Duration
	// combineSystemIntoHuman is true only for the two clients whose
	// GenerateContent reads nothing but messages[0].Parts[0] and silently
	// ignores the rest -- Cohere's legacy /v1/generate-backed client (see
	// llms/cohere/coherellm.go) and HuggingFace's classic Inference API
	// client (see llms/huggingface/huggingfacellm.go), a real limitation of
	// each vendor's API these clients wrap, not a langchaingo bug. Sending
	// SystemPrompt and UserPrompt as two separate messages the normal way
	// would mean these two only ever see the system prompt (Sentinel's
	// tool-calling instructions) and never the user's actual question --
	// see factory.go's ProviderCohere/ProviderHuggingFace cases.
	combineSystemIntoHuman bool
}

func (a *langchainAdapter) Name() string { return a.name }

func (a *langchainAdapter) Generate(ctx context.Context, req *GenerateRequest) (*GenerateResponse, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if a.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, a.timeout)
		defer cancel()
	}
	messages := make([]llms.MessageContent, 0, 2)
	switch {
	case a.combineSystemIntoHuman && req.SystemPrompt != "":
		messages = append(messages, llms.TextParts(llms.ChatMessageTypeHuman, req.SystemPrompt+"\n\n"+req.UserPrompt))
	default:
		if req.SystemPrompt != "" {
			messages = append(messages, llms.TextParts(llms.ChatMessageTypeSystem, req.SystemPrompt))
		}
		messages = append(messages, llms.TextParts(llms.ChatMessageTypeHuman, req.UserPrompt))
	}

	resp, err := a.model.GenerateContent(ctx, messages)
	if err != nil {
		return nil, fmt.Errorf("provider %q: %w", a.name, err)
	}
	if len(resp.Choices) == 0 {
		return nil, fmt.Errorf("provider %q returned no choices", a.name)
	}
	text := resp.Choices[0].Content
	tracelog.Emit("LLM", fmt.Sprintf("provider=%s", a.name), messages, resp)
	name, args := parseToolIntent(text)
	return &GenerateResponse{Text: text, ToolName: name, Args: args}, nil
}

var _ LLMProvider = (*langchainAdapter)(nil)
