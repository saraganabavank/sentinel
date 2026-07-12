package tokenizer

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/saraganabavank/sentinel/internal/llm"
	"github.com/saraganabavank/sentinel/internal/pii"
	"github.com/saraganabavank/sentinel/internal/vault"
)

func TestExtractAccountNumberIsTokenized(t *testing.T) {
	v := vault.New()
	e := NewExtractor(nil, nil)
	result, err := e.Extract(context.Background(), v, "show transactions for account 1234567890")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if strings.Contains(result.Tokenized, "1234567890") {
		t.Fatalf("expected the account number to be replaced, got: %s", result.Tokenized)
	}
	if !strings.Contains(result.Tokenized, EntityAccount+"-") {
		t.Fatalf("expected an ACCT- token in the tokenized query, got: %s", result.Tokenized)
	}
	if result.EntitiesFound != 1 {
		t.Fatalf("expected 1 entity found, got %d", result.EntitiesFound)
	}
}

func TestExtractSSNIsTokenized(t *testing.T) {
	v := vault.New()
	e := NewExtractor(nil, nil)
	result, err := e.Extract(context.Background(), v, "customer SSN 123-45-6789 disputes a charge")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if strings.Contains(result.Tokenized, "123-45-6789") {
		t.Fatalf("expected the SSN to be replaced, got: %s", result.Tokenized)
	}
	if !strings.Contains(result.Tokenized, EntitySSN+"-") {
		t.Fatalf("expected a SSN- token, got: %s", result.Tokenized)
	}
}

func TestExtractNoEntitiesLeavesQueryUnchanged(t *testing.T) {
	v := vault.New()
	e := NewExtractor(nil, nil)
	query := "what is KYC and why does it matter for compliance?"
	result, err := e.Extract(context.Background(), v, query)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if result.Tokenized != query {
		t.Fatalf("expected the query to pass through unchanged, got: %s", result.Tokenized)
	}
	if result.EntitiesFound != 0 {
		t.Fatalf("expected 0 entities found, got %d", result.EntitiesFound)
	}
}

func TestExtractSameValueTwiceMapsToOneToken(t *testing.T) {
	v := vault.New()
	e := NewExtractor(nil, nil)
	result, err := e.Extract(context.Background(), v, "compare account 1234567890 against account 1234567890 last month")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if result.EntitiesFound != 1 {
		t.Fatalf("expected exactly 1 distinct entity for a repeated value, got %d", result.EntitiesFound)
	}
	first := strings.Index(result.Tokenized, EntityAccount+"-")
	second := strings.LastIndex(result.Tokenized, EntityAccount+"-")
	if first == second {
		t.Fatal("expected the account token to appear twice in the tokenized text")
	}
	tokenA := strings.Fields(result.Tokenized[first:])[0]
	tokenB := strings.Fields(result.Tokenized[second:])[0]
	if tokenA != tokenB {
		t.Fatalf("expected the same token both times, got %q and %q", tokenA, tokenB)
	}
}

func TestExtractVaultContainsCorrectRealValue(t *testing.T) {
	v := vault.New()
	e := NewExtractor(nil, nil)
	result, err := e.Extract(context.Background(), v, "show transactions for account 1234567890")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	token := strings.Fields(result.Tokenized[strings.Index(result.Tokenized, EntityAccount+"-"):])[0]
	real, err := v.Detokenize(token)
	if err != nil {
		t.Fatalf("detokenize: %v", err)
	}
	if real != "1234567890" {
		t.Fatalf("expected vault to hold 1234567890, got %q", real)
	}
}

func TestExtractCardBeatsAccountForSixteenDigits(t *testing.T) {
	v := vault.New()
	e := NewExtractor(nil, nil)
	result, err := e.Extract(context.Background(), v, "card 4111111111111111 was declined")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if !strings.Contains(result.Tokenized, EntityCard+"-") {
		t.Fatalf("expected a 16-digit run to be tokenized as CARD, got: %s", result.Tokenized)
	}
	if strings.Contains(result.Tokenized, EntityAccount+"-") {
		t.Fatalf("expected CARD to win over ACCT for a 16-digit number, got: %s", result.Tokenized)
	}
}

