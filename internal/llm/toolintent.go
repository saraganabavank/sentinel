package llm

import (
	"encoding/json"
	"strings"
)

// toolIntent is the JSON shape the system prompt (built by
// admission.PromptBuilderHandler) instructs the model to reply with.
type toolIntent struct {
	Tool string         `json:"tool"`
	Args map[string]any `json:"args"`
}

// parseToolIntent extracts {tool,args} from an LLM's text reply, if it
// happens to be that shape. Shared by every provider adapter so tool-call
// parsing behaves identically no matter which one answered: only populate
// ToolName/Args when the reply is valid tool-intent JSON, since each
// adapter is a general chat-completion primitive, not just a tool planner
// (e.g. the query classifier just wants a plain-text reply back).
func parseToolIntent(text string) (name string, args map[string]any) {
	var intent toolIntent
	if err := json.Unmarshal([]byte(stripCodeFence(text)), &intent); err == nil {
		return intent.Tool, intent.Args
	}
	return "", nil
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
