package controllers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/saraganabavank/sentinel/internal/mcp"
	"github.com/saraganabavank/sentinel/internal/resource"
	"github.com/saraganabavank/sentinel/internal/storage"
)

func TestDatasourceControllerConnectsMCPServerAndDiscoversTools(t *testing.T) {
	var authMu sync.Mutex
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authMu.Lock()
		gotAuth = r.Header.Get("Authorization")
		authMu.Unlock()
		var req struct {
			ID     string `json:"id"`
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		var result any
		switch req.Method {
		case "tools/list":
			result = map[string]any{"tools": []map[string]any{
				{"name": "search_transactions", "description": "search", "inputSchema": map[string]any{"properties": map[string]any{}, "required": []string{}}},
				{"name": "get_customer_profile", "description": "profile", "inputSchema": map[string]any{"properties": map[string]any{}, "required": []string{}}},
			}}
		default:
			result = map[string]any{}
		}
		resultRaw, _ := json.Marshal(result)
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": json.RawMessage(resultRaw)})
	}))
	defer server.Close()

	memClient := storage.NewMemoryClient()
	store := storage.NewTypedStore(memClient)
	ctx := context.Background()

	if err := store.PutSecret(ctx, &resource.Secret{
		Metadata: resource.ObjectMeta{Name: "banka-mcp-secret"},
		Spec:     resource.SecretSpec{AuthType: resource.SecretAuthTypeJWT, Token: "test-mcp-token"},
	}); err != nil {
		t.Fatalf("put secret: %v", err)
	}
	if err := store.PutDataSource(ctx, &resource.DataSource{
		Metadata: resource.ObjectMeta{Name: "bankA-payment-mcp"},
		Spec: resource.DataSourceSpec{
			Type:      "mcp",
			Transport: resource.DataSourceTransportHTTP,
			Endpoint:  server.URL,
			SecretRef: "banka-mcp-secret",
		},
	}); err != nil {
		t.Fatalf("put datasource: %v", err)
	}

	registry := mcp.NewRegistry()
	controller := NewDatasourceController(store, nil, registry, nil)

	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go controller.Run(runCtx)

	waitFor(t, func() bool {
		entry, ok := registry.Get("bankA-payment-mcp")
		return ok && entry.Status == mcp.StatusReady && len(entry.Tools) == 2
	})

	authMu.Lock()
	auth := gotAuth
	authMu.Unlock()
	if auth != "Bearer test-mcp-token" {
		t.Fatalf("expected resolved secret token in Authorization header, got %q", auth)
	}

	entry, _ := registry.Get("bankA-payment-mcp")
	toolNames := map[string]bool{}
	for _, tool := range entry.Tools {
		toolNames[tool.Name] = true
	}
	if !toolNames["search_transactions"] || !toolNames["get_customer_profile"] {
		t.Fatalf("expected both discovered tools present, got %#v", entry.Tools)
	}

	waitFor(t, func() bool {
		stored, err := store.GetDataSource(context.Background(), "bankA-payment-mcp")
		return err == nil && stored.Status.Phase == resource.PhaseReady && len(stored.Spec.Tools) == 2
	})

	stored, err := store.GetDataSource(context.Background(), "bankA-payment-mcp")
	if err != nil {
		t.Fatalf("get datasource: %v", err)
	}
	if len(stored.Spec.Tools) != 2 {
		t.Fatalf("expected Spec.Tools populated by the controller, got %#v", stored.Spec.Tools)
	}
}

func TestDatasourceControllerMCPMissingSecretIsAuthenticationFailed(t *testing.T) {
	memClient := storage.NewMemoryClient()
	store := storage.NewTypedStore(memClient)
	ctx := context.Background()

	if err := store.PutDataSource(ctx, &resource.DataSource{
		Metadata: resource.ObjectMeta{Name: "bankB-payment-mcp"},
		Spec: resource.DataSourceSpec{
			Type:      "mcp",
			Transport: resource.DataSourceTransportHTTP,
			Endpoint:  "http://127.0.0.1:1",
			SecretRef: "does-not-exist",
		},
	}); err != nil {
		t.Fatalf("put datasource: %v", err)
	}

	registry := mcp.NewRegistry()
	controller := NewDatasourceController(store, nil, registry, nil)

	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go controller.Run(runCtx)

	deadline := time.After(3 * time.Second)
	for {
		stored, err := store.GetDataSource(context.Background(), "bankB-payment-mcp")
		if err == nil && stored.Status.Phase == resource.PhaseAuthenticationFailed {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for AuthenticationFailed phase, last phase: %v", stored.Status.Phase)
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
	if _, ok := registry.Get("bankB-payment-mcp"); ok {
		t.Fatal("expected no registry entry for a datasource whose secret can't be resolved")
	}
}