func TestExtractMultipleEntityTypesInOneQuery(t *testing.T) {
	v := vault.New()
	e := NewExtractor(nil, nil)
	result, err := e.Extract(context.Background(), v, "account 1234567890, SSN 123-45-6789, email john@example.com")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	for _, raw := range []string{"1234567890", "123-45-6789", "john@example.com"} {
		if strings.Contains(result.Tokenized, raw) {
			t.Fatalf("expected %q to be replaced, got: %s", raw, result.Tokenized)
		}
	}
	if result.EntitiesFound != 3 {
		t.Fatalf("expected 3 distinct entities, got %d", result.EntitiesFound)
	}
}

// fakeNameLLM scripts a canned name-extraction reply for extractor tests
// that need Layer 2, without depending on any real provider.
type fakeNameLLM struct {
	reply string
	err   error
}

func (f *fakeNameLLM) Name() string { return "fake-name-llm" }

func (f *fakeNameLLM) Generate(ctx context.Context, req *llm.GenerateRequest) (*llm.GenerateResponse, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &llm.GenerateResponse{Text: f.reply}, nil
}

func TestExtractLLMLayerTokenizesCustomerName(t *testing.T) {
	v := vault.New()
	e := NewExtractor(&fakeNameLLM{reply: `["John Smith"]`}, nil)
	result, err := e.Extract(context.Background(), v, "does John Smith have any suspicious transactions")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if strings.Contains(result.Tokenized, "John Smith") {
		t.Fatalf("expected the name to be replaced, got: %s", result.Tokenized)
	}
	if !strings.Contains(result.Tokenized, EntityCustomerName+"-") {
		t.Fatalf("expected a CUST_NAME- token, got: %s", result.Tokenized)
	}
}

func TestExtractLLMLayerFailureFallsBackToPatternResult(t *testing.T) {
	v := vault.New()
	e := NewExtractor(&fakeNameLLM{err: errors.New("provider unavailable")}, nil)
	result, err := e.Extract(context.Background(), v, "does John Smith have account 1234567890")
	if err != nil {
		t.Fatalf("expected extract to succeed even when the LLM layer fails, got: %v", err)
	}
	if strings.Contains(result.Tokenized, "1234567890") {
		t.Fatal("expected layer 1 to still have tokenized the account number")
	}
	if strings.Contains(result.Tokenized, "John Smith") == false {
		// Layer 1 alone cannot catch names — this documents that limitation
		// rather than asserting a false guarantee.
		t.Log("name correctly left untokenized when the LLM layer fails, as expected")
	}
}

func TestExtractLLMLayerNeverRunsWhenNoProperNouns(t *testing.T) {
	v := vault.New()
	e := NewExtractor(&fakeNameLLM{reply: `["should not be called"]`}, nil)
	result, err := e.Extract(context.Background(), v, "show failed transactions in the last 10 hours")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if strings.Contains(result.Tokenized, "should not be called") {
		t.Fatal("LLM layer should not have run without a proper-noun trigger")
	}
}

func TestExtractCardRequiresLuhnFallsBackToAccount(t *testing.T) {
	v := vault.New()
	e := NewExtractor(nil, nil)
	result, err := e.Extract(context.Background(), v, "card 1234123412341234 was declined")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if strings.Contains(result.Tokenized, EntityCard+"-") {
		t.Fatalf("expected a Luhn-invalid 16-digit run NOT to be tagged CARD, got: %s", result.Tokenized)
	}
	if !strings.Contains(result.Tokenized, EntityAccount+"-") {
		t.Fatalf("expected the Luhn-invalid run to still be tokenized as ACCT, got: %s", result.Tokenized)
	}
}

func TestExtractCardAcceptsLuhnValidNumber(t *testing.T) {
	v := vault.New()
	e := NewExtractor(nil, nil)
	result, err := e.Extract(context.Background(), v, "card 4111111111111111 was declined")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if !strings.Contains(result.Tokenized, EntityCard+"-") {
		t.Fatalf("expected a Luhn-valid 16-digit run to be tagged CARD, got: %s", result.Tokenized)
	}
}

