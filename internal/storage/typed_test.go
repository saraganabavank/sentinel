package storage

import (
	"context"
	"testing"

	"github.com/saraganabavank/sentinel/internal/resource"
)

func TestServiceAccountRoundTrip(t *testing.T) {
	store := NewTypedStore(NewMemoryClient())
	ctx := context.Background()

	if _, err := store.GetServiceAccount(ctx, "bot"); err == nil {
		t.Fatal("expected an error getting a ServiceAccount that hasn't been created")
	}

	if err := store.PutServiceAccount(ctx, &resource.ServiceAccount{
		Metadata: resource.ObjectMeta{Name: "bot"},
		Spec:     resource.ServiceAccountSpec{Description: "CI bot"},
	}); err != nil {
		t.Fatalf("put: %v", err)
	}

	got, err := store.GetServiceAccount(ctx, "bot")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Spec.Description != "CI bot" {
		t.Fatalf("expected description %q, got %q", "CI bot", got.Spec.Description)
	}

	list, err := store.ListServiceAccounts(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 || list[0].Metadata.Name != "bot" {
		t.Fatalf("expected exactly one ServiceAccount named bot, got %+v", list)
	}

	if err := store.DeleteServiceAccount(ctx, "bot"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := store.GetServiceAccount(ctx, "bot"); err == nil {
		t.Fatal("expected an error getting a deleted ServiceAccount")
	}
}

func TestPolicyBindingRoundTrip(t *testing.T) {
	store := NewTypedStore(NewMemoryClient())
	ctx := context.Background()

	if err := store.PutPolicyBinding(ctx, &resource.PolicyBinding{
		Metadata: resource.ObjectMeta{Name: "bot-support"},
		Spec:     resource.PolicyBindingSpec{ServiceAccount: "bot", Policy: "support-policy"},
	}); err != nil {
		t.Fatalf("put: %v", err)
	}

	got, err := store.GetPolicyBinding(ctx, "bot-support")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Spec.ServiceAccount != "bot" || got.Spec.Policy != "support-policy" {
		t.Fatalf("unexpected spec: %+v", got.Spec)
	}

	list, err := store.ListPolicyBindings(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("expected exactly one PolicyBinding, got %d", len(list))
	}

	if err := store.DeletePolicyBinding(ctx, "bot-support"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := store.GetPolicyBinding(ctx, "bot-support"); err == nil {
		t.Fatal("expected an error getting a deleted PolicyBinding")
	}
}
