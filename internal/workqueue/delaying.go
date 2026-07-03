package workqueue

import (
	"container/heap"
	"time"
)

// waitFor is a pending AddAfter request: item becomes eligible for Add once
// readyAt has passed. index is maintained by container/heap for O(log n)
// removal/reordering.
type waitFor struct {
	item    string
	readyAt time.Time
	index   int
}

type waitForPriorityQueue []*waitFor

func (pq waitForPriorityQueue) Len() int { return len(pq) }
func (pq waitForPriorityQueue) Less(i, j int) bool {
	return pq[i].readyAt.Before(pq[j].readyAt)
}
func (pq waitForPriorityQueue) Swap(i, j int) {
	pq[i], pq[j] = pq[j], pq[i]
	pq[i].index = i
	pq[j].index = j
}

func (pq *waitForPriorityQueue) Push(x any) {
	n := len(*pq)
	entry := x.(*waitFor)
	entry.index = n
	*pq = append(*pq, entry)
}

func (pq *waitForPriorityQueue) Pop() any {
	old := *pq
	n := len(old)
	entry := old[n-1]
	old[n-1] = nil
	entry.index = -1
	*pq = old[:n-1]
	return entry
}

const heartbeatInterval = 10 * time.Second

// waitingLoop is the single goroutine that owns all of this queue's pending
// AddAfter entries. It sleeps until the earliest entry is ready (or a
// heartbeat/new-add wakes it), then promotes ready entries into the FIFO via
// Add. Mirrors client-go's delaying_queue.go waitingLoop.
func (q *Type) waitingLoop() {
	waitingForQueue := &waitForPriorityQueue{}
	heap.Init(waitingForQueue)
	waitingEntryByItem := map[string]*waitFor{}

	heartbeat := time.NewTicker(heartbeatInterval)
	defer heartbeat.Stop()

	var nextReadyAtTimer *time.Timer
	never := make(<-chan time.Time)

	for {
		if q.isShuttingDown() {
			return
		}

		now := time.Now()
		for waitingForQueue.Len() > 0 {
			entry := (*waitingForQueue)[0]
			if entry.readyAt.After(now) {
				break
			}
			entry = heap.Pop(waitingForQueue).(*waitFor)
			delete(waitingEntryByItem, entry.item)
			q.Add(entry.item)
		}

		nextReadyAt := never
		if nextReadyAtTimer != nil {
			nextReadyAtTimer.Stop()
			nextReadyAtTimer = nil
		}
		if waitingForQueue.Len() > 0 {
			nextReadyAtTimer = time.NewTimer((*waitingForQueue)[0].readyAt.Sub(now))
			nextReadyAt = nextReadyAtTimer.C
		}

		select {
		case <-q.stopCh:
			return
		case <-heartbeat.C:
		case <-nextReadyAt:
		case entry := <-q.waitingForAddCh:
			insertWaiting(waitingForQueue, waitingEntryByItem, entry)
			drainPending(q.waitingForAddCh, waitingForQueue, waitingEntryByItem)
		}
	}
}

// drainPending folds any additional AddAfter requests that arrived while we
// were already awake into the same heap update, avoiding a wake per item.
func drainPending(ch <-chan *waitFor, q *waitForPriorityQueue, known map[string]*waitFor) {
	for {
		select {
		case entry := <-ch:
			insertWaiting(q, known, entry)
		default:
			return
		}
	}
}

// insertWaiting dedupes by item, keeping the earliest requested readiness
// time rather than stacking a second heap entry for the same key.
func insertWaiting(q *waitForPriorityQueue, known map[string]*waitFor, entry *waitFor) {
	if existing, ok := known[entry.item]; ok {
		if entry.readyAt.Before(existing.readyAt) {
			existing.readyAt = entry.readyAt
			heap.Fix(q, existing.index)
		}
		return
	}
	heap.Push(q, entry)
	known[entry.item] = entry
}
