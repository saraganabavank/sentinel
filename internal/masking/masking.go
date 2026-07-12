package masking

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/saraganabavank/sentinel/internal/pii"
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

// activePIIEngine backs MaskText/MaskJSON's free-text sweep. Unlike Masker's
// field-key rules (threaded per-instance via DefaultEngine/NewEngine),
// MaskText is called as a bare function from many places with no Masker
// instance in scope (internal/admission, internal/dataplane) — so this is
// the one place the package holds mutable state, guarded the same way
// pii.MemoryEngine guards its own hot-reloadable rule set.
var activePIIEngine atomic.Pointer[pii.MemoryEngine]

// UsePIIEngine wires a PII governance engine (reconciled from PIIPolicy
// resources) into MaskText/MaskJSON, letting an operator add REDACT/MASK/
// HASH coverage for entity types (phone, email, IBAN, a healthcare MRN, ...)
// beyond the two built-in patterns below, without a Go recompile.
func UsePIIEngine(engine *pii.MemoryEngine) {
	activePIIEngine.Store(engine)
}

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

// textMatch is one candidate hit for MaskText's single-pass rewrite: start/
// end index the *original* text, and render produces its replacement.
// Candidates are collected from every pattern (built-in and dynamic) before
// any replacement happens, then overlaps are resolved and the string is
// rebuilt exactly once — the same approach tokenizer.extractPatterns uses,
// and for the same reason: replacing built-in and dynamic matches
// sequentially would let an earlier replacement corrupt a later pattern's
// view of the text (e.g. accountNumberPattern turning "MRN-123456" into
// "MRN-****3456" before a dynamic MRN rule ever saw the original digits).
type textMatch struct {
	start, end int
	render     func(matched string) string
	// priority resolves overlapping matches: lower wins. The two built-ins
	// always outrank dynamic rules, mirroring extractPatterns' built-ins-
	// first-in-ties contract.
	priority int
}

func MaskText(role, text string) (string, bool) {
	if strings.EqualFold(role, "auditor") {
		return text, false
	}
	var candidates []textMatch
	for _, loc := range ssnPattern.FindAllStringIndex(text, -1) {
		candidates = append(candidates, textMatch{loc[0], loc[1], func(string) string { return "[REDACTED]" }, 0})
	}
	for _, loc := range accountNumberPattern.FindAllStringIndex(text, -1) {
		candidates = append(candidates, textMatch{loc[0], loc[1], func(match string) string {
			if len(match) <= 4 {
				return "****"
			}
			return "****" + match[len(match)-4:]
		}, 1})
	}
	if engine := activePIIEngine.Load(); engine != nil {
		for i, rule := range engine.Rules() {
			if rule.Pattern == nil {
				continue
			}
			for _, loc := range rule.Pattern.FindAllStringIndex(text, -1) {
				matched := text[loc[0]:loc[1]]
				if rule.Type == pii.RuleRegexLuhn && !pii.IsLuhnValid(matched) {
					continue
				}
				candidates = append(candidates, textMatch{loc[0], loc[1], rule.Apply, 2 + i})
			}
		}
	}
	if len(candidates) == 0 {
		return text, false
	}

	// Longest match wins first: a dynamic rule matching a longer, more
	// specific span (e.g. "MRN-123456") should win over the generic
	// accountNumberPattern also matching a shorter substring within it (the
	// bare "123456") — length is the real signal of specificity here, tier
	// only breaks a tie between two equal-length candidates.
	sort.SliceStable(candidates, func(i, j int) bool {
		li, lj := candidates[i].end-candidates[i].start, candidates[j].end-candidates[j].start
		if li != lj {
			return li > lj
		}
		if candidates[i].priority != candidates[j].priority {
			return candidates[i].priority < candidates[j].priority
		}
		return candidates[i].start < candidates[j].start
	})
	var selected []textMatch
	for _, c := range candidates {
		conflict := false
		for _, s := range selected {
			if c.start < s.end && s.start < c.end {
				conflict = true
				break
			}
		}
		if !conflict {
			selected = append(selected, c)
		}
	}
	sort.Slice(selected, func(i, j int) bool { return selected[i].start < selected[j].start })

	var out strings.Builder
	cursor := 0
	for _, m := range selected {
		out.WriteString(text[cursor:m.start])
		out.WriteString(m.render(text[m.start:m.end]))
		cursor = m.end
	}
	out.WriteString(text[cursor:])
	return out.String(), true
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
