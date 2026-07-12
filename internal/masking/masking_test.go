package masking

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/saraganabavank/sentinel/internal/pii"
)

func TestMaskTextRedactsSSN(t *testing.T) {
	text, changed := MaskText("support", "customer SSN 123-45-6789 disputes a charge")
	if !changed {
		t.Fatal("expected MaskText to report a change")
	}
	if strings.Contains(text, "123-45-6789") {
		t.Fatalf("expected the SSN to be redacted, got: %s", text)
	}
}

func TestMaskTextMasksAccountNumberPreservingLastFour(t *testing.T) {
	text, changed := MaskText("support", "account 1234567890 was charged")
	if !changed {
		t.Fatal("expected MaskText to report a change")
	}
	if !strings.Contains(text, "****7890") {
		t.Fatalf("expected the account number masked with last 4 digits preserved, got: %s", text)
	}
}

func TestMaskTextAuditorRoleBypassesMasking(t *testing.T) {
	text, changed := MaskText("auditor", "customer SSN 123-45-6789 disputes a charge")
	if changed {
		t.Fatal("expected auditor role to bypass masking entirely")
	}
	if !strings.Contains(text, "123-45-6789") {
		t.Fatal("expected the auditor's text to be untouched")
	}
}

func TestMaskTextWithNoPIIEngineLeavesUnknownEntitiesUntouched(t *testing.T) {
	UsePIIEngine(nil)
	text, changed := MaskText("support", "reference ORDER-REF-ABCDEF needs review")
	if changed {
		t.Fatal("expected no built-in pattern to match a non-digit, non-SSN-shaped entity")
	}
	if !strings.Contains(text, "ORDER-REF-ABCDEF") {
		t.Fatalf("expected the entity to be left untouched with no engine wired in, got: %s", text)
	}
}

func TestMaskTextConsultsDynamicPIIEngine(t *testing.T) {
	engine := pii.NewMemoryEngine()
	engine.Reload([]pii.Document{
		{Name: "healthcare-default", Rules: []pii.Rule{
			{Name: "MEDICAL_RECORD_NUMBER", Type: pii.RuleRegex, Pattern: regexp.MustCompile(`\bMRN-\d{6}\b`), Action: pii.ActionRedact},
		}},
	})
	UsePIIEngine(engine)
	defer UsePIIEngine(nil)

	text, changed := MaskText("support", "patient record MRN-123456 needs review")
	if !changed {
		t.Fatal("expected MaskText to report a change once a dynamic rule is wired in")
	}
	if !strings.Contains(text, "[MEDICAL_RECORD_NUMBER_REDACTED]") {
		t.Fatalf("expected the dynamic rule's redaction marker, got: %s", text)
	}
}

func TestMaskTextDynamicRuleWithLuhnRejectsInvalidMatch(t *testing.T) {
	engine := pii.NewMemoryEngine()
	engine.Reload([]pii.Document{
		{Name: "finance-default", Rules: []pii.Rule{
			{Name: "CUSTOM_CARD", Type: pii.RuleRegexLuhn, Pattern: regexp.MustCompile(`\b\d{13,19}\b`), Action: pii.ActionMask, PreserveEnd: 4},
		}},
	})
	UsePIIEngine(engine)
	defer UsePIIEngine(nil)

	// This 16-digit run fails Luhn, so the dynamic rule must not touch it —
	// though the built-in accountNumberPattern still masks it regardless.
	text, _ := MaskText("support", "ref 1234123412341234 was declined")
	if strings.Contains(text, "CUSTOM_CARD") {
		t.Fatalf("expected a Luhn-invalid match to be rejected by the dynamic rule, got: %s", text)
	}
}

func TestMaskJSONAppliesDynamicRuleToStringValues(t *testing.T) {
	engine := pii.NewMemoryEngine()
	engine.Reload([]pii.Document{
		{Name: "healthcare-default", Rules: []pii.Rule{
			{Name: "MEDICAL_RECORD_NUMBER", Type: pii.RuleRegex, Pattern: regexp.MustCompile(`\bMRN-\d{6}\b`), Action: pii.ActionRedact},
		}},
	})
	UsePIIEngine(engine)
	defer UsePIIEngine(nil)

	out, masked, err := MaskJSON("support", []byte(`{"note":"see MRN-123456 for history"}`))
	if err != nil {
		t.Fatalf("MaskJSON: %v", err)
	}
	if !masked {
		t.Fatal("expected MaskJSON to report a change")
	}
	if strings.Contains(string(out), "MRN-123456") {
		t.Fatalf("expected the MRN inside the JSON value to be redacted, got: %s", out)
	}
}

func TestDefaultEngineFieldKeyRuleStillApplies(t *testing.T) {
	resp, err := DefaultEngine().Mask(context.Background(), &MaskRequest{
		Role:    "support",
		Payload: map[string]any{"account_number": "1234567890"},
	})
	if err != nil {
		t.Fatalf("Mask: %v", err)
	}
	if resp.Payload["account_number"] != "****" {
		t.Fatalf("expected the account_number field-key rule to still replace with '****', got %v", resp.Payload["account_number"])
	}
}