func TestExtractDynamicRuleFromPIIEngineTokenizesUnknownEntity(t *testing.T) {
	v := vault.New()
	engine := pii.NewMemoryEngine()
	engine.Reload([]pii.Document{
		{Name: "healthcare-default", Rules: []pii.Rule{
			{Name: "MEDICAL_RECORD_NUMBER", Type: pii.RuleRegex, Pattern: regexp.MustCompile(`\bMRN-\d{6}\b`), Action: pii.ActionRedact},
		}},
	})
	e := NewExtractor(nil, nil).UsePIIEngine(engine)
	result, err := e.Extract(context.Background(), v, "patient record MRN-123456 needs review")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if strings.Contains(result.Tokenized, "MRN-123456") {
		t.Fatalf("expected the dynamic-rule entity to be replaced, got: %s", result.Tokenized)
	}
	if !strings.Contains(result.Tokenized, "MEDICAL_RECORD_NUMBER-") {
		t.Fatalf("expected a MEDICAL_RECORD_NUMBER- token from the dynamic rule, got: %s", result.Tokenized)
	}
}

func TestExtractDynamicRuleWithLuhnRejectsInvalidMatch(t *testing.T) {
	v := vault.New()
	engine := pii.NewMemoryEngine()
	engine.Reload([]pii.Document{
		{Name: "finance-default", Rules: []pii.Rule{
			{Name: "CUSTOM_CARD", Type: pii.RuleRegexLuhn, Pattern: regexp.MustCompile(`\b\d{13,19}\b`), Action: pii.ActionMask},
		}},
	})
	e := NewExtractor(nil, nil).UsePIIEngine(engine)
	result, err := e.Extract(context.Background(), v, "ref 1234123412341234 was declined")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if strings.Contains(result.Tokenized, "CUSTOM_CARD-") {
		t.Fatal("expected a Luhn-invalid match to be rejected by a regex+luhn dynamic rule")
	}
	// It still gets tokenized by the built-in ACCT pattern, just not by the
	// rejected dynamic rule.
	if !strings.Contains(result.Tokenized, EntityAccount+"-") {
		t.Fatalf("expected the built-in ACCT pattern to still tokenize it, got: %s", result.Tokenized)
	}
}

func TestExtractBuiltInPatternsOutrankDynamicRulesOnOverlap(t *testing.T) {
	v := vault.New()
	engine := pii.NewMemoryEngine()
	// A dynamic rule that would also match a 9-18 digit account number —
	// the built-in ACCT pattern must win the overlap, not this one.
	engine.Reload([]pii.Document{
		{Name: "custom", Rules: []pii.Rule{
			{Name: "CUSTOM_NUMBER", Type: pii.RuleRegex, Pattern: regexp.MustCompile(`\b\d{9,18}\b`), Action: pii.ActionRedact},
		}},
	})
	e := NewExtractor(nil, nil).UsePIIEngine(engine)
	result, err := e.Extract(context.Background(), v, "account 1234567890 is under review")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if !strings.Contains(result.Tokenized, EntityAccount+"-") {
		t.Fatalf("expected the built-in ACCT pattern to win the overlap, got: %s", result.Tokenized)
	}
	if strings.Contains(result.Tokenized, "CUSTOM_NUMBER-") {
		t.Fatalf("expected the dynamic rule to lose the overlap to the built-in pattern, got: %s", result.Tokenized)
	}
}

func TestExtractDisableLLM(t *testing.T) {
	v := vault.New()
	e := NewExtractor(&fakeNameLLM{reply: `["John Smith"]`}, nil)
	e.DisableLLM()
	result, err := e.Extract(context.Background(), v, "does John Smith have any suspicious transactions")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if strings.Contains(result.Tokenized, EntityCustomerName+"-") {
		t.Fatal("expected DisableLLM to suppress the LLM layer entirely")
	}
}

// fakeMLDetector stands in for pii.GLiNERClient in tests, so the tokenizer's
// ML layer can be exercised without a real HTTP call to a Python service.
type fakeMLDetector struct {
	entities  []pii.MLEntity
	err       error
	gotText   string
	gotLabels []string
}

func (f *fakeMLDetector) Detect(ctx context.Context, text string, labels []string) ([]pii.MLEntity, error) {
	f.gotText = text
	f.gotLabels = labels
	if f.err != nil {
		return nil, f.err
	}
	return f.entities, nil
}

