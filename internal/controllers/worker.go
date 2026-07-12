package controllers

import (
	"context"
	"sync"

	"go.uber.org/zap"

	"github.com/saraganabavank/sentinel/internal/workqueue"
)

// runWorkers starts n goroutines pulling from queue and calling reconcile for
// each item, requeuing with backoff on error, until ctx is cancelled.
func runWorkers(ctx context.Context, n int, queue workqueue.Queue, reconcile func(ctx context.Context, key string) error, logger *zap.Logger) {
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for processNextWorkItem(ctx, queue, reconcile, logger) {
			}
		}()
	}
	<-ctx.Done()
	queue.ShutDown()
	wg.Wait()
}

func processNextWorkItem(ctx context.Context, queue workqueue.Queue, reconcile func(ctx context.Context, key string) error, logger *zap.Logger) bool {
	item, shutdown := queue.Get()
	if shutdown {
		return false
	}
	defer queue.Done(item)
	if err := reconcile(ctx, item); err != nil {
		queue.AddRateLimited(item)
		if logger != nil {
			logger.Error("reconcile failed", zap.String("key", item), zap.Error(err))
		}
		return true
	}
	queue.Forget(item)
	return true
}
