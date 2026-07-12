package controllers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/saraganabavank/sentinel/internal/cache"
	"github.com/saraganabavank/sentinel/internal/llm"
	"github.com/saraganabavank/sentinel/internal/resource"
	"github.com/saraganabavank/sentinel/internal/storage"
)

// anthropicStubServer answers both the health-check probe (any status <300
// that isn't 401/403/5xx counts as healthy — see healthCheck/
// anthropicHealthCheck) and a real Generate call with Anthropic's native
// response shape, so one server exercises both Reconcile's health check and
// the cached provider's actual usability.
func anthropicStubServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "sk-ant-real-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"content": []map[string]any{{"type": "text", "text": "ok"}},
		})
	}))
}

func TestProviderControllerReconcilesAnthropicProvider(t *testing.T) {
	server := anthropicStubServer(t)
	defer server.Close()

	store := storage.NewTypedStore(storage.NewMemoryClient())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := store.PutSecret(ctx, &resource.Secret{
		Metadata: resource.ObjectMeta{Name: "anthropic-secret"},
		Spec:     resource.SecretSpec{Data: map[string]string{"apiKey": "sk-ant-real-key"}},
	}); err != nil {
		t.Fatalf("put secret: %v", err)
	}
	if err := store.PutLLMProvider(ctx, &resource.LLMProvider{
		Metadata: resource.ObjectMeta{Name: "claude-prod"},
		Spec: resource.LLMProviderSpec{
			Provider:  "anthropic",
			Model:     "claude-3-5-sonnet-20241022",
			Endpoint:  server.URL,
			SecretRef: "anthropic-secret",
		},
	}); err != nil {
		t.Fatalf("put provider: %v", err)
	}

	providerCache := cache.NewProviderCache()
	controller := NewProviderController(store, providerCache, nil)

	runCtx, runCancel := context.WithCancel(context.Background())
	defer runCancel()
	go controller.Run(runCtx)

	waitFor(t, func() bool {
		stored, err := store.GetLLMProvider(context.Background(), "claude-prod")
		return err == nil && stored.Status.Phase == resource.PhaseReady
	})

	entry, ok := providerCache.Get("claude-prod")
	if !ok {
		t.Fatal("expected claude-prod in the provider cache")
	}

	// Every Provider kind now wraps the same unexported langchainAdapter
	// type (see internal/llm/langchain_adapter.go), so there's no concrete
	// Go type left to assert on from outside the package — dispatch
	// correctness per Kind is covered by llm.TestNewProviderDispatchesByKind
	// instead. What matters here is that the cached provider is the real
	// thing Generate would use — confirm it actually works end to end
	// against the stub server.
	resp, err := entry.Provider.Generate(context.Background(), &llm.GenerateRequest{SystemPrompt: "sys", UserPrompt: "user"})
	if err != nil {
		t.Fatalf("Generate via cached provider: %v", err)
	}
	if resp.Text != "ok" {
		t.Fatalf("expected the stub server's real reply, got %q", resp.Text)
	}
}

func TestProviderControllerReconcileWrongAnthropicKeyStaysUnready(t *testing.T) {
	server := anthropicStubServer(t)
	defer server.Close()

	store := storage.NewTypedStore(storage.NewMemoryClient())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := store.PutSecret(ctx, &resource.Secret{
		Metadata: resource.ObjectMeta{Name: "bad-secret"},
		Spec:     resource.SecretSpec{Data: map[string]string{"apiKey": "wrong-key"}},
	}); err != nil {
		t.Fatalf("put secret: %v", err)
	}
	if err := store.PutLLMProvider(ctx, &resource.LLMProvider{
		Metadata: resource.ObjectMeta{Name: "claude-bad"},
		Spec: resource.LLMProviderSpec{
			Provider:  "anthropic",
			Endpoint:  server.URL,
			SecretRef: "bad-secret",
		},
	}); err != nil {
		t.Fatalf("put provider: %v", err)
	}

	providerCache := cache.NewProviderCache()
	controller := NewProviderController(store, providerCache, nil)

	runCtx, runCancel := context.WithCancel(context.Background())
	defer runCancel()
	go controller.Run(runCtx)

	waitFor(t, func() bool {
		stored, err := store.GetLLMProvider(context.Background(), "claude-bad")
		return err == nil && stored.Status.Phase == resource.PhaseAuthenticationFailed
	})

	if _, ok := providerCache.Get("claude-bad"); ok {
		t.Fatal("expected no cache entry for a provider that failed its health check")
	}
}

func TestProviderControllerReconcilesBedrockProviderWithStaticCredentials(t *testing.T) {
	store := storage.NewTypedStore(storage.NewMemoryClient())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := store.PutSecret(ctx, &resource.Secret{
		Metadata: resource.ObjectMeta{Name: "aws-secret"},
		Spec: resource.SecretSpec{Data: map[string]string{
			"awsAccessKeyId":     "AKIATEST",
			"awsSecretAccessKey": "test-secret-key",
		}},
	}); err != nil {
		t.Fatalf("put secret: %v", err)
	}
	if err := store.PutLLMProvider(ctx, &resource.LLMProvider{
		Metadata: resource.ObjectMeta{Name: "bedrock-claude"},
		Spec: resource.LLMProviderSpec{
			Provider:  "bedrock",
			Model:     "anthropic.claude-3-sonnet-20240229-v1:0",
			Endpoint:  "https://bedrock-runtime.us-east-1.amazonaws.com/model/anthropic.claude-3-sonnet-20240229-v1:0/invoke",
			Region:    "us-east-1",
			SecretRef: "aws-secret",
		},
	}); err != nil {
		t.Fatalf("put provider: %v", err)
	}

	providerCache := cache.NewProviderCache()
	controller := NewProviderController(store, providerCache, nil)

	runCtx, runCancel := context.WithCancel(context.Background())
	defer runCancel()
	go controller.Run(runCtx)

	// bedrockHealthCheck only verifies credential resolution (no signed
	// network round trip -- see its doc comment), so a static access
	// key/secret pair should reach Ready without a stub server at all.
	waitFor(t, func() bool {
		stored, err := store.GetLLMProvider(context.Background(), "bedrock-claude")
		return err == nil && stored.Status.Phase == resource.PhaseReady
	})

	entry, ok := providerCache.Get("bedrock-claude")
	if !ok {
		t.Fatal("expected bedrock-claude in the provider cache")
	}
	// See TestProviderControllerReconcilesAnthropicProvider's comment: no
	// concrete Go type left to assert dispatch through from this package.
	if entry.Provider.Name() != "bedrock-claude" {
		t.Fatalf("expected the cached provider's Name() to be bedrock-claude, got %q", entry.Provider.Name())
	}
}
