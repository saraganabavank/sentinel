package controllers

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/example/sentinel/internal/cache"
	"github.com/example/sentinel/internal/policy"
	"github.com/example/sentinel/internal/rbac"
	"github.com/example/sentinel/internal/resource"
	"github.com/example/sentinel/internal/storage"
)

func TestManagerReconcilesProviderDatasourceAndTool(t *testing.T) {
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer providerServer.Close()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()

	memClient := storage.NewMemoryClient()
	store := storage.NewTypedStore(memClient)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := store.PutLLMProvider(ctx, &resource.LLMProvider{
		Metadata: resource.ObjectMeta{Name: "openai-prod"},
		Spec:     resource.LLMProviderSpec{Provider: "openai", Model: "gpt-4o", Endpoint: providerServer.URL},
	}); err != nil {
		t.Fatalf("put provider: %v", err)
	}
	if err := store.PutDataSource(ctx, &resource.DataSource{
		Metadata: resource.ObjectMeta{Name: "payment-db"},
		Spec:     resource.DataSourceSpec{Type: "postgres", Host: listener.Addr().String(), Database: "payments"},
	}); err != nil {
		t.Fatalf("put datasource: %v", err)
	}
	if err := store.PutTool(ctx, &resource.Tool{
		Metadata: resource.ObjectMeta{Name: "SearchTransactions"},
		Spec:     resource.ToolSpec{Datasource: "payment-db", Permission: "transaction.read"},
	}); err != nil {
		t.Fatalf("put tool: %v", err)
	}
	if err := store.PutPolicy(ctx, &resource.Policy{
		Metadata: resource.ObjectMeta{Name: "support-policy"},
		Spec: resource.PolicySpec{Role: "support", AllowedDataSources: []resource.DataSourceAccess{
			{Name: "payment-db", AllowedTools: []string{"SearchTransactions"}},
		}},
	}); err != nil {
		t.Fatalf("put policy: %v", err)
	}

	providerCache := cache.NewProviderCache()
	datasourceCache := cache.NewDatasourceCache()
	toolCache := cache.NewToolCache()
	policyEngine := policy.NewMemoryEngine(nil)
	authorizer := rbac.NewMemoryAuthorizer(nil)

	manager := NewManager(ManagerOptions{
		Store:           store,
		ProviderCache:   providerCache,
		DatasourceCache: datasourceCache,
		ToolCache:       toolCache,
		PolicyEngine:    policyEngine,
		Authorizer:      authorizer,
	})

	runCtx, runCancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() { runDone <- manager.Run(runCtx) }()

	deadline := time.After(3 * time.Second)
	for {
		_, providerOK := providerCache.Get("openai-prod")
		_, datasourceOK := datasourceCache.Get("payment-db")
		toolEntry, toolOK := toolCache.Get("SearchTransactions")
		decision, decErr := policyEngine.Evaluate(context.Background(), "support", "payment-db", "SearchTransactions", nil)
		policyOK := decErr == nil && decision.Allowed
		if providerOK && datasourceOK && toolOK && toolEntry.Registered && policyOK {
			break
		}
		select {
		case <-deadline:
			runCancel()
			<-runDone
			t.Fatalf("timed out waiting for reconciliation: provider=%v datasource=%v tool=%v policy=%v", providerOK, datasourceOK, toolOK, policyOK)
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}

	providerEntry, _ := providerCache.Get("openai-prod")
	if !providerEntry.Healthy {
		t.Fatal("expected provider cache entry to be healthy")
	}
	datasourceEntry, _ := datasourceCache.Get("payment-db")
	if !datasourceEntry.Healthy {
		t.Fatal("expected datasource cache entry to be healthy")
	}

	storedProvider, err := store.GetLLMProvider(context.Background(), "openai-prod")
	if err != nil {
		t.Fatalf("get provider: %v", err)
	}
	if storedProvider.Status.Phase != resource.PhaseReady {
		t.Fatalf("expected provider phase Ready, got %s", storedProvider.Status.Phase)
	}

	deniedDecision, err := policyEngine.Evaluate(context.Background(), "support", "payment-db", "RefundPayment", nil)
	if err != nil {
		t.Fatalf("evaluate denied tool: %v", err)
	}
	if deniedDecision.Allowed {
		t.Fatal("expected RefundPayment to be denied for support role under support-policy")
	}

	runCancel()
	select {
	case err := <-runDone:
		if err != nil {
			t.Fatalf("manager.Run returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("manager.Run did not shut down after context cancellation")
	}
}

func TestSecretControllerNotifiesDependentsOnRotation(t *testing.T) {
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer providerServer.Close()

	memClient := storage.NewMemoryClient()
	store := storage.NewTypedStore(memClient)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// The secret must exist before the provider can become healthy: a
	// provider referencing a missing secretRef is correctly left
	// unauthenticated rather than silently marked ready.
	if err := store.PutSecret(ctx, &resource.Secret{
		Metadata: resource.ObjectMeta{Name: "openai-secret"},
		Spec:     resource.SecretSpec{Data: map[string]string{"apiKey": "sk-initial"}},
	}); err != nil {
		t.Fatalf("put secret: %v", err)
	}
	if err := store.PutLLMProvider(ctx, &resource.LLMProvider{
		Metadata: resource.ObjectMeta{Name: "openai-prod"},
		Spec:     resource.LLMProviderSpec{Provider: "openai", Endpoint: providerServer.URL, SecretRef: "openai-secret"},
	}); err != nil {
		t.Fatalf("put provider: %v", err)
	}

	providerCache := cache.NewProviderCache()
	provider := NewProviderController(store, providerCache, nil)

	runCtx, runCancel := context.WithCancel(context.Background())
	defer runCancel()
	go provider.Run(runCtx)

	waitFor(t, func() bool {
		entry, ok := providerCache.Get("openai-prod")
		return ok && entry.Healthy
	})

	secret := NewSecretController(store, provider, nil, nil)
	secretCtx, secretCancel := context.WithCancel(context.Background())
	defer secretCancel()
	go secret.Run(secretCtx)

	if err := store.PutSecret(context.Background(), &resource.Secret{
		Metadata: resource.ObjectMeta{Name: "openai-secret"},
		Spec:     resource.SecretSpec{Data: map[string]string{"apiKey": "sk-rotated"}},
	}); err != nil {
		t.Fatalf("put secret: %v", err)
	}

	waitFor(t, func() bool {
		stored, err := store.GetSecret(context.Background(), "openai-secret")
		return err == nil && stored.Status.Phase == resource.PhaseReady
	})
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		if condition() {
			return
		}
		select {
		case <-deadline:
			t.Fatal("condition not met before deadline")
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
}
