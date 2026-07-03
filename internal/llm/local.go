package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type LocalProvider struct {
	name string
}

func NewLocalProvider() *LocalProvider {
	return &LocalProvider{name: "local-rule-based"}
}

func (p *LocalProvider) Name() string {
	return p.name
}

func (p *LocalProvider) Generate(ctx context.Context, req *GenerateRequest) (*GenerateResponse, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	tool := "SearchTransactions"
	userPrompt := strings.ToLower(req.UserPrompt)
	args := map[string]any{
		"status": "failed",
		"hours":  10,
	}
	if strings.Contains(userPrompt, "success") || strings.Contains(userPrompt, "succeeded") {
		args["status"] = "succeeded"
	}
	if match := regexp.MustCompile(`(\d+)\s*hour`).FindStringSubmatch(userPrompt); len(match) == 2 {
		if hours, err := strconv.Atoi(match[1]); err == nil && hours > 0 {
			args["hours"] = hours
		}
	}
	if strings.Contains(userPrompt, "log") {
		tool = "SearchLogs"
	}
	payload, err := json.Marshal(map[string]any{
		"tool":  tool,
		"args":  args,
		"model": p.name,
	})
	if err != nil {
		return nil, err
	}
	return &GenerateResponse{
		Text:     string(payload),
		ToolName: tool,
		Args:     args,
	}, nil
}

func (p *LocalProvider) String() string {
	return fmt.Sprintf("LLMProvider(%s)", p.name)
}
