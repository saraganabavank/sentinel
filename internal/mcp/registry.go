package mcp

import (
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/saraganabavank/sentinel/internal/resource"
)

const (
	StatusPending    = "pending"
	StatusConnecting = "connecting"
	StatusReady      = "ready"
	StatusError      = "error"
)

// MCPRegistryEntry is one connected (or connecting, or failed) MCP server,
// keyed by DataSource name.
type MCPRegistryEntry struct {
	Name        string
	Client      MCPClient
	Tools       []MCPTool
	Status      string
	LastError   string
	ConnectedAt time.Time
}

// MCPRegistry is read on every request (GetToolsForRole) and written only by
// DatasourceController on reconcile — reads must stay fast under concurrent
// load, writes are comparatively rare, hence RWMutex.
type MCPRegistry interface {
	Register(name string, entry MCPRegistryEntry) error
	Get(name string) (*MCPRegistryEntry, bool)
	Remove(name string) error
	List() []MCPRegistryEntry
	GetToolsForRole(role string, policy resource.PolicySpec) []MCPTool
}

type mcpRegistry struct {
	mu      sync.RWMutex
	entries map[string]*MCPRegistryEntry
}

func NewRegistry() MCPRegistry {
	return &mcpRegistry{entries: make(map[string]*MCPRegistryEntry)}
}

func (r *mcpRegistry) Register(name string, entry MCPRegistryEntry) error {
	if name == "" {
		return errors.New("name is required")
	}
	entry.Name = name
	r.mu.Lock()
	r.entries[name] = &entry
	r.mu.Unlock()
	return nil
}

func (r *mcpRegistry) Get(name string) (*MCPRegistryEntry, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	entry, ok := r.entries[name]
	return entry, ok
}

func (r *mcpRegistry) Remove(name string) error {
	r.mu.Lock()
	delete(r.entries, name)
	r.mu.Unlock()
	return nil
}

func (r *mcpRegistry) List() []MCPRegistryEntry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]MCPRegistryEntry, 0, len(r.entries))
	for _, entry := range r.entries {
		out = append(out, *entry)
	}
	return out
}

// GetToolsForRole tags every returned tool with the datasource it came from
// (tool.DataSource), which is how the Planner knows which MCP server to
// route a call to even when two datasources expose a same-named tool.
//
// role == "admin" is a full-access bypass, same as policy.Evaluate's own
// "admin role bypass": every ready datasource's every tool is offered,
// regardless of policy.AllowedDataSources' contents. Without this, an
// admin Policy would need an AllowedDataSources entry enumerating every
// datasource by exact name (this function has no wildcard datasource-name
// matching, unlike policy.Evaluate's empty-AllowedTools-means-all-tools
// convention for a single named datasource) -- impossible to keep correct
// as datasources come and go, since a static Policy resource can't
// enumerate ones that don't exist yet.
func (r *mcpRegistry) GetToolsForRole(role string, policy resource.PolicySpec) []MCPTool {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if strings.EqualFold(role, "admin") {
		var result []MCPTool
		for _, entry := range r.entries {
			if entry.Status != StatusReady {
				continue
			}
			for _, tool := range entry.Tools {
				tagged := tool
				tagged.DataSource = entry.Name
				result = append(result, tagged)
			}
		}
		return result
	}

	var result []MCPTool
	for _, access := range policy.AllowedDataSources {
		entry, ok := r.entries[access.Name]
		if !ok {
			continue
		}
		if entry.Status != StatusReady {
			continue
		}
		for _, tool := range entry.Tools {
			allowed := containsStr(access.AllowedTools, tool.Name)
			denied := containsStr(access.DeniedTools, tool.Name)
			if allowed && !denied {
				tagged := tool
				tagged.DataSource = access.Name
				result = append(result, tagged)
			}
		}
	}
	return result
}

var _ MCPRegistry = (*mcpRegistry)(nil)
