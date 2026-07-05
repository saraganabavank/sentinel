package pii

import (
	"regexp"
	"testing"
)

func TestIsLuhnValidAcceptsKnownTestCardNumber(t *testing.T) {
	if !IsLuhnValid("4111111111111111") {
		t.Fatal("expected the standard Visa test number to pass the Luhn checksum")
	}
	if !IsLuhnValid("4111-1111-1111-1111") {
		t.Fatal("expected hyphens to be stripped before checksum validation")
	}
}

func TestIsLuhnValidRejectsBadChecksum(t *testing.T) {
	if IsLuhnValid("1234123412341234") {
		t.Fatal("expected an arbitrary 16-digit run to fail the Luhn checksum")
	}
}

func TestIsLuhnValidRejectsWrongLength(t *testing.T) {
	if IsLuhnValid("123") {
		t.Fatal("expected a too-short number to be rejected regardless of checksum")
	}
}

func TestRuleApplyRedact(t *testing.T) {
	r := Rule{Name: "MEDICAL_RECORD_NUMBER", Action: ActionRedact}
	if got := r.Apply("MRN-123456"); got != "[MEDICAL_RECORD_NUMBER_REDACTED]" {
		t.Fatalf("expected a name-scoped redaction marker, got %q", got)
	}
}

func TestRuleApplyMaskPreservesEnd(t *testing.T) {
	r := Rule{Name: "CREDIT_CARD", Action: ActionMask, MaskChar: "X", PreserveEnd: 4}
	if got := r.Apply("4111111111111111"); got != "XXXXXXXXXXXX1111" {
		t.Fatalf("expected masked value preserving last 4 digits, got %q", got)
	}
}

func TestRuleApplyMaskDefaultsToStar(t *testing.T) {
	r := Rule{Name: "CREDIT_CARD", Action: ActionMask, PreserveEnd: 4}
	if got := r.Apply("1234567890123456"); got != "************3456" {
		t.Fatalf("expected '*' as the default mask character, got %q", got)
	}
}

func TestRuleApplyHashIsDeterministicAndNeverRawValue(t *testing.T) {
	r := Rule{Name: "CLAIM_NUMBER", Action: ActionHash}
	first := r.Apply("A123456789")
	second := r.Apply("A123456789")
	if first != second {
		t.Fatal("expected hashing the same value twice to produce the same hash")
	}
	if first == "A123456789" {
		t.Fatal("expected the hash to never equal the raw input")
	}
}

func TestMemoryEngineReloadReplacesRulesAtomically(t *testing.T) {
	e := NewMemoryEngine()
	if got := e.Rules(); len(got) != 0 {
		t.Fatalf("expected a fresh engine to have no rules, got %d", len(got))
	}
	e.Reload([]Document{
		{Name: "finance-default", Rules: []Rule{{Name: "IBAN", Type: RuleRegex, Pattern: regexp.MustCompile(`[A-Z]{2}`), Action: ActionRedact}}},
	})
	rules := e.Rules()
	if len(rules) != 1 || rules[0].Name != "IBAN" {
		t.Fatalf("expected exactly the reloaded IBAN rule, got %+v", rules)
	}

	// A second Reload with an empty doc set must fully replace, not append.
	e.Reload(nil)
	if got := e.Rules(); len(got) != 0 {
		t.Fatalf("expected Reload(nil) to clear the rule set, got %d rules", len(got))
	}
}

func TestMemoryEngineReloadMergesMultipleDocuments(t *testing.T) {
	e := NewMemoryEngine()
	e.Reload([]Document{
		{Name: "finance-default", Rules: []Rule{{Name: "IBAN", Type: RuleRegex, Pattern: regexp.MustCompile(`x`), Action: ActionRedact}}},
		{Name: "healthcare-default", Rules: []Rule{{Name: "MRN", Type: RuleRegex, Pattern: regexp.MustCompile(`y`), Action: ActionRedact}}},
	})
	rules := e.Rules()
	if len(rules) != 2 {
		t.Fatalf("expected rules from both documents merged, got %d", len(rules))
	}
}

func TestMemoryEngineRulesReturnsIndependentSnapshot(t *testing.T) {
	e := NewMemoryEngine()
	e.Reload([]Document{{Name: "d", Rules: []Rule{{Name: "A"}, {Name: "B"}}}})
	snapshot := e.Rules()
	snapshot[0].Name = "MUTATED"
	if fresh := e.Rules(); fresh[0].Name == "MUTATED" {
		t.Fatal("expected Rules() to return a copy, not a reference to internal state")
	}
}
