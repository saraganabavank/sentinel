// Package cache holds the in-memory runtime caches that controllers populate as
// they reconcile etcd state. The data plane (planner, tool executor, prompt
// builder) reads from these caches instead of talking to etcd directly, so a
// resource only becomes usable once its controller has marked it Ready.
package cache

import (
	"net/http"
	"sync"
	"time"

	"github.com/example/sentinel/internal/llm"
	"github.com/example/sentinel/internal/resource"
)

type ProviderEntry struct {
	Spec      resource.LLMProviderSpec
	Client    *http.Client
	Provider  llm.LLMProvider
	Healthy   bool
	Latency   time.Duration
	CheckedAt time.Time
}

type ProviderCache struct {
	mu      sync.RWMutex
	entries map[string]*ProviderEntry
}

func NewProviderCache() *ProviderCache {
	return &ProviderCache{entries: make(map[string]*ProviderEntry)}
}

func (c *ProviderCache) Set(name string, entry *ProviderEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[name] = entry
}

func (c *ProviderCache) Get(name string) (*ProviderEntry, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry, ok := c.entries[name]
	return entry, ok
}

func (c *ProviderCache) Delete(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, name)
}

func (c *ProviderCache) List() map[string]*ProviderEntry {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make(map[string]*ProviderEntry, len(c.entries))
	for k, v := range c.entries {
		out[k] = v
	}
	return out
}

type DatasourceEntry struct {
	Spec        resource.DataSourceSpec
	Healthy     bool
	ConnectedAt time.Time
}

type DatasourceCache struct {
	mu      sync.RWMutex
	entries map[string]*DatasourceEntry
}

func NewDatasourceCache() *DatasourceCache {
	return &DatasourceCache{entries: make(map[string]*DatasourceEntry)}
}

func (c *DatasourceCache) Set(name string, entry *DatasourceEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[name] = entry
}

func (c *DatasourceCache) Get(name string) (*DatasourceEntry, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry, ok := c.entries[name]
	return entry, ok
}

func (c *DatasourceCache) Delete(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, name)
}

func (c *DatasourceCache) List() map[string]*DatasourceEntry {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make(map[string]*DatasourceEntry, len(c.entries))
	for k, v := range c.entries {
		out[k] = v
	}
	return out
}

type ToolEntry struct {
	Spec       resource.ToolSpec
	Registered bool
}

type ToolCache struct {
	mu      sync.RWMutex
	entries map[string]*ToolEntry
}

func NewToolCache() *ToolCache {
	return &ToolCache{entries: make(map[string]*ToolEntry)}
}

func (c *ToolCache) Set(name string, entry *ToolEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[name] = entry
}

func (c *ToolCache) Get(name string) (*ToolEntry, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry, ok := c.entries[name]
	return entry, ok
}

func (c *ToolCache) Delete(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, name)
}

func (c *ToolCache) List() map[string]*ToolEntry {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make(map[string]*ToolEntry, len(c.entries))
	for k, v := range c.entries {
		out[k] = v
	}
	return out
}
