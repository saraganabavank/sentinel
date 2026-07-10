// Package pii holds the runtime (compiled) form of every reconciled
// PIIPolicy resource: a flat, hot-reloadable set of detection rules that
// internal/tokenizer (input side — which entities get vaulted before an LLM
// ever sees a query) and internal/masking (output side — which entities get
// redacted/masked/hashed in a tool response) both consult, instead of each
// hardcoding its own fixed entity list. This is what makes entity coverage
// (an MRN for a healthcare deployment, a new country's ID format, ...)
// something an operator applies as a resource rather than something that
// requires a Go recompile — see internal/controllers/piipolicy_controller.go
// for how resource.PIIPolicy becomes a Document here.
//
// A rule's Action (REDACT/MASK/HASH) only means something on the output
// side: on the input side, every matched entity is always vaulted
// (tokenizer's whole job), regardless of what its Action says — Action is
// simply irrelevant there, not overridden.
package pii

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"
	"sync"
)

type ActionType string

const (
	ActionRedact ActionType = "REDACT"
	ActionMask   ActionType = "MASK"
	ActionHash   ActionType = "HASH"
)

type RuleType string

const (
	// RuleRegex is a plain pattern match, no further validation.
	RuleRegex RuleType = "regex"
	// RuleRegexLuhn additionally requires the match to pass the Luhn mod-10
	// checksum before it counts as a hit — for card-shaped numbers, this is
	// what tells a real card number apart from any other 13-19 digit run
	// (an invoice number, a phone number fragment, ...).
	RuleRegexLuhn RuleType = "regex+luhn"
	// RuleML has no Pattern at all: Label names the entity type to ask an
	// MLDetector (see mlclient.go) for at query time — for contextual
	// entities (a person's name, a free-text address) that have no fixed
	// shape a regex could express. Masking (the output side) ignores these
	// rules entirely: MaskText's dynamic-rule loop already skips any rule
	// with a nil Pattern, so this only ever applies on the input
	// (tokenizer) side.
	RuleML RuleType = "ml"
)

// DefaultMLMinScore is the confidence floor applied to an RuleML rule that
// doesn't set its own MinScore — chosen to reject GLiNER's low-confidence
// guesses without also throwing away real hits (GLiNER's own examples
// routinely score well above 0.9 for a clean match).
const DefaultMLMinScore = 0.6

// Rule is one compiled, ready-to-apply detection+action pair — the runtime
// form of resource.PIIRule, kept resource-agnostic the same way
// policy.PolicyDocument is kept separate from resource.Policy. Label and
// MinScore are only meaningful when Type is RuleML; Pattern is only
// meaningful otherwise.
type Rule struct {
	Name        string
	Type        RuleType
	Pattern     *regexp.Regexp
	Action      ActionType
	MaskChar    string
	PreserveEnd int
	Label       string
	MinScore    float64
}

// Apply renders value according to the rule's Action, for the masking
// (output) side. REDACT is the default for any unrecognized/empty action,
// matching resource.PIIPolicySpec.DefaultAction's fail-closed intent.
func (r Rule) Apply(value string) string {
	switch r.Action {
	case ActionHash:
		sum := sha256.Sum256([]byte(value))
		return fmt.Sprintf("%x", sum)
	case ActionMask:
		maskChar := r.MaskChar
		if maskChar == "" {
			maskChar = "*"
		}
		if len(value) <= r.PreserveEnd {
			return value
		}
		return strings.Repeat(maskChar, len(value)-r.PreserveEnd) + value[len(value)-r.PreserveEnd:]
	default:
		return "[" + r.Name + "_REDACTED]"
	}
}

// Document is one PIIPolicy resource's compiled rule set.
type Document struct {
	Name  string
	Rules []Rule
}

// MemoryEngine holds every reconciled PIIPolicy's rules, merged into one
// flat list — the same Reload-atomic-swap-under-RWMutex pattern
// policy.MemoryEngine uses, so tokenizer/masking never block a request on a
// reconcile and never see a half-updated rule set.
type MemoryEngine struct {
	mu    sync.RWMutex
	rules []Rule
}

func NewMemoryEngine() *MemoryEngine { return &MemoryEngine{} }

// Reload atomically replaces the active rule set, letting
// PIIPolicyController push etcd changes in without a process restart.
func (e *MemoryEngine) Reload(docs []Document) {
	var rules []Rule
	for _, doc := range docs {
		rules = append(rules, doc.Rules...)
	}
	e.mu.Lock()
	e.rules = rules
	e.mu.Unlock()
}

// Rules returns a snapshot of the active rule set, safe to range over
// without holding the engine's lock.
func (e *MemoryEngine) Rules() []Rule {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]Rule, len(e.rules))
	copy(out, e.rules)
	return out
}

// IsLuhnValid reports whether number passes the standard mod-10 checksum
// used by card numbers (and reused here for any RuleRegexLuhn rule).
// Hyphens and spaces are stripped first so "4111-1111-1111-1111" and
// "4111111111111111" validate identically.
func IsLuhnValid(number string) bool {
	number = strings.NewReplacer("-", "", " ", "").Replace(number)
	if len(number) < 13 || len(number) > 19 {
		return false
	}
	sum := 0
	alternate := false
	for i := len(number) - 1; i >= 0; i-- {
		d := int(number[i] - '0')
		if d < 0 || d > 9 {
			return false
		}
		if alternate {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		alternate = !alternate
	}
	return sum%10 == 0
}
