package rbac

import (
	"context"
	"testing"

	"github.com/saraganabavank/sentinel/internal/auth"
	"github.com/saraganabavank/sentinel/internal/resource"
	"github.com/saraganabavank/sentinel/internal/storage"
)

// TestLivePolicyBindingLookupRevokesImmediately is the actual guarantee
// Phase B exists for: creating a PolicyBinding authorizes its ServiceAccount
// on the very next request with no restart, and deleting it denies the very
// next request with no restart -- there's nothing cached to go stale.
func TestLivePolicyBindingLookupRevokesImmediately(t *testing.T) {
	store := storage.NewTypedStore(storage.NewMemoryClient())
	ctx := context.Background()
	authorizer := NewMemoryAuthorizer(store, nil)

	identity := auth.Identity{Subject: "bot", Tenant: "default"}

	if err := authorizer.Authorize(ctx, identity, "ask", "query"); err == nil {
		t.Fatal("expected denial: no PolicyBinding exists for this ServiceAccount yet")
	}

	if err := store.PutPolicy(ctx, &resource.Policy{
		Metadata: resource.ObjectMeta{Name: "support-policy"},
		Spec:     resource.PolicySpec{Role: "support"},
	}); err != nil {
		t.Fatalf("put policy: %v", err)
	}
	if err := store.PutPolicyBinding(ctx, &resource.PolicyBinding{
		Metadata: resource.ObjectMeta{Name: "bot-support"},
		Spec:     resource.PolicyBindingSpec{ServiceAccount: "bot", Policy: "support-policy"},
	}); err != nil {
		t.Fatalf("put policy binding: %v", err)
	}

	if err := authorizer.Authorize(ctx, identity, "ask", "query"); err != nil {
		t.Fatalf("expected the new PolicyBinding to authorize immediately, got: %v", err)
	}

	if err := store.DeletePolicyBinding(ctx, "bot-support"); err != nil {
		t.Fatalf("delete policy binding: %v", err)
	}

	if err := authorizer.Authorize(ctx, identity, "ask", "query"); err == nil {
		t.Fatal("expected deleting the PolicyBinding to revoke access immediately")
	}
}

// TestPolicyBindingToDeletedPolicyDoesNotAuthorize covers the case where the
// binding itself is intact but the Policy it points at is gone -- a binding
// pointing at nothing shouldn't silently keep granting access.
func TestPolicyBindingToDeletedPolicyDoesNotAuthorize(t *testing.T) {
	store := storage.NewTypedStore(storage.NewMemoryClient())
	ctx := context.Background()
	authorizer := NewMemoryAuthorizer(store, nil)

	if err := store.PutPolicy(ctx, &resource.Policy{
		Metadata: resource.ObjectMeta{Name: "support-policy"},
		Spec:     resource.PolicySpec{Role: "support"},
	}); err != nil {
		t.Fatalf("put policy: %v", err)
	}
	if err := store.PutPolicyBinding(ctx, &resource.PolicyBinding{
		Metadata: resource.ObjectMeta{Name: "bot-support"},
		Spec:     resource.PolicyBindingSpec{ServiceAccount: "bot", Policy: "support-policy"},
	}); err != nil {
		t.Fatalf("put policy binding: %v", err)
	}
	if err := store.DeletePolicy(ctx, "support-policy"); err != nil {
		t.Fatalf("delete policy: %v", err)
	}

	identity := auth.Identity{Subject: "bot", Tenant: "default"}
	if err := authorizer.Authorize(ctx, identity, "ask", "query"); err == nil {
		t.Fatal("expected denial: the bound Policy no longer exists")
	}
}

// TestLegacyJWTEmbeddedRolesStillAuthorize confirms the bootstrap-admin
// token flow (roles embedded directly in the JWT, no ServiceAccount/
// PolicyBinding involved) still works unchanged alongside the new
// live-lookup path.
func TestLegacyJWTEmbeddedRolesStillAuthorize(t *testing.T) {
	store := storage.NewTypedStore(storage.NewMemoryClient())
	authorizer := NewMemoryAuthorizer(store, []string{"support", "auditor"})

	identity := auth.Identity{Subject: "admin", Tenant: "default", Roles: []string{"support"}}
	if err := authorizer.Authorize(context.Background(), identity, "ask", "query"); err != nil {
		t.Fatalf("expected the legacy embedded-role path to still authorize, got: %v", err)
	}
}
