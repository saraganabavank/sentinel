// Package informer provides a simplified analogue of client-go's
// Reflector+DeltaFIFO+Store: it lists a resource collection once, keeps a
// thread-safe local copy in sync via a watch, and feeds a workqueue so
// controllers reconcile against an in-memory cache instead of hitting
// storage on every reconcile. A dropped or closed watch triggers a relist
// (rather than silently going dead), and a periodic resync re-enqueues every
// known key so a missed or buggy reconcile is eventually retried.
package informer

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/saraganabavank/sentinel/internal/storage"
	"github.com/saraganabavank/sentinel/internal/workqueue"
)

type ListFunc[T any] func(ctx context.Context) ([]*T, error)
type WatchFunc[T any] func(ctx context.Context) (<-chan storage.WatchEvent[T], error)
type NameFunc[T any] func(obj *T) string

type Informer[T any] struct {
	lister       ListFunc[T]
	watcher      WatchFunc[T]
	nameFunc     NameFunc[T]
	resyncPeriod time.Duration
	queue        workqueue.Queue
	logger       *zap.Logger

	mu     sync.RWMutex
	items  map[string]*T
	synced bool
}

func New[T any](lister ListFunc[T], watcher WatchFunc[T], nameFunc NameFunc[T], resyncPeriod time.Duration, queue workqueue.Queue, logger *zap.Logger) *Informer[T] {
	return &Informer[T]{
		lister:       lister,
		watcher:      watcher,
		nameFunc:     nameFunc,
		resyncPeriod: resyncPeriod,
		queue:        queue,
		logger:       logger,
		items:        make(map[string]*T),
	}
}

// Get returns a deep copy of the cached object so callers can freely mutate
// it (e.g. to update status) without corrupting the shared cache.
func (inf *Informer[T]) Get(name string) (*T, bool) {
	inf.mu.RLock()
	defer inf.mu.RUnlock()
	obj, ok := inf.items[name]
	if !ok {
		return nil, false
	}
	return deepCopy(obj), true
}

func (inf *Informer[T]) List() []*T {
	inf.mu.RLock()
	defer inf.mu.RUnlock()
	out := make([]*T, 0, len(inf.items))
	for _, obj := range inf.items {
		out = append(out, deepCopy(obj))
	}
	return out
}

func (inf *Informer[T]) HasSynced() bool {
	inf.mu.RLock()
	defer inf.mu.RUnlock()
	return inf.synced
}

// Run seeds the cache with an initial List, then consumes Watch events until
// ctx is cancelled, relisting whenever the watch errors or closes.
func (inf *Informer[T]) Run(ctx context.Context) error {
	if err := inf.relist(ctx); err != nil {
		return err
	}
	go inf.resyncLoop(ctx)
	for ctx.Err() == nil {
		events, err := inf.watcher(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if inf.logger != nil {
				inf.logger.Error("watch failed, relisting", zap.Error(err))
			}
			if err := inf.relist(ctx); err != nil && inf.logger != nil {
				inf.logger.Error("relist after watch failure also failed", zap.Error(err))
			}
			if waitOrDone(ctx, time.Second) {
				return nil
			}
			continue
		}
		inf.consume(ctx, events)
		if ctx.Err() != nil {
			return nil
		}
		// The channel closed without ctx being cancelled: the server dropped
		// the watch (compaction, timeout, connection loss). Relist so any
		// changes we missed while disconnected are still picked up, then
		// re-establish the watch on the next loop iteration.
		if inf.logger != nil {
			inf.logger.Warn("watch channel closed, relisting")
		}
		if err := inf.relist(ctx); err != nil && inf.logger != nil {
			inf.logger.Error("relist after watch close failed", zap.Error(err))
		}
	}
	return nil
}

func (inf *Informer[T]) consume(ctx context.Context, events <-chan storage.WatchEvent[T]) {
	for {
		select {
		case event, ok := <-events:
			if !ok {
				return
			}
			name := ""
			if event.Object != nil {
				name = inf.nameFunc(event.Object)
			} else {
				name = lastSegment(event.Key)
			}
			if name == "" {
				continue
			}
			inf.mu.Lock()
			if event.Type == storage.EventDelete || event.Object == nil {
				delete(inf.items, name)
			} else {
				inf.items[name] = deepCopy(event.Object)
			}
			inf.mu.Unlock()
			inf.queue.Add(name)
		case <-ctx.Done():
			return
		}
	}
}

// relist mirrors DeltaFIFO.Replace: anything currently cached but absent
// from the fresh list is synthesized as a deletion, so a relist after a
// watch gap still surfaces objects that disappeared while disconnected.
func (inf *Informer[T]) relist(ctx context.Context) error {
	listed, err := inf.lister(ctx)
	if err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(listed))
	inf.mu.Lock()
	for _, obj := range listed {
		name := inf.nameFunc(obj)
		seen[name] = struct{}{}
		inf.items[name] = deepCopy(obj)
	}
	var removed []string
	for name := range inf.items {
		if _, ok := seen[name]; !ok {
			removed = append(removed, name)
		}
	}
	for _, name := range removed {
		delete(inf.items, name)
	}
	inf.synced = true
	inf.mu.Unlock()
	for _, obj := range listed {
		inf.queue.Add(inf.nameFunc(obj))
	}
	for _, name := range removed {
		inf.queue.Add(name)
	}
	return nil
}

func (inf *Informer[T]) resyncLoop(ctx context.Context) {
	if inf.resyncPeriod <= 0 {
		return
	}
	ticker := time.NewTicker(inf.resyncPeriod)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			inf.mu.RLock()
			keys := make([]string, 0, len(inf.items))
			for name := range inf.items {
				keys = append(keys, name)
			}
			inf.mu.RUnlock()
			for _, name := range keys {
				inf.queue.Add(name)
			}
		case <-ctx.Done():
			return
		}
	}
}

func waitOrDone(ctx context.Context, d time.Duration) bool {
	select {
	case <-time.After(d):
		return false
	case <-ctx.Done():
		return true
	}
}

func deepCopy[T any](obj *T) *T {
	if obj == nil {
		return nil
	}
	data, err := json.Marshal(obj)
	if err != nil {
		return obj
	}
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		return obj
	}
	return &out
}

func lastSegment(key string) string {
	for i := len(key) - 1; i >= 0; i-- {
		if key[i] == '/' {
			return key[i+1:]
		}
	}
	return key
}
