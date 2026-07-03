package masking

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
)

type Rule struct {
	Field       string
	Role        string
	Replacement string
}

type MaskRequest struct {
	Role    string
	Payload map[string]any
}

type MaskResponse struct {
	Payload map[string]any
	Masked  bool
}

type Engine interface {
	Mask(ctx context.Context, req *MaskRequest) (*MaskResponse, error)
}

type Masker struct {
	rules map[string]map[string]string
}

var (
	accountNumberPattern = regexp.MustCompile(`\b\d{6,}\b`)
	ssnPattern           = regexp.MustCompile(`\b\d{3}-?\d{2}-?\d{4}\b`)
)

func NewEngine(rules []Rule) *Masker {
	compiled := make(map[string]map[string]string)
	for _, rule := range rules {
		if compiled[rule.Role] == nil {
			compiled[rule.Role] = make(map[string]string)
		}
		compiled[rule.Role][strings.ToLower(rule.Field)] = rule.Replacement
	}
	return &Masker{rules: compiled}
}

func DefaultEngine() *Masker {
	return NewEngine([]Rule{
		{Field: "account_number", Role: "support", Replacement: "****"},
		{Field: "ssn", Role: "support", Replacement: "[REDACTED]"},
	})
}

func (m *Masker) Mask(ctx context.Context, req *MaskRequest) (*MaskResponse, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if req == nil {
		return &MaskResponse{Payload: map[string]any{}}, nil
	}
	if strings.EqualFold(req.Role, "auditor") {
		return &MaskResponse{Payload: cloneMap(req.Payload)}, nil
	}
	masked, changed := maskMap(req.Role, req.Payload, m.rules)
	return &MaskResponse{Payload: masked, Masked: changed}, nil
}

func MaskText(role, text string) (string, bool) {
	if strings.EqualFold(role, "auditor") {
		return text, false
	}
	changed := false
	text = ssnPattern.ReplaceAllStringFunc(text, func(string) string {
		changed = true
		return "[REDACTED]"
	})
	text = accountNumberPattern.ReplaceAllStringFunc(text, func(match string) string {
		changed = true
		if len(match) <= 4 {
			return "****"
		}
		return "****" + match[len(match)-4:]
	})
	return text, changed
}

// MaskJSON masks arbitrary JSON by role, handling both a top-level object
// and a top-level array of objects — e.g. an MCP tool result can be either
// shape (a single customer profile vs. a list of transactions) depending on
// the tool, and there's no schema to know which in advance.
func MaskJSON(role string, raw []byte) ([]byte, bool, error) {
	var array []map[string]any
	if err := json.Unmarshal(raw, &array); err == nil {
		maskedArray := make([]map[string]any, 0, len(array))
		anyMasked := false
		for _, item := range array {
			masked, err := DefaultEngine().Mask(context.Background(), &MaskRequest{Role: role, Payload: item})
			if err != nil {
				return nil, false, err
			}
			if masked == nil {
				maskedArray = append(maskedArray, map[string]any{})
				continue
			}
			maskedArray = append(maskedArray, masked.Payload)
			anyMasked = anyMasked || masked.Masked
		}
		encoded, err := json.Marshal(maskedArray)
		if err != nil {
			return nil, false, err
		}
		return encoded, anyMasked, nil
	}

	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, false, err
	}
	masked, err := DefaultEngine().Mask(context.Background(), &MaskRequest{Role: role, Payload: payload})
	if err != nil {
		return nil, false, err
	}
	if masked == nil {
		return nil, false, nil
	}
	encoded, err := json.Marshal(masked.Payload)
	if err != nil {
		return nil, false, err
	}
	return encoded, masked.Masked, nil
}

func maskMap(role string, payload map[string]any, rules map[string]map[string]string) (map[string]any, bool) {
	if payload == nil {
		return map[string]any{}, false
	}
	result := make(map[string]any, len(payload))
	changed := false
	for key, value := range payload {
		maskedValue, masked := maskValue(role, key, value, rules)
		if masked {
			changed = true
		}
		result[key] = maskedValue
	}
	return result, changed
}

func maskValue(role, key string, value any, rules map[string]map[string]string) (any, bool) {
	if strings.EqualFold(role, "auditor") {
		return value, false
	}
	if roleRules, ok := rules[role]; ok {
		if replacement, ok := roleRules[strings.ToLower(key)]; ok {
			return replacement, true
		}
	}
	switch typed := value.(type) {
	case map[string]any:
		masked, changed := maskMap(role, typed, rules)
		return masked, changed
	case []any:
		items := make([]any, len(typed))
		changed := false
		for index, item := range typed {
			maskedItem, itemChanged := maskValue(role, key, item, rules)
			items[index] = maskedItem
			if itemChanged {
				changed = true
			}
		}
		return items, changed
	case string:
		maskedText, changed := MaskText(role, typed)
		return maskedText, changed
	default:
		return value, false
	}
}

func cloneMap(in map[string]any) map[string]any {
	if in == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}
