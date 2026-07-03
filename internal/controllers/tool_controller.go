package controllers

import (
	"context"
	"time"

	"go.uber.org/zap"

	"github.com/example/sentinel/internal/cache"
	"github.com/example/sentinel/internal/informer"
	"github.com/example/sentinel/internal/resource"
	"github.com/example/sentinel/internal/storage"
	"github.com/example/sentinel/internal/workqueue"
)

// ToolController watches /sentinel/tools/, verifies that a tool's referenced
// datasource exists and that a permission is declared, then registers the
// tool binding in the runtime tool cache.
type ToolController struct {
	store    *storage.TypedStore
	cache    *cache.ToolCache
	informer *informer.Informer[resource.Tool]
	queue    workqueue.Queue
	logger   *zap.Logger
}

func NewToolController(store *storage.TypedStore, toolCache *cache.ToolCache, logger *zap.Logger) *ToolController {
	queue := workqueue.New()
	nameFunc := func(t *resource.Tool) string { return t.Metadata.Name }
	return &ToolController{
		store:    store,
		cache:    toolCache,
		informer: informer.New(store.ListTools, store.WatchTools, nameFunc, defaultResyncPeriod, queue, logger),
		queue:    queue,
		logger:   logger,
	}
}

func (c *ToolController) Enqueue(name string) {
	c.queue.Add(name)
}

func (c *ToolController) Run(ctx context.Context) error {
	informerErr := make(chan error, 1)
	go func() { informerErr <- c.informer.Run(ctx) }()
	runWorkers(ctx, 2, c.queue, c.Reconcile, c.logger)
	return <-informerErr
}

func (c *ToolController) Reconcile(ctx context.Context, key string) error {
	tool, ok := c.informer.Get(key)
	if !ok {
		c.cache.Delete(key)
		return nil
	}
	if tool.Spec.Permission == "" {
		c.setPhase(ctx, tool, resource.PhaseDegraded, "MissingPermission", "tool has no permission binding")
		return nil
	}
	if tool.Spec.Datasource != "" {
		if _, err := c.store.GetDataSource(ctx, tool.Spec.Datasource); err != nil {
			c.setPhase(ctx, tool, resource.PhasePending, "DatasourceNotFound", "referenced datasource does not exist")
			return err
		}
	}
	c.cache.Set(tool.Metadata.Name, &cache.ToolEntry{Spec: tool.Spec, Registered: true})
	c.setPhase(ctx, tool, resource.PhaseReady, "Registered", "tool is registered in the runtime cache")
	return nil
}

func (c *ToolController) setPhase(ctx context.Context, tool *resource.Tool, phase resource.Phase, reason, message string) {
	if statusUnchanged(tool.Status, phase, reason) {
		return
	}
	tool.Status.Phase = phase
	tool.Status.Conditions = append(tool.Status.Conditions, resource.Condition{
		Type:               "Ready",
		Status:             conditionStatusFor(phase),
		Reason:             reason,
		Message:            message,
		LastTransitionTime: time.Now().UTC(),
	})
	if err := c.store.PutTool(ctx, tool); err != nil && c.logger != nil {
		c.logger.Error("failed to persist tool status", zap.String("tool", tool.Metadata.Name), zap.Error(err))
	}
}
