// Package tokenizer finds sensitive entities in a raw query string and
// replaces them with vault.Vault tokens, so the tokenized query — not the
// original — is what ever reaches an LLM. It uses the same two-layer
// pattern established by internal/classifier: a fast, deterministic,
// zero-cost pattern-matching pass first, with an optional LLM escalation
// for the contextual entities (customer names) that no regex can catch,
// which is best-effort and never fails the request.
package tokenizer

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"go.uber.org/zap"

	"github.com/example/sentinel/internal/llm"
	"github.com/example/sentinel/internal/pii"
	"github.com/example/sentinel/internal/vault"
)

// Entity type prefixes — these become the {TYPE} half of a vault token
// (vault.Vault.Tokenize's entityType argument).
const (
	EntityCard         = "CARD"
	EntityAccount      = "ACCT"
	EntityIBAN         = "IBAN"
	EntitySSN          = "SSN"
	EntityPAN          = "PAN"
	EntityIFSC         = "IFSC"
	EntityPhone        = "PHONE"
	EntityEmail        = "EMAIL"
	EntityCustomerName = "CUST_NAME"
)

type patternEntity struct {
	entityType string
	re         *regexp.Regexp
	// priority resolves overlapping matches: lower wins. Order per spec:
	// CARD > ACCT > IBAN > SSN > PAN > IFSC > PHONE > EMAIL — e.g. a bare
	// 16-digit run must be claimed by CARD before ACCT's 9-18-digit
	// pattern would otherwise also match it.
	priority int
	// requiresLuhn rejects a structurally-shaped match that fails the mod-10
	// checksum instead of vaulting it — without this, any 13-19 digit run
	// (an invoice number, a reference ID, ...) would get tokenized as a CARD.
	requiresLuhn bool
}

var patternList = []patternEntity{
	{EntityCard, regexp.MustCompile(`\b\d{4}[- ]?\d{4}[- ]?\d{4}[- ]?\d{4}\b`), 0, true},
	{EntityAccount, regexp.MustCompile(`\b\d{9,18}\b`), 1, false},
	{EntityIBAN, regexp.MustCompile(`\b[A-Z]{2}\d{2}[A-Z0-9]{10,30}\b`), 2, false},
	{EntitySSN, regexp.MustCompile(`\b\d{3}-?\d{2}-?\d{4}\b`), 3, false},
	{EntityPAN, regexp.MustCompile(`\b[A-Z]{5}\d{4}[A-Z]\b`), 4, false},
	{EntityIFSC, regexp.MustCompile(`\b[A-Z]{4}0[A-Z0-9]{6}\b`), 5, false},
	{EntityPhone, regexp.MustCompile(`(\+\d{1,3}[-\s]?\d{9,10})|(\(\d{3}\)[-\s]?\d{3}[-\s]?\d{4})|(\b\d{3}[-\s]\d{3}[-\s]\d{4}\b)`), 6, false},
	{EntityEmail, regexp.MustCompile(`\b[\w.+\-]+@[\w\-]+\.[A-Za-z]{2,}\b`), 7, false},
}

// properNounPair is the trigger for Layer 2: two adjacent capitalized words
// (e.g. "John Smith") that no pattern above can classify — it's a cheap
// heuristic gate so the LLM call only fires when there's something for it
// to plausibly find, not on every single grounded/hybrid query.
var properNounPair = regexp.MustCompile(`\b[A-Z][a-z]+\s[A-Z][a-z]+\b`)

type match struct {
	start, end int
	entityType string
	priority   int
}

func overlaps(a, b match) bool {
	return a.start < b.end && b.start < a.end
}

