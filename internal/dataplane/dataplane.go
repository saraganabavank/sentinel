package dataplane

import (
	"context"

	"github.com/saraganabavank/sentinel/internal/tokenizer"
	"github.com/saraganabavank/sentinel/internal/vault"
)

// EntityExtractor tokenizes sensitive entities out of a query before it
// ever reaches the Planner's LLM call. Satisfied by *tokenizer.Extractor;
// Service treats a nil EntityExtractor as "tokenization not configured" and
// skips it entirely, so wiring one up is opt-in and behavior is unchanged
// for any caller that doesn't.
type EntityExtractor interface {
	Extract(ctx context.Context, v *vault.Vault, query string) (tokenizer.Result, error)
}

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
// _sentinel call metadata, and Role is used by SentinelMCPServer to mask
// the raw result by role immediately after the call returns.
type ExecuteRequest struct {
	Tenant     string
	User       string
	RequestID  string
	Role       string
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
