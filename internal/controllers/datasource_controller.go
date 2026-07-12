package controllers

import (
	"context"
	"fmt"
	"net"
	"time"

	"go.uber.org/zap"

	"github.com/saraganabavank/sentinel/internal/cache"
	"github.com/saraganabavank/sentinel/internal/informer"
	"github.com/saraganabavank/sentinel/internal/mcp"
	"github.com/saraganabavank/sentinel/internal/resource"
	"github.com/saraganabavank/sentinel/internal/storage"
	"github.com/saraganabavank/sentinel/internal/workqueue"
)

const dataSourceTypeMCP = "mcp"

// DatasourceController watches /sentinel/datasources/. For Type "mcp" it
// connects a real MCP client (resolving credentials via SecretRef,
// dispatching by Transport), discovers tools, and registers the live client
// in the MCPRegistry; for everything else it keeps the original plain TCP
// reachability check and DatasourceCache registration.
type DatasourceController struct {
	store       *storage.TypedStore
	cache       *cache.DatasourceCache
	mcpRegistry mcp.MCPRegistry
	informer    *informer.Informer[resource.DataSource]
	queue       workqueue.Queue
	dialTimeout time.Duration
	logger      *zap.Logger
}

func NewDatasourceController(store *storage.TypedStore, datasourceCache *cache.DatasourceCache, mcpRegistry mcp.MCPRegistry, logger *zap.Logger) *DatasourceController {
	queue := workqueue.New()
	nameFunc := func(d *resource.DataSource) string { return d.Metadata.Name }
	return &DatasourceController{
		store:       store,
		cache:       datasourceCache,
		mcpRegistry: mcpRegistry,
		informer:    informer.New(store.ListDataSources, store.WatchDataSources, nameFunc, defaultResyncPeriod, queue, logger),
		queue:       queue,
		dialTimeout: 5 * time.Second,
		logger:      logger,
	}
}

func (c *DatasourceController) Enqueue(name string) {
	c.queue.Add(name)
}

func (c *DatasourceController) Run(ctx context.Context) error {
	informerErr := make(chan error, 1)
	go func() { informerErr <- c.informer.Run(ctx) }()
	runWorkers(ctx, 2, c.queue, c.Reconcile, c.logger)
	return <-informerErr
}

func (c *DatasourceController) Reconcile(ctx context.Context, key string) error {
	datasource, ok := c.informer.Get(key)
	if !ok {
		c.cache.Delete(key)
		c.closeAndRemoveMCPEntry(key)
		return nil
	}
	if datasource.Spec.Type == dataSourceTypeMCP {
		return c.reconcileMCP(ctx, datasource)
	}
	return c.reconcileDirect(ctx, datasource)
}

func (c *DatasourceController) reconcileDirect(ctx context.Context, datasource *resource.DataSource) error {
	if datasource.Status.Phase == "" || datasource.Status.Phase == resource.PhasePending {
		c.setPhase(ctx, datasource, resource.PhaseConnecting, "Connecting", "dialing datasource host")
	}
	if err := c.dial(ctx, datasource); err != nil {
		c.setPhase(ctx, datasource, resource.PhaseDegraded, "HostUnreachable", err.Error())
		return err
	}
	c.cache.Set(datasource.Metadata.Name, &cache.DatasourceEntry{
		Spec:        datasource.Spec,
		Healthy:     true,
		ConnectedAt: time.Now().UTC(),
	})
	c.setPhase(ctx, datasource, resource.PhaseReady, "ConnectionPoolEstablished", "datasource host is reachable")
	return nil
}