// extractPatterns finds every pattern match in query — both the fixed
// built-in patternList and any dynamic rules reconciled from PIIPolicy
// resources (dynamicRules, always given lower priority than every built-in,
// so an operator-added rule can never surprise-override e.g. CARD>ACCT) —
// resolves overlaps by priority (highest-priority, then longest, then
// earliest match wins any contested span), and returns query with each
// winning match replaced by its vault token.
func extractPatterns(v *vault.Vault, query string, dynamicRules []pii.Rule) (string, error) {
	var candidates []match
	for _, p := range patternList {
		for _, loc := range p.re.FindAllStringIndex(query, -1) {
			text := query[loc[0]:loc[1]]
			if p.requiresLuhn && !pii.IsLuhnValid(text) {
				continue
			}
			candidates = append(candidates, match{start: loc[0], end: loc[1], entityType: p.entityType, priority: p.priority})
		}
	}
	for i, rule := range dynamicRules {
		if rule.Pattern == nil {
			continue
		}
		for _, loc := range rule.Pattern.FindAllStringIndex(query, -1) {
			text := query[loc[0]:loc[1]]
			if rule.Type == pii.RuleRegexLuhn && !pii.IsLuhnValid(text) {
				continue
			}
			candidates = append(candidates, match{start: loc[0], end: loc[1], entityType: rule.Name, priority: len(patternList) + i})
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].priority != candidates[j].priority {
			return candidates[i].priority < candidates[j].priority
		}
		li, lj := candidates[i].end-candidates[i].start, candidates[j].end-candidates[j].start
		if li != lj {
			return li > lj
		}
		return candidates[i].start < candidates[j].start
	})

	var selected []match
	for _, c := range candidates {
		conflict := false
		for _, s := range selected {
			if overlaps(c, s) {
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
		out.WriteString(query[cursor:m.start])
		token, err := v.Tokenize(m.entityType, query[m.start:m.end])
		if err != nil {
			return "", err
		}
		out.WriteString(token)
		cursor = m.end
	}
	out.WriteString(query[cursor:])
	return out.String(), nil
}

const nameExtractionSystemPrompt = `You are a PII extraction assistant for a financial governance system.
Given a user's query, identify any customer or person names mentioned in it —
not organizations, banks, or regulatory bodies.
Reply with ONLY a JSON array of the exact name strings found, e.g. ["John Smith"].
If none are found, reply with exactly: []`

// Result is what Extract returns: the tokenized query, ready to be the only
// version of the query an LLM ever sees, and how many distinct entities
// ended up tokenized (for the audit log).
type Result struct {
	Tokenized     string
	EntitiesFound int
}

// Extractor implements the two-layer detection described in the package
// doc. Layer 2 (llm) is optional — nil means every query only ever goes
// through Layer 1, the same "optional enhancement, never a hard
// dependency" contract classifier.HybridClassifier uses for its own LLM
// escalation.
type Extractor struct {
	llm        llm.LLMProvider
	llmEnabled bool
	logger     *zap.Logger
	// engine is optional — nil means every query only ever goes through the
	// fixed built-in patternList, same "optional enhancement" contract as
	// the LLM layer.
	engine *pii.MemoryEngine
}

func NewExtractor(provider llm.LLMProvider, logger *zap.Logger) *Extractor {
	return &Extractor{llm: provider, llmEnabled: provider != nil, logger: logger}
}

// UsePIIEngine wires a PII governance engine (reconciled from PIIPolicy
// resources) into Layer 1, the same builder-style wiring
// dataplane.LLMPlanner.WithMCP and dataplane.Service.WithClassifier use.
func (e *Extractor) UsePIIEngine(engine *pii.MemoryEngine) *Extractor {
	e.engine = engine
	return e
}

// DisableLLM turns off Layer 2 (e.g. in tests), leaving pure pattern-based
// extraction.
func (e *Extractor) DisableLLM() { e.llmEnabled = false }

// Extract tokenizes query into v, returning the tokenized text and how many
// distinct entities are now in the vault. Layer 1 always runs; Layer 2 only
// runs when an LLM is configured and the (already Layer-1-tokenized) text
// still looks like it contains a person's name, and its failure is logged
// and swallowed rather than propagated — it's a best-effort enhancement,
// not a critical dependency, exactly as Layer 1's result is always usable
// on its own.
func (e *Extractor) Extract(ctx context.Context, v *vault.Vault, query string) (Result, error) {
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	var dynamicRules []pii.Rule
	if e.engine != nil {
		dynamicRules = e.engine.Rules()
	}
	tokenized, err := extractPatterns(v, query, dynamicRules)
	if err != nil {
		return Result{}, fmt.Errorf("tokenizer: pattern extraction: %w", err)
	}
	if e.llmEnabled && properNounPair.MatchString(tokenized) {
		withNames, nameErr := e.extractNamesWithLLM(ctx, v, tokenized)
		if nameErr != nil {
			if e.logger != nil {
				e.logger.Warn("tokenizer: LLM name extraction failed, continuing with pattern-only result", zap.Error(nameErr))
			}
		} else {
			tokenized = withNames
		}
	}
	return Result{Tokenized: tokenized, EntitiesFound: v.Count()}, nil
}

func (e *Extractor) extractNamesWithLLM(ctx context.Context, v *vault.Vault, text string) (string, error) {
	resp, err := e.llm.Generate(ctx, &llm.GenerateRequest{
		SystemPrompt: nameExtractionSystemPrompt,
		UserPrompt:   text,
		Metadata:     map[string]any{"max_tokens": 200, "temperature": 0.0},
	})
	if err != nil {
		return "", fmt.Errorf("llm call failed: %w", err)
	}
	var names []string
	if err := json.Unmarshal([]byte(strings.TrimSpace(resp.Text)), &names); err != nil {
		return "", fmt.Errorf("unparseable reply: %w", err)
	}
	out := text
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || !strings.Contains(out, name) {
			continue
		}
		token, err := v.Tokenize(EntityCustomerName, name)
		if err != nil {
			return "", err
		}
		out = strings.ReplaceAll(out, name, token)
	}
	return out, nil
}
