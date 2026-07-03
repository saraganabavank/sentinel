// Package controllers implements the Sentinel reconciliation loops: each
// controller watches a prefix in etcd, deduplicates change notifications
// through a workqueue, and reconciles the desired state into a runtime cache.
package controllers

import (
	"context"
	"time"
)

// Controller mirrors the k8s controller contract: Run drives the watch loop
// until ctx is cancelled, Reconcile brings a single named object's runtime
// state in line with what's stored in etcd.
type Controller interface {
	Run(ctx context.Context) error
	Reconcile(ctx context.Context, key string) error
}

// defaultResyncPeriod is how often each controller's informer re-enqueues
// every key it knows about, independent of any actual change, so a missed
// or buggy reconcile is eventually retried.
const defaultResyncPeriod = 30 * time.Second
