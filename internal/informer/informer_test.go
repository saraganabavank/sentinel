package informer

import (
	"context"
	"testing"
	"time"

	"github.com/saraganabavank/sentinel/internal/resource"
	"github.com/saraganabavank/sentinel/internal/storage"
	"github.com/saraganabavank/sentinel/internal/workqueue"
)

func newProviderStore() (*storage.MemoryClient, *storage.TypedStore) {
	mem := storage.NewMemoryClient()
	return mem, storage.NewTypedStore(mem)
}

func nameFunc(p *resource.LLMProvider) string { return p.Metadata.Name }

func TestInformerSeedsFromInitialList(t *testing.T) {
	_, store := newProviderStore()
	ctx := context.Background()
	if err := store.PutLLMProvider(ctx, &resource.LLMProvider{Metadata: resource.ObjectMeta{Name: "openai-prod"}}); err != nil {
		t.Fatalf("put: %v", err)
	}

	queue := workqueue.New()
	t.Cleanup(queue.ShutDown)
	inf := New(store.ListLLMProviders, store.WatchLLMProviders, nameFunc, 0, queue, nil)

	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go inf.Run(runCtx)

	waitUntil(t, func() bool {
		_, ok := inf.Get("openai-prod")
		return ok
	})
	if got := queue.Len(); got == 0 {
		t.Fatal("expected the initial list to enqueue the seeded provider")
	}
}

func TestInformerConsumesWatchEvents(t *testing.T) {
	_, store := newProviderStore()
	queue := workqueue.New()
	t.Cleanup(queue.ShutDown)
	inf := New(store.ListLLMProviders, store.WatchLLMProviders, nameFunc, 0, queue, nil)

	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go inf.Run(runCtx)

	waitUntil(t, inf.HasSynced)

	if err := store.PutLLMProvider(context.Background(), &resource.LLMProvider{Metadata: resource.ObjectMeta{Name: "claude-prod"}}); err != nil {
		t.Fatalf("put: %v", err)
	}
	waitUntil(t, func() bool {
		_, ok := inf.Get("claude-prod")
		return ok
	})

	if err := store.DeleteLLMProvider(context.Background(), "claude-prod"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	waitUntil(t, func() bool {
		_, ok := inf.Get("claude-prod")
		return !ok
	})
}

func TestInformerGetReturnsIndependentCopies(t *testing.T) {
	_, store := newProviderStore()
	ctx := context.Background()
	if err := store.PutLLMProvider(ctx, &resource.LLMProvider{
		Metadata: resource.ObjectMeta{Name: "openai-prod"},
		Spec:     resource.LLMProviderSpec{Model: "gpt-4o"},
	}); err != nil {
		t.Fatalf("put: %v", err)
	}
	queue := workqueue.New()
	t.Cleanup(queue.ShutDown)
	inf := New(store.ListLLMProviders, store.WatchLLMProviders, nameFunc, 0, queue, nil)

	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go inf.Run(runCtx)
	waitUntil(t, inf.HasSynced)

	first, ok := inf.Get("openai-prod")
	if !ok {
		t.Fatal("expected provider to be cached")
	}
	first.Spec.Model = "mutated-in-caller"

	second, ok := inf.Get("openai-prod")
	if !ok {
		t.Fatal("expected provider to still be cached")
	}
	if second.Spec.Model != "gpt-4o" {
		t.Fatalf("mutating a Get() result corrupted the shared cache: got model %q", second.Spec.Model)
	}
}

func TestInformerResyncReenqueuesKnownKeys(t *testing.T) {
	_, store := newProviderStore()
	ctx := context.Background()
	if err := store.PutLLMProvider(ctx, &resource.LLMProvider{Metadata: resource.ObjectMeta{Name: "openai-prod"}}); err != nil {
		t.Fatalf("put: %v", err)
	}
	queue := workqueue.New()
	t.Cleanup(queue.ShutDown)
	inf := New(store.ListLLMProviders, store.WatchLLMProviders, nameFunc, 20*time.Millisecond, queue, nil)

	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go inf.Run(runCtx)
	waitUntil(t, inf.HasSynced)

	// Drain whatever the initial list enqueued, then confirm the resync loop
	// re-enqueues the same key on its own, with no further storage writes.
	for queue.Len() > 0 {
		item, shutdown := queue.Get()
		if shutdown {
			t.Fatal("queue shut down unexpectedly")
		}
		queue.Done(item)
	}
	waitUntil(t, func() bool { return queue.Len() > 0 })
}

func waitUntil(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		if condition() {
			return
		}
		select {
		case <-deadline:
			t.Fatal("condition not met before deadline")
		default:
			time.Sleep(5 * time.Millisecond)
		}
	}
}
