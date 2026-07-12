// Package classifier decides, before the planner ever runs, whether a query
// needs real data (grounded), can be answered from the model's own
// knowledge (knowledge), or needs both (hybrid) — so purely conversational
// or definitional questions never trigger an MCP call.
package classifier

import (
	"context"
	"regexp"
	"strings"

	"go.uber.org/zap"

	"github.com/saraganabavank/sentinel/internal/llm"
)

type QueryType string

const (
	QueryTypeKnowledge QueryType = "knowledge"
	QueryTypeGrounded  QueryType = "grounded"
	QueryTypeHybrid    QueryType = "hybrid"
)

const (
	ConfidenceHigh = "high"
	ConfidenceLow  = "low"
)

const (
	MethodRule         = "rule"
	MethodLLM          = "llm"
	MethodRuleFallback = "rule_fallback"
)

type ClassificationResult struct {
	Type       QueryType
	Confidence string
	Method     string
	Reasoning  string
}

type Classifier interface {
	Classify(ctx context.Context, query string) (ClassificationResult, error)
}

var (
	groundedTimePattern = regexp.MustCompile(`(?i)\b(last\s+\d+\s*(hour|day|week)s?|past\s+\d+\s*(hour|day|week)s?|in the last|today|yesterday|this week|this month)\b`)
	groundedEntityWords = []string{
		"transaction", "txn", "account", "balance", "customer", "branch",
		"merchant", "card", "settlement", "payment", "transfer", "remittance",
	}
	groundedActionWords = []string{
		"show", "find", "fetch", "list", "get", "search", "display",
		"give me", "how many", "count", "retrieve", "pull",
	}
	groundedStatusWords = []string{
		"failed", "suspicious", "pending", "blocked", "flagged", "success", "rejected", "error",
	}
	knowledgeWords = []string{
		"what is", "explain", "define", "what does", "how does",
		"what are the rules", "what is the law", "regulation", "compliance",
		"guideline", "policy", "rbi", "sebi", "pmla", "aml", "kyc", "fatf",
	}
)

// RuleClassifier is a fast, deterministic, zero-cost first pass: it matches
// keyword/pattern signals rather than calling any model.
type RuleClassifier struct{}

func NewRuleClassifier() *RuleClassifier { return &RuleClassifier{} }

func (r *RuleClassifier) Classify(ctx context.Context, query string) (ClassificationResult, error) {
	if ctx.Err() != nil {
		return ClassificationResult{}, ctx.Err()
	}
	lower := strings.ToLower(query)

	grounded := groundedTimePattern.MatchString(lower) ||
		containsAny(lower, groundedEntityWords) ||
		containsAny(lower, groundedActionWords) ||
		containsAny(lower, groundedStatusWords)
	knowledge := containsAny(lower, knowledgeWords)

	wordCount := len(strings.Fields(query))
	shortQuery := wordCount < 4

	switch {
	case grounded && knowledge:
		return ClassificationResult{
			Type:       QueryTypeHybrid,
			Confidence: confidenceFor(!shortQuery),
			Method:     MethodRule,
			Reasoning:  "matched both grounded and knowledge signals",
		}, nil
	case grounded:
		return ClassificationResult{
			Type:       QueryTypeGrounded,
			Confidence: confidenceFor(!shortQuery),
			Method:     MethodRule,
			Reasoning:  "matched a grounded (time/entity/action/status) signal",
		}, nil
	case knowledge:
		return ClassificationResult{
			Type:       QueryTypeKnowledge,
			Confidence: confidenceFor(!shortQuery),
			Method:     MethodRule,
			Reasoning:  "matched a knowledge/regulatory signal",
		}, nil
	default:
		// No signal matched at all: default to grounded (safer to attempt a
		// data fetch than to have the model answer from nothing) but always
		// low confidence, so the hybrid classifier escalates to the LLM.
		return ClassificationResult{
			Type:       QueryTypeGrounded,
			Confidence: ConfidenceLow,
			Method:     MethodRule,
			Reasoning:  "no rule signal matched",
		}, nil
	}
}

func confidenceFor(clear bool) string {
	if clear {
		return ConfidenceHigh
	}
	return ConfidenceLow
}

func containsAny(haystack string, needles []string) bool {
	for _, needle := range needles {
		if strings.Contains(haystack, needle) {
			return true
		}
	}
	return false
}

const knowledgeClassifierSystemPrompt = `You are a query classifier for a financial AI governance system.
Classify the query into exactly one of three categories:

KNOWLEDGE - answerable from general banking or finance knowledge.
            No real data needed. Examples: definitions, regulations,
            compliance rules, general explanations.

GROUNDED  - requires fetching real data from a database or API.
            Involves specific entities, time ranges, or live values.

HYBRID    - requires both real data AND regulatory knowledge together.

Reply with ONLY the single word KNOWLEDGE, GROUNDED, or HYBRID.
Do not explain. Do not add punctuation.`

// HybridClassifier runs the RuleClassifier first; only when that's not
// confident does it spend a (separate, cheap, deterministic) LLM call to
// disambiguate. If that call fails or returns something unparseable, it
// falls back to the rule result rather than failing the request.
type HybridClassifier struct {
	rules      *RuleClassifier
	llm        llm.LLMProvider
	llmEnabled bool
	logger     *zap.Logger
}

func NewHybridClassifier(provider llm.LLMProvider, logger *zap.Logger) *HybridClassifier {
	return &HybridClassifier{
		rules:      NewRuleClassifier(),
		llm:        provider,
		llmEnabled: provider != nil,
		logger:     logger,
	}
}

// DisableLLM turns off the LLM escalation step (e.g. in tests), leaving
// pure rule-based classification.
func (c *HybridClassifier) DisableLLM() { c.llmEnabled = false }

func (c *HybridClassifier) Classify(ctx context.Context, query string) (ClassificationResult, error) {
	ruleResult, err := c.rules.Classify(ctx, query)
	if err != nil {
		return ClassificationResult{}, err
	}
	if ruleResult.Confidence == ConfidenceHigh || !c.llmEnabled {
		return ruleResult, nil
	}

	llmType, err := c.classifyWithLLM(ctx, query)
	if err != nil {
		if c.logger != nil {
			c.logger.Error("classifier LLM call failed, falling back to rule result", zap.Error(err))
		}
		ruleResult.Method = MethodRuleFallback
		return ruleResult, nil
	}
	if llmType == "" {
		// Unparseable reply: same treatment as a failed call.
		ruleResult.Method = MethodRuleFallback
		return ruleResult, nil
	}
	return ClassificationResult{
		Type:       llmType,
		Confidence: ConfidenceHigh,
		Method:     MethodLLM,
		Reasoning:  "classifier LLM call",
	}, nil
}

func (c *HybridClassifier) classifyWithLLM(ctx context.Context, query string) (QueryType, error) {
	resp, err := c.llm.Generate(ctx, &llm.GenerateRequest{
		SystemPrompt: knowledgeClassifierSystemPrompt,
		UserPrompt:   query,
		Metadata: map[string]any{
			"max_tokens":  5,
			"temperature": 0.0,
		},
	})
	if err != nil {
		return "", err
	}
	switch strings.ToUpper(strings.TrimSpace(resp.Text)) {
	case "KNOWLEDGE":
		return QueryTypeKnowledge, nil
	case "GROUNDED":
		return QueryTypeGrounded, nil
	case "HYBRID":
		return QueryTypeHybrid, nil
	default:
		return "", nil
	}
}

var _ Classifier = (*RuleClassifier)(nil)
var _ Classifier = (*HybridClassifier)(nil)
