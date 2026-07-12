package controllers

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"go.uber.org/zap"

	"github.com/saraganabavank/sentinel/internal/audit"
	"github.com/saraganabavank/sentinel/internal/resource"
	"github.com/saraganabavank/sentinel/internal/storage"
	"github.com/saraganabavank/sentinel/internal/workqueue"
)

// AuditController subscribes to the audit fan-out subject and persists each
// event under /sentinel/audit/, independent of and non-blocking for the
// request path that published it.
type AuditController struct {
	store   *storage.TypedStore
	nc      *nats.Conn
	subject string
	queue   workqueue.Queue
	mu      sync.Mutex
	pending map[string]audit.Event
	logger  *zap.Logger
}

func NewAuditController(store *storage.TypedStore, nc *nats.Conn, subject string, logger *zap.Logger) *AuditController {
	return &AuditController{
		store:   store,
		nc:      nc,
		subject: subject,
		queue:   workqueue.New(),
		pending: make(map[string]audit.Event),
		logger:  logger,
	}
}

func (c *AuditController) Run(ctx context.Context) error {
	if c.nc == nil {
		return errors.New("audit controller requires a NATS connection")
	}
	sub, err := c.nc.Subscribe(c.subject, func(msg *nats.Msg) {
		var event audit.Event
		if err := json.Unmarshal(msg.Data, &event); err != nil {
			if c.logger != nil {
				c.logger.Error("failed to decode audit event", zap.Error(err))
			}
			return
		}
		if event.ID == "" {
			event.ID = uuid.NewString()
		}
		c.mu.Lock()
		c.pending[event.ID] = event
		c.mu.Unlock()
		c.queue.Add(event.ID)
	})
	if err != nil {
		return err
	}
	defer sub.Unsubscribe()
	runWorkers(ctx, 2, c.queue, c.Reconcile, c.logger)
	return nil
}

func (c *AuditController) Reconcile(ctx context.Context, key string) error {
	c.mu.Lock()
	event, ok := c.pending[key]
	if ok {
		delete(c.pending, key)
	}
	c.mu.Unlock()
	if !ok {
		return nil
	}
	record := &resource.AuditRecord{
		TypeMeta: resource.TypeMeta{APIVersion: "sentinel.io/v1", Kind: "AuditRecord"},
		Metadata: resource.ObjectMeta{Name: event.ID, Namespace: event.Tenant},
		Spec: resource.AuditRecordSpec{
			Tenant:             event.Tenant,
			Date:               event.CreatedAt.UTC().Format("2006-01-02"),
			Timestamp:          event.CreatedAt.UTC().Format("20060102T150405.000000000Z"),
			Action:             event.Action,
			User:               event.User,
			Role:               event.Role,
			Tool:               event.Tool,
			Status:             event.Status,
			Metadata:           event.Metadata,
			QueryType:          event.QueryType,
			ClassifiedBy:       event.ClassifiedBy,
			ClassifyConfidence: event.ClassifyConfidence,
			ClassifyReasoning:  event.ClassifyReasoning,
			MCPSource:          event.MCPSource,
			DenialReason:       event.DenialReason,
			TokenizedQuery:     event.TokenizedQuery,
			EntitiesTokenized:  event.EntitiesTokenized,
			TokensUsed:         event.TokensUsed,
			VaultPurged:        event.VaultPurged,
		},
		Status: resource.Status{Phase: resource.PhaseReady},
	}
	return c.store.PutAuditRecord(ctx, record)
}
