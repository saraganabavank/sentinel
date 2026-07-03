// Package workqueue provides a deduplicating, rate-limited work queue modeled on
// k8s.io/client-go/util/workqueue: many watch events for the same key collapse into
// a single pending reconcile, and failed reconciles are retried with backoff.
package workqueue

import (
	"sync"
	"time"
)

type Queue interface {
	Add(item string)
	AddAfter(item string, after time.Duration)
	AddRateLimited(item string)
	Get() (item string, shutdown bool)
	Done(item string)
	Forget(item string)
	Len() int
	ShutDown()
	ShutDownWithDrain()
}

type RateLimiter interface {
	When(item string) time.Duration
	NumRequeues(item string) int
	Forget(item string)
}

// Type is a deduplicating FIFO set: an item present in both the queue and the
// dirty set is only ever queued once, and re-adding an item already being
// processed defers it until the in-flight Done() call. AddAfter is served by
// a single background goroutine holding a min-heap of pending items (see
// delaying.go), not a timer per call.
type Type struct {
	mu           sync.Mutex
	cond         *sync.Cond
	queue        []string
	dirty        map[string]struct{}
	processing   map[string]struct{}
	shuttingDown bool
	drain        bool
	limiter      RateLimiter

	waitingForAddCh chan *waitFor
	stopCh          chan struct{}
	stopOnce        sync.Once
}

func New() *Type {
	return NewWithRateLimiter(NewDefaultRateLimiter())
}

func NewWithRateLimiter(limiter RateLimiter) *Type {
	q := &Type{
		dirty:           make(map[string]struct{}),
		processing:      make(map[string]struct{}),
		limiter:         limiter,
		waitingForAddCh: make(chan *waitFor, 1000),
		stopCh:          make(chan struct{}),
	}
	q.cond = sync.NewCond(&q.mu)
	go q.waitingLoop()
	return q
}

func (q *Type) Add(item string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.shuttingDown {
		return
	}
	if _, ok := q.dirty[item]; ok {
		return
	}
	q.dirty[item] = struct{}{}
	if _, ok := q.processing[item]; ok {
		return
	}
	q.queue = append(q.queue, item)
	q.cond.Signal()
}

// AddAfter schedules item to be added once after has elapsed. Concurrent
// AddAfter calls for the same item coalesce onto the earliest requested
// readiness time rather than each starting an independent timer.
func (q *Type) AddAfter(item string, after time.Duration) {
	if after <= 0 {
		q.Add(item)
		return
	}
	if q.isShuttingDown() {
		return
	}
	select {
	case q.waitingForAddCh <- &waitFor{item: item, readyAt: time.Now().Add(after)}:
	case <-q.stopCh:
	}
}

func (q *Type) isShuttingDown() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.shuttingDown
}

func (q *Type) AddRateLimited(item string) {
	q.AddAfter(item, q.limiter.When(item))
}

func (q *Type) Forget(item string) {
	q.limiter.Forget(item)
}

func (q *Type) NumRequeues(item string) int {
	return q.limiter.NumRequeues(item)
}

func (q *Type) Get() (item string, shutdown bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.queue) == 0 && !q.shuttingDown {
		q.cond.Wait()
	}
	if len(q.queue) == 0 {
		return "", true
	}
	item = q.queue[0]
	q.queue = q.queue[1:]
	q.processing[item] = struct{}{}
	delete(q.dirty, item)
	return item, false
}

func (q *Type) Done(item string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.processing, item)
	if _, ok := q.dirty[item]; ok {
		q.queue = append(q.queue, item)
		q.cond.Signal()
	} else if q.drain && len(q.processing) == 0 {
		q.cond.Broadcast()
	}
}

func (q *Type) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.queue)
}

func (q *Type) ShutDown() {
	q.mu.Lock()
	q.shuttingDown = true
	q.cond.Broadcast()
	q.mu.Unlock()
	q.stopOnce.Do(func() { close(q.stopCh) })
}

// ShutDownWithDrain stops accepting new items but blocks until every item
// currently being processed has called Done, letting in-flight reconciles finish.
func (q *Type) ShutDownWithDrain() {
	q.mu.Lock()
	q.shuttingDown = true
	q.drain = true
	q.cond.Broadcast()
	for len(q.processing) > 0 {
		q.cond.Wait()
	}
	q.mu.Unlock()
	q.stopOnce.Do(func() { close(q.stopCh) })
}

var _ Queue = (*Type)(nil)

// DefaultRateLimiter backs off exponentially per item, capped at maxDelay, and
// forgets an item's failure count once it succeeds.
type DefaultRateLimiter struct {
	mu        sync.Mutex
	failures  map[string]int
	baseDelay time.Duration
	maxDelay  time.Duration
}

func NewDefaultRateLimiter() *DefaultRateLimiter {
	return &DefaultRateLimiter{
		failures:  make(map[string]int),
		baseDelay: 5 * time.Millisecond,
		maxDelay:  1000 * time.Second,
	}
}

func (r *DefaultRateLimiter) When(item string) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failures[item]++
	exp := r.failures[item]
	if exp > 32 {
		exp = 32
	}
	delay := r.baseDelay * time.Duration(uint64(1)<<uint(exp))
	if delay <= 0 || delay > r.maxDelay {
		delay = r.maxDelay
	}
	return delay
}

func (r *DefaultRateLimiter) NumRequeues(item string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.failures[item]
}

func (r *DefaultRateLimiter) Forget(item string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.failures, item)
}

var _ RateLimiter = (*DefaultRateLimiter)(nil)
