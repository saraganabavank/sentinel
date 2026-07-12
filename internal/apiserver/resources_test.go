package apiserver

import (
	"context"
	"strings"
	"testing"

	"github.com/saraganabavank/sentinel/internal/resource"
	"github.com/saraganabavank/sentinel/internal/storage"
)

func findEndpoint(t *testing.T, endpoints []resourceEndpoint, plural string) resourceEndpoint {
	t.Helper()
	for _, e := range endpoints {
		if e.plural == plural {
			return e
		}
	}
	t.Fatalf("no resourceEndpoint registered for plural %q", plural)
	return resourceEndpoint{}
}

func TestPolicyBindingApplyRejectsMissingReferences(t *testing.T) {
	store := storage.NewTypedStore(storage.NewMemoryClient())
	ctx := context.Background()
	endpoint := findEndpoint(t, newResourceEndpoints(store), "policybindings")

	yaml := []byte(`
apiVersion: sentinel.io/v1
kind: PolicyBinding
metadata:
  name: bot-support
spec:
  serviceAccount: bot
  policy: support-policy
`)

	if _, err := endpoint.apply(ctx, yaml); err == nil {
		t.Fatal("expected an error applying a PolicyBinding whose ServiceAccount and Policy don't exist yet")
	} else if !strings.Contains(err.Error(), `serviceAccount "bot"`) {
		t.Fatalf("expected the error to name the missing serviceAccount, got: %v", err)
	}

	if err := store.PutServiceAccount(ctx, &resource.ServiceAccount{Metadata: resource.ObjectMeta{Name: "bot"}}); err != nil {
		t.Fatalf("seed serviceaccount: %v", err)
	}
	if _, err := endpoint.apply(ctx, yaml); err == nil {
		t.Fatal("expected an error applying a PolicyBinding whose Policy still doesn't exist")
	} else if !strings.Contains(err.Error(), `policy "support-policy"`) {
		t.Fatalf("expected the error to name the missing policy, got: %v", err)
	}

	if err := store.PutPolicy(ctx, &resource.Policy{Metadata: resource.ObjectMeta{Name: "support-policy"}, Spec: resource.PolicySpec{Role: "support"}}); err != nil {
		t.Fatalf("seed policy: %v", err)
	}
	applied, err := endpoint.apply(ctx, yaml)
	if err != nil {
		t.Fatalf("expected apply to succeed once both references exist, got: %v", err)
	}
	binding, ok := applied.(*resource.PolicyBinding)
	if !ok {
		t.Fatalf("expected *resource.PolicyBinding, got %T", applied)
	}
	if binding.Spec.ServiceAccount != "bot" || binding.Spec.Policy != "support-policy" {
		t.Fatalf("unexpected spec: %+v", binding.Spec)
	}
}
