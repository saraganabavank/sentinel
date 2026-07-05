package controllers

import (
	"context"
	"testing"
	"time"

	"github.com/example/sentinel/internal/pii"
	"github.com/example/sentinel/internal/resource"
	"github.com/example/sentinel/internal/storage"
)

func TestPIIPolicyControllerReconcilesValidRules(t *testing.T) {
	store := storage.NewTypedStore(storage.NewMemoryClient())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := store.PutPIIPolicy(ctx, &resource.PIIPolicy{
		Metadata: resource.ObjectMeta{Name: "finance-default"},
		Spec: resource.PIIPolicySpec{
			Domain: "finance",
			Rules: []resource.PIIRule{
				{Name: "CREDIT_CARD", Type: "regex+luhn", Pattern: `\b\d{13,19}\b`, Action: "MASK", PreserveEnd: 4},
			},
		},
	}); err != nil {
		t.Fatalf("put piipolicy: %v", err)
	}

	engine := pii.NewMemoryEngine()
	controller := NewPIIPolicyController(store, engine, nil)

	runCtx, runCancel := context.WithCancel(context.Background())
	defer runCancel()
	go controller.Run(runCtx)

	waitFor(t, func() bool {
		stored, err := store.GetPIIPolicy(context.Background(), "finance-default")
		return err == nil && stored.Status.Phase == resource.PhaseReady
	})

	waitFor(t, func() bool {
		rules := engine.Rules()
		return len(rules) == 1 && rules[0].Name == "CREDIT_CARD"
	})
}

func TestPIIPolicyControllerFailsClosedOnInvalidPattern(t *testing.T) {
	store := storage.NewTypedStore(storage.NewMemoryClient())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := store.PutPIIPolicy(ctx, &resource.PIIPolicy{
		Metadata: resource.ObjectMeta{Name: "broken"},
		Spec: resource.PIIPolicySpec{
			Rules: []resource.PIIRule{
				{Name: "BAD", Type: "regex", Pattern: `[`, Action: "REDACT"},
			},
		},
	}); err != nil {
		t.Fatalf("put piipolicy: %v", err)
	}

	engine := pii.NewMemoryEngine()
	controller := NewPIIPolicyController(store, engine, nil)

	runCtx, runCancel := context.WithCancel(context.Background())
	defer runCancel()
	go controller.Run(runCtx)

	waitFor(t, func() bool {
		stored, err := store.GetPIIPolicy(context.Background(), "broken")
		return err == nil && stored.Status.Phase == resource.PhaseDegraded
	})

	// The resource must contribute zero rules, not the ones that happened
	// to compile — a fail-closed guarantee for a governance feature.
	if rules := engine.Rules(); len(rules) != 0 {
		t.Fatalf("expected zero rules from a Degraded policy, got %d", len(rules))
	}
}

func TestPIIPolicyControllerFailsClosedOnUnknownAction(t *testing.T) {
	store := storage.NewTypedStore(storage.NewMemoryClient())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := store.PutPIIPolicy(ctx, &resource.PIIPolicy{
		Metadata: resource.ObjectMeta{Name: "broken-action"},
		Spec: resource.PIIPolicySpec{
			Rules: []resource.PIIRule{
				{Name: "SSN", Type: "regex", Pattern: `\d+`, Action: "DELETE_EVERYTHING"},
			},
		},
	}); err != nil {
		t.Fatalf("put piipolicy: %v", err)
	}

	engine := pii.NewMemoryEngine()
	controller := NewPIIPolicyController(store, engine, nil)

	runCtx, runCancel := context.WithCancel(context.Background())
	defer runCancel()
	go controller.Run(runCtx)

	waitFor(t, func() bool {
		stored, err := store.GetPIIPolicy(context.Background(), "broken-action")
		return err == nil && stored.Status.Phase == resource.PhaseDegraded
	})
}

func TestCompilePIIRulesRejectsUnknownType(t *testing.T) {
	_, err := compilePIIRules([]resource.PIIRule{{Name: "X", Type: "llm-ner", Pattern: "", Action: "REDACT"}})
	if err == nil {
		t.Fatal("expected an unknown rule type to be rejected")
	}
}
