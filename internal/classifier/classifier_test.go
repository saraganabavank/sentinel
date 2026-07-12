package classifier

import (
	"context"
	"errors"
	"testing"

	"github.com/saraganabavank/sentinel/internal/llm"
)

func TestRuleClassifierKnowledgeExamples(t *testing.T) {
	rc := NewRuleClassifier()
	// "what is RBI's rule on suspicious transactions?" is deliberately not
	// included here: it contains both a knowledge signal ("rbi") and
	// grounded signals ("suspicious", "transactions"), which the spec's own
	// literal Hybrid-signal rule ("grounded AND knowledge present -> hybrid")
	// says should classify as hybrid, even though the spec's example table
	// separately files this exact query under "knowledge" — the two parts
	// of the spec disagree on this input. See
	// TestRuleClassifierSpecAmbiguousExamples for the documented behavior.
	examples := []string{
		"what is AML?",
		"explain KYC compliance",
		"explain PMLA 2002",
	}
	for _, q := range examples {
		result, err := rc.Classify(context.Background(), q)
		if err != nil {
			t.Fatalf("Classify(%q): %v", q, err)
		}
		if result.Type != QueryTypeKnowledge {
			t.Errorf("Classify(%q) = %s, want knowledge", q, result.Type)
		}
	}
}

func TestRuleClassifierGroundedExamples(t *testing.T) {
	rc := NewRuleClassifier()
	// "what is customer C001 account balance?" is deliberately not included
	// here for the same reason as above: "what is" is a knowledge signal,
	// "account"/"balance" are grounded signals, so the spec's own literal
	// rule says hybrid even though its example table says grounded.
	examples := []string{
		"show failed transactions in last 10 hours",
		"list pending settlements for branch BRN042",
		"how many suspicious transactions today?",
		"find blocked cards this week",
	}
	for _, q := range examples {
		result, err := rc.Classify(context.Background(), q)
		if err != nil {
			t.Fatalf("Classify(%q): %v", q, err)
		}
		if result.Type != QueryTypeGrounded {
			t.Errorf("Classify(%q) = %s, want grounded", q, result.Type)
		}
	}
}

// TestRuleClassifierSpecAmbiguousExamples documents two inputs where the
// spec's literal "grounded signals present AND knowledge signals present ->
// hybrid" rule and the spec's own worked-example table disagree (see the
// comments in TestRuleClassifierKnowledgeExamples/GroundedExamples). This
// implementation follows the literal rule text, not the example table, for
// both: it's the traceable, unambiguous choice absent a tie-breaking rule
// the spec never actually specified.
func TestRuleClassifierSpecAmbiguousExamples(t *testing.T) {
	rc := NewRuleClassifier()
	cases := map[string]QueryType{
		"what is RBI's rule on suspicious transactions?": QueryTypeHybrid,
		"what is customer C001 account balance?":         QueryTypeHybrid,
	}
	for query, want := range cases {
		result, err := rc.Classify(context.Background(), query)
		if err != nil {
			t.Fatalf("Classify(%q): %v", query, err)
		}
		if result.Type != want {
			t.Errorf("Classify(%q) = %s, want %s (per literal rule text)", query, result.Type, want)
		}
	}
}

func TestRuleClassifierHybridExamples(t *testing.T) {
	rc := NewRuleClassifier()
	examples := []string{
		"is customer C001 pattern suspicious per RBI guidelines?",
		"does branch BRN042 comply with AML thresholds?",
		"flag transactions that violate PMLA reporting rules",
	}
	for _, q := range examples {
		result, err := rc.Classify(context.Background(), q)
		if err != nil {
			t.Fatalf("Classify(%q): %v", q, err)
		}
		if result.Type != QueryTypeHybrid {
			t.Errorf("Classify(%q) = %s, want hybrid", q, result.Type)
		}
	}
}

func TestRuleClassifierShortQueryIsLowConfidence(t *testing.T) {
	rc := NewRuleClassifier()
	result, err := rc.Classify(context.Background(), "show it")
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if result.Confidence != ConfidenceLow {
		t.Fatalf("expected low confidence for a query under 4 words, got %s", result.Confidence)
	}
}

// fakeLLMProvider lets tests control exactly what the classifier's LLM
// escalation call sees, without a real network call.
type fakeLLMProvider struct {
	text string
	err  error
}

func (f *fakeLLMProvider) Name() string { return "fake" }

func (f *fakeLLMProvider) Generate(ctx context.Context, req *llm.GenerateRequest) (*llm.GenerateResponse, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &llm.GenerateResponse{Text: f.text}, nil
}

func TestHybridClassifierEscalatesOnLowConfidence(t *testing.T) {
	c := NewHybridClassifier(&fakeLLMProvider{text: "HYBRID"}, nil)
	result, err := c.Classify(context.Background(), "ambiguous stuff")
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if result.Method != MethodLLM {
		t.Fatalf("expected low-confidence rule result to escalate to the LLM, got method=%s", result.Method)
	}
	if result.Type != QueryTypeHybrid {
		t.Fatalf("expected LLM-classified type hybrid, got %s", result.Type)
	}
}

func TestHybridClassifierDoesNotEscalateOnHighConfidence(t *testing.T) {
	c := NewHybridClassifier(&fakeLLMProvider{err: errors.New("should never be called")}, nil)
	result, err := c.Classify(context.Background(), "show failed transactions last 10 hours")
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if result.Method != MethodRule {
		t.Fatalf("expected a high-confidence rule match to skip the LLM entirely, got method=%s", result.Method)
	}
}

func TestHybridClassifierFallsBackWhenLLMFails(t *testing.T) {
	c := NewHybridClassifier(&fakeLLMProvider{err: errors.New("provider unreachable")}, nil)
	result, err := c.Classify(context.Background(), "ambiguous stuff")
	if err != nil {
		t.Fatalf("Classify must not return an error when the classifier LLM fails: %v", err)
	}
	if result.Method != MethodRuleFallback {
		t.Fatalf("expected rule_fallback method, got %s", result.Method)
	}
}

func TestHybridClassifierFallsBackOnUnparseableReply(t *testing.T) {
	c := NewHybridClassifier(&fakeLLMProvider{text: "I'm not sure, maybe both?"}, nil)
	result, err := c.Classify(context.Background(), "ambiguous stuff")
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if result.Method != MethodRuleFallback {
		t.Fatalf("expected rule_fallback method for an unparseable LLM reply, got %s", result.Method)
	}
}

func TestHybridClassifierDisableLLM(t *testing.T) {
	c := NewHybridClassifier(&fakeLLMProvider{err: errors.New("should never be called")}, nil)
	c.DisableLLM()
	result, err := c.Classify(context.Background(), "ambiguous stuff")
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if result.Method != MethodRule {
		t.Fatalf("expected rule method with LLM disabled, got %s", result.Method)
	}
}
