package mcp

import (
	"testing"

	"github.com/saraganabavank/sentinel/internal/resource"
)

func TestRegistryRegisterGetRemove(t *testing.T) {
	reg := NewRegistry()
	if err := reg.Register("bankA-payment-mcp", MCPRegistryEntry{Status: StatusReady}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	entry, ok := reg.Get("bankA-payment-mcp")
	if !ok {
		t.Fatal("expected entry to be found")
	}
	if entry.Name != "bankA-payment-mcp" {
		t.Fatalf("expected Register to set Name, got %q", entry.Name)
	}
	if err := reg.Remove("bankA-payment-mcp"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, ok := reg.Get("bankA-payment-mcp"); ok {
		t.Fatal("expected entry to be gone after Remove")
	}
}

func TestRegistryGetToolsForRoleScopesPerDatasourceAndTagsIt(t *testing.T) {
	reg := NewRegistry()
	_ = reg.Register("bankA-payment-mcp", MCPRegistryEntry{
		Status: StatusReady,
		Tools: []MCPTool{
			{Name: "search_transactions"},
			{Name: "refund_payment"},
		},
	})
	_ = reg.Register("bankB-payment-mcp", MCPRegistryEntry{
		Status: StatusReady,
		Tools: []MCPTool{
			{Name: "search_transactions"}, // same tool name, different datasource
		},
	})

	policy := resource.PolicySpec{
		Role: "support",
		AllowedDataSources: []resource.DataSourceAccess{
			{Name: "bankA-payment-mcp", AllowedTools: []string{"search_transactions"}, DeniedTools: []string{"refund_payment"}},
		},
	}

	tools := reg.GetToolsForRole("support", policy)
	if len(tools) != 1 {
		t.Fatalf("expected exactly 1 tool (bankB not in policy, refund_payment denied), got %d: %#v", len(tools), tools)
	}
	if tools[0].Name != "search_transactions" || tools[0].DataSource != "bankA-payment-mcp" {
		t.Fatalf("expected search_transactions tagged with bankA-payment-mcp, got %#v", tools[0])
	}
}

func TestRegistryGetToolsForRoleSkipsNotReadyDatasource(t *testing.T) {
	reg := NewRegistry()
	_ = reg.Register("bankA-payment-mcp", MCPRegistryEntry{
		Status: StatusConnecting,
		Tools:  []MCPTool{{Name: "search_transactions"}},
	})
	policy := resource.PolicySpec{
		AllowedDataSources: []resource.DataSourceAccess{
			{Name: "bankA-payment-mcp", AllowedTools: []string{"search_transactions"}},
		},
	}
	tools := reg.GetToolsForRole("support", policy)
	if len(tools) != 0 {
		t.Fatalf("expected no tools while datasource is not ready, got %#v", tools)
	}
}

func TestRegistryGetToolsForRoleUnregisteredDatasourceIsSkipped(t *testing.T) {
	reg := NewRegistry()
	policy := resource.PolicySpec{
		AllowedDataSources: []resource.DataSourceAccess{
			{Name: "not-registered-yet", AllowedTools: []string{"anything"}},
		},
	}
	tools := reg.GetToolsForRole("support", policy)
	if len(tools) != 0 {
		t.Fatalf("expected no tools for an unregistered datasource, got %#v", tools)
	}
}