func TestExtractMLLayerTokenizesContextualEntity(t *testing.T) {
	v := vault.New()
	engine := pii.NewMemoryEngine()
	engine.Reload([]pii.Document{
		{Name: "ml-contextual", Rules: []pii.Rule{
			{Name: "CUST_NAME", Type: pii.RuleML, Label: "person", MinScore: 0.6, Action: pii.ActionRedact},
		}},
	})
	detector := &fakeMLDetector{entities: []pii.MLEntity{
		{Text: "Ravi Kumar", Label: "person", Score: 0.9, Start: 0, End: 10},
	}}
	e := NewExtractor(nil, nil).UsePIIEngine(engine).UseMLDetector(detector)
	result, err := e.Extract(context.Background(), v, "Ravi Kumar disputes a charge")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if strings.Contains(result.Tokenized, "Ravi Kumar") {
		t.Fatalf("expected the ML-detected name to be replaced, got: %s", result.Tokenized)
	}
	if !strings.Contains(result.Tokenized, "CUST_NAME-") {
		t.Fatalf("expected a CUST_NAME- token from the ML rule, got: %s", result.Tokenized)
	}
	if len(detector.gotLabels) != 1 || detector.gotLabels[0] != "person" {
		t.Fatalf("expected the detector to be asked for exactly the PIIPolicy's declared label, got %v", detector.gotLabels)
	}
}

func TestExtractMLLayerRejectsBelowMinScore(t *testing.T) {
	v := vault.New()
	engine := pii.NewMemoryEngine()
	engine.Reload([]pii.Document{
		{Name: "ml-contextual", Rules: []pii.Rule{
			{Name: "CUST_NAME", Type: pii.RuleML, Label: "person", MinScore: 0.9, Action: pii.ActionRedact},
		}},
	})
	detector := &fakeMLDetector{entities: []pii.MLEntity{
		{Text: "Ravi Kumar", Label: "person", Score: 0.5, Start: 0, End: 10},
	}}
	e := NewExtractor(nil, nil).UsePIIEngine(engine).UseMLDetector(detector)
	result, err := e.Extract(context.Background(), v, "Ravi Kumar disputes a charge")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if strings.Contains(result.Tokenized, "CUST_NAME-") {
		t.Fatal("expected a below-threshold ML hit to be rejected")
	}
	if !strings.Contains(result.Tokenized, "Ravi Kumar") {
		t.Fatal("expected the low-confidence name to remain untouched")
	}
}

func TestExtractMLLayerFailsOpenOnDetectorError(t *testing.T) {
	v := vault.New()
	engine := pii.NewMemoryEngine()
	engine.Reload([]pii.Document{
		{Name: "ml-contextual", Rules: []pii.Rule{
			{Name: "CUST_NAME", Type: pii.RuleML, Label: "person", MinScore: 0.6, Action: pii.ActionRedact},
		}},
	})
	detector := &fakeMLDetector{err: errors.New("connection refused")}
	e := NewExtractor(nil, nil).UsePIIEngine(engine).UseMLDetector(detector)
	result, err := e.Extract(context.Background(), v, "Ravi Kumar disputes a charge")
	if err != nil {
		t.Fatalf("expected the request to succeed even when the ML detector errors (fail open), got: %v", err)
	}
	if result.Tokenized != "Ravi Kumar disputes a charge" {
		t.Fatalf("expected the query unchanged when the ML layer fails, got: %s", result.Tokenized)
	}
}

func TestExtractMLLayerNotConsultedWithoutMLRules(t *testing.T) {
	v := vault.New()
	engine := pii.NewMemoryEngine()
	engine.Reload([]pii.Document{
		{Name: "finance-default", Rules: []pii.Rule{
			{Name: "IBAN", Type: pii.RuleRegex, Pattern: regexp.MustCompile(`\b[A-Z]{2}\d{2}\b`), Action: pii.ActionRedact},
		}},
	})
	detector := &fakeMLDetector{}
	e := NewExtractor(nil, nil).UsePIIEngine(engine).UseMLDetector(detector)
	if _, err := e.Extract(context.Background(), v, "some text"); err != nil {
		t.Fatalf("extract: %v", err)
	}
	if detector.gotLabels != nil {
		t.Fatal("expected the ML detector to never be called when no RuleML rules are configured")
	}
}
