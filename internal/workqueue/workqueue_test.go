package workqueue

import (
	"sync"
	"testing"
	"time"
)

func TestAddDeduplicates(t *testing.T) {
	q := New()
	t.Cleanup(q.ShutDown)
	for i := 0; i < 1000; i++ {
		q.Add("provider/openai-prod")
	}
	if got := q.Len(); got != 1 {
		t.Fatalf("expected 1000 Add calls for the same key to collapse to 1 queue entry, got %d", got)
	}
}

func TestAddWhileProcessingRequeues(t *testing.T) {
	q := New()
	t.Cleanup(q.ShutDown)
	q.Add("key")
	item, shutdown := q.Get()
	if shutdown || item != "key" {
		t.Fatalf("unexpected Get result: %q shutdown=%v", item, shutdown)
	}
	// Re-adding while "key" is being processed must not queue a duplicate
	// entry immediately; it should be deferred until Done is called.
	q.Add("key")
	if got := q.Len(); got != 0 {
		t.Fatalf("expected re-add during processing to defer, got queue len %d", got)
	}
	q.Done("key")
	if got := q.Len(); got != 1 {
		t.Fatalf("expected deferred re-add to surface after Done, got queue len %d", got)
	}
}

func TestShutDownUnblocksGet(t *testing.T) {
	q := New()
	done := make(chan struct{})
	go func() {
		_, shutdown := q.Get()
		if !shutdown {
			t.Error("expected shutdown=true after ShutDown")
		}
		close(done)
	}()
	time.Sleep(10 * time.Millisecond)
	q.ShutDown()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Get did not unblock after ShutDown")
	}
}

func TestAddRateLimitedBacksOff(t *testing.T) {
	q := New()
	t.Cleanup(q.ShutDown)
	q.AddRateLimited("flaky")
	if got := q.Len(); got != 0 {
		t.Fatalf("expected AddRateLimited to delay enqueue, got immediate queue len %d", got)
	}
	deadline := time.After(2 * time.Second)
	for q.Len() == 0 {
		select {
		case <-deadline:
			t.Fatal("item was never requeued after backoff delay")
		default:
			time.Sleep(time.Millisecond)
		}
	}
}

func TestAddAfterCoalescesToEarliestReadyTime(t *testing.T) {
	q := New()
	t.Cleanup(q.ShutDown)
	// A late request followed by an earlier one for the same key must fire
	// at the earlier time, not be scheduled as two independent timers.
	q.AddAfter("key", 2*time.Second)
	q.AddAfter("key", 30*time.Millisecond)

	deadline := time.After(500 * time.Millisecond)
	for q.Len() == 0 {
		select {
		case <-deadline:
			t.Fatal("item did not surface at the earlier requested ready time")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	if got := q.Len(); got != 1 {
		t.Fatalf("expected the two AddAfter calls to coalesce into 1 queue entry, got %d", got)
	}
}

func TestConcurrentAddIsSafe(t *testing.T) {
	q := New()
	t.Cleanup(q.ShutDown)
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q.Add("shared-key")
		}()
	}
	wg.Wait()
	if got := q.Len(); got != 1 {
		t.Fatalf("expected concurrent adds of the same key to dedupe to 1, got %d", got)
	}
}