// reconcileMCP implements the DatasourceController MCP handshake: fetch the
// secret, build a client for Spec.Transport, ping, discover tools, register
// in the MCPRegistry, and persist the discovered tool names onto
// Spec.Tools (a controller-populated spec field, not user-supplied).
func (c *DatasourceController) reconcileMCP(ctx context.Context, datasource *resource.DataSource) error {
	if datasource.Status.Phase == "" || datasource.Status.Phase == resource.PhasePending {
		c.setPhase(ctx, datasource, resource.PhaseConnecting, "Connecting", "connecting to mcp server")
	}
	secret, err := c.store.GetSecret(ctx, datasource.Spec.SecretRef)
	if err != nil {
		c.setPhase(ctx, datasource, resource.PhaseAuthenticationFailed, "SecretNotFound", fmt.Sprintf("secret %q not found", datasource.Spec.SecretRef))
		return err
	}
	client, err := c.buildMCPClient(datasource.Spec, secret.Spec)
	if err != nil {
		c.setPhase(ctx, datasource, resource.PhaseDegraded, "UnknownTransport", err.Error())
		return err
	}
	if err := client.Ping(ctx); err != nil {
		_ = client.Close()
		c.setPhase(ctx, datasource, resource.PhaseDegraded, "PingFailed", err.Error())
		return err
	}
	tools, err := client.Discover(ctx)
	if err != nil {
		_ = client.Close()
		c.setPhase(ctx, datasource, resource.PhaseDegraded, "DiscoverFailed", err.Error())
		return err
	}

	// A MODIFIED event (e.g. credential rotation via SecretController) lands
	// here as a fresh Reconcile; if an older client is registered, close it
	// before replacing it so it doesn't leak.
	if existing, ok := c.mcpRegistry.Get(datasource.Metadata.Name); ok && existing.Client != nil {
		_ = existing.Client.Close()
	}
	if err := c.mcpRegistry.Register(datasource.Metadata.Name, mcp.MCPRegistryEntry{
		Client:      client,
		Tools:       tools,
		Status:      mcp.StatusReady,
		ConnectedAt: time.Now().UTC(),
	}); err != nil {
		_ = client.Close()
		return err
	}

	toolNames := make([]string, 0, len(tools))
	for _, tool := range tools {
		toolNames = append(toolNames, tool.Name)
	}
	const readyReason = "MCPToolsDiscovered"
	if stringSlicesEqual(datasource.Spec.Tools, toolNames) && statusUnchanged(datasource.Status, resource.PhaseReady, readyReason) {
		// Already converged: re-registering the client above is a cheap
		// in-memory op, but writing to etcd here would just re-trigger our
		// own watch forever for no observable change.
		return nil
	}
	datasource.Spec.Tools = toolNames
	datasource.Status.Phase = resource.PhaseReady
	datasource.Status.Conditions = append(datasource.Status.Conditions, resource.Condition{
		Type:               "Ready",
		Status:             resource.ConditionTrue,
		Reason:             readyReason,
		Message:            fmt.Sprintf("discovered %d tools", len(tools)),
		LastTransitionTime: time.Now().UTC(),
	})
	return c.store.PutDataSource(ctx, datasource)
}

func (c *DatasourceController) buildMCPClient(spec resource.DataSourceSpec, secret resource.SecretSpec) (mcp.MCPClient, error) {
	switch spec.Transport {
	case resource.DataSourceTransportHTTP:
		return mcp.NewHTTPClient(spec.Endpoint, secret)
	case resource.DataSourceTransportStdio:
		return mcp.NewStdioClient(spec.Endpoint, nil)
	case resource.DataSourceTransportSSE:
		return mcp.NewSSEClient(spec.Endpoint, secret)
	default:
		return nil, fmt.Errorf("datasource %q has unknown transport %q", spec.Type, spec.Transport)
	}
}

func (c *DatasourceController) closeAndRemoveMCPEntry(name string) {
	if c.mcpRegistry == nil {
		return
	}
	if entry, ok := c.mcpRegistry.Get(name); ok && entry.Client != nil {
		_ = entry.Client.Close()
	}
	_ = c.mcpRegistry.Remove(name)
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (c *DatasourceController) dial(ctx context.Context, datasource *resource.DataSource) error {
	if datasource.Spec.Host == "" {
		return fmt.Errorf("datasource %q has no host", datasource.Metadata.Name)
	}
	dialer := &net.Dialer{Timeout: c.dialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", dialAddress(datasource.Spec))
	if err != nil {
		return err
	}
	return conn.Close()
}

// dialAddress appends a type-appropriate default port when Spec.Host doesn't
// already carry one, since DataSourceSpec has no separate port field.
func dialAddress(spec resource.DataSourceSpec) string {
	if _, _, err := net.SplitHostPort(spec.Host); err == nil {
		return spec.Host
	}
	port := "80"
	switch spec.Type {
	case "postgres", "postgresql":
		port = "5432"
	case "mysql":
		port = "3306"
	case "redis":
		port = "6379"
	case "mongodb", "mongo":
		port = "27017"
	}
	return net.JoinHostPort(spec.Host, port)
}

func (c *DatasourceController) setPhase(ctx context.Context, datasource *resource.DataSource, phase resource.Phase, reason, message string) {
	if statusUnchanged(datasource.Status, phase, reason) {
		return
	}
	datasource.Status.Phase = phase
	datasource.Status.Conditions = append(datasource.Status.Conditions, resource.Condition{
		Type:               "Ready",
		Status:             conditionStatusFor(phase),
		Reason:             reason,
		Message:            message,
		LastTransitionTime: time.Now().UTC(),
	})
	if err := c.store.PutDataSource(ctx, datasource); err != nil && c.logger != nil {
		c.logger.Error("failed to persist datasource status", zap.String("datasource", datasource.Metadata.Name), zap.Error(err))
	}
}
