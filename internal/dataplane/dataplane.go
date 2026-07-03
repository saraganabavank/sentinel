package dataplane

import "context"

type PromptRequest struct {
	Tenant  string
	User    string
	Role    string
	Input   string
	Context map[string]any
}

type PromptResponse struct {
	Prompt   string
	Masked   bool
	Metadata map[string]any
}

// DataSource is which datasource/MCP server Tool came from — set by the
// Planner once it starts routing to MCP-backed tools (Part 6); empty for
// today's still-native tools, which the permission engine treats as "check
// every datasource this role can reach" for backward compatibility.
type Plan struct {
	Tool       string
	Params     map[string]any
	DataSource string
}

type PromptBuilder interface {
	Build(ctx context.Context, req *PromptRequest) (*PromptResponse, error)
}

// Planner both plans a tool call (Plan, scoped to the tools a role's policy
// allows across native + MCP-backed datasources) and answers a query
// directly with no tool at all (Generate, for knowledge/hybrid queries) —
// both go through the same provider-selection-by-name mechanism.
type Planner interface {
	Plan(ctx context.Context, req *PromptResponse, role string, providerName string) (*Plan, error)
	Generate(ctx context.Context, providerName string, systemPrompt string, userPrompt string) (string, error)
}

type PermissionEngine interface {
	Allow(ctx context.Context, role string, datasource string, tool string, params map[string]any) error
}

// ExecuteRequest carries everything an Executor needs to route and
// authenticate a tool call: DataSource selects MCP vs. native routing (see
// RegistryExecutor), Tenant/User/RequestID are threaded into MCP's
// _sentinel call metadata.
type ExecuteRequest struct {
	Tenant     string
	User       string
	RequestID  string
	DataSource string
	Tool       string
	Params     map[string]any
}

type Executor interface {
	Execute(ctx context.Context, req ExecuteRequest) ([]byte, error)
}

type RuntimeCache interface {
	RegisterProvider(name string) error
	RegisterDatasource(name string) error
	RegisterTool(name string) error
	Invalidate(name string) error
}
