package policy

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

type Rule struct {
	Name   string
	Effect string
}

type Decision struct {
	Allowed bool
	Reason  string
}

// Engine.Evaluate takes a datasource because tool permissions are scoped
// per-datasource, not global: two different MCP servers can expose tools
// with the same name, so "is tool X allowed" is only meaningful together
// with "on which datasource." datasource is ignored for the coarse
// admission-time gate (tool == "" / "ask" / "query"), which runs before a
// datasource is even known — real per-tool enforcement happens later, once
// the planner has picked both a datasource and a tool.
type Engine interface {
	Evaluate(ctx context.Context, role string, datasource string, tool string, params map[string]any) (*Decision, error)
}

// DataSourceAccess mirrors resource.DataSourceAccess: the policy package
// stays resource-agnostic (PolicyController is the only place that
// translates between the two), the same separation already used for
// PolicyDocument vs resource.Policy.
type DataSourceAccess struct {
	Name         string
	AllowedTools []string
	DeniedTools  []string
}

type PolicyDocument struct {
	Role               string
	AllowedDataSources []DataSourceAccess
}

type MemoryEngine struct {
	mu       sync.RWMutex
	policies map[string]PolicyDocument
}

func NewMemoryEngine(docs []PolicyDocument) *MemoryEngine {
	policies := make(map[string]PolicyDocument, len(docs))
	for _, doc := range docs {
		policies[strings.ToLower(doc.Role)] = normalizeDoc(doc)
	}
	return &MemoryEngine{policies: policies}
}

func (e *MemoryEngine) Evaluate(ctx context.Context, role string, datasource string, tool string, params map[string]any) (*Decision, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	role = strings.ToLower(strings.TrimSpace(role))
	datasource = strings.TrimSpace(datasource)
	tool = strings.TrimSpace(tool)
	if role == "" {
		return nil, errors.New("role is required")
	}
	e.mu.RLock()
	doc, ok := e.policies[role]
	e.mu.RUnlock()
	if !ok {
		return &Decision{Allowed: false, Reason: fmt.Sprintf("role %q has no policy", role)}, nil
	}
	if role == "auditor" {
		return &Decision{Allowed: true, Reason: "auditor role bypass"}, nil
	}
	// admin is a full-access bypass, the same shape as auditor's above --
	// still requires a Policy resource with role: admin to exist (the `ok`
	// check above already gates that), so it's revocable/auditable like any
	// other role: delete the PolicyBinding pointing at it (or the Policy
	// itself) and this bypass stops applying, same live-lookup guarantee as
	// every other role (see rbac.MemoryAuthorizer). This is the only
	// practical way to grant "every datasource, every tool" here --
	// AllowedDataSources matches by exact datasource name (see the loop
	// below), so no static Policy document can enumerate datasources that
	// don't exist yet.
	if role == "admin" {
		return &Decision{Allowed: true, Reason: "admin role bypass"}, nil
	}
	if tool == "" || strings.EqualFold(tool, "ask") || strings.EqualFold(tool, "query") {
		return &Decision{Allowed: true, Reason: "admission allowed"}, nil
	}
	// datasource == "" happens when a caller hasn't been updated to tag its
	// tool calls with a datasource yet (e.g. a native, non-MCP tool): fall
	// back to checking every datasource this role has access to, so that
	// path keeps working exactly as the old global-permission model did.
	candidates := doc.AllowedDataSources
	if datasource != "" {
		candidates = nil
		for _, access := range doc.AllowedDataSources {
			if strings.EqualFold(access.Name, datasource) {
				candidates = []DataSourceAccess{access}
				break
			}
		}
		if len(candidates) == 0 {
			return &Decision{Allowed: false, Reason: fmt.Sprintf("datasource %q is not permitted for role %q", datasource, role)}, nil
		}
	}
	for _, access := range candidates {
		if contains(access.DeniedTools, tool) {
			continue
		}
		if len(access.AllowedTools) == 0 || contains(access.AllowedTools, tool) {
			_ = params
			return &Decision{Allowed: true, Reason: "allowed"}, nil
		}
	}
	return &Decision{Allowed: false, Reason: fmt.Sprintf("tool %q is not allowed for role %q", tool, role)}, nil
}

// Reload atomically replaces the policy set, letting PolicyController push
// etcd changes into the running engine without a process restart.
func (e *MemoryEngine) Reload(docs []PolicyDocument) {
	policies := make(map[string]PolicyDocument, len(docs))
	for _, doc := range docs {
		policies[strings.ToLower(doc.Role)] = normalizeDoc(doc)
	}
	e.mu.Lock()
	e.policies = policies
	e.mu.Unlock()
}

func (e *MemoryEngine) Roles() []string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	roles := make([]string, 0, len(e.policies))
	for role := range e.policies {
		roles = append(roles, role)
	}
	sort.Strings(roles)
	return roles
}

// Document returns the live PolicyDocument for a role, e.g. for the planner
// to discover which MCP tools a role's policy allows without a separate
// etcd read on the request path.
func (e *MemoryEngine) Document(role string) (PolicyDocument, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	doc, ok := e.policies[strings.ToLower(strings.TrimSpace(role))]
	return doc, ok
}

func normalizeDoc(doc PolicyDocument) PolicyDocument {
	doc.Role = strings.ToLower(strings.TrimSpace(doc.Role))
	for i := range doc.AllowedDataSources {
		doc.AllowedDataSources[i].Name = strings.TrimSpace(doc.AllowedDataSources[i].Name)
		for j := range doc.AllowedDataSources[i].AllowedTools {
			doc.AllowedDataSources[i].AllowedTools[j] = strings.TrimSpace(doc.AllowedDataSources[i].AllowedTools[j])
		}
		for j := range doc.AllowedDataSources[i].DeniedTools {
			doc.AllowedDataSources[i].DeniedTools[j] = strings.TrimSpace(doc.AllowedDataSources[i].DeniedTools[j])
		}
	}
	return doc
}

func contains(values []string, target string) bool {
	target = strings.TrimSpace(target)
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), target) {
			return true
		}
	}
	return false
}
