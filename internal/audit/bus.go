package audit

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"

	"github.com/saraganabavank/sentinel/internal/resource"
	"github.com/saraganabavank/sentinel/internal/storage"
)

type Event struct {
	ID        string         `json:"id"`
	Tenant    string         `json:"tenant"`
	User      string         `json:"user"`
	Role      string         `json:"role"`
	Action    string         `json:"action"`
	Tool      string         `json:"tool"`
	Status    string         `json:"status"`
	Metadata  map[string]any `json:"metadata,omitempty"`
	CreatedAt time.Time      `json:"createdAt"`

	QueryType          string `json:"queryType,omitempty"`
	ClassifiedBy       string `json:"classifiedBy,omitempty"`
	ClassifyConfidence string `json:"classifyConfidence,omitempty"`
	ClassifyReasoning  string `json:"classifyReasoning,omitempty"`
	MCPSource          string `json:"mcpSource,omitempty"`
	DenialReason       string `json:"denialReason,omitempty"`

	TokenizedQuery    string   `json:"tokenizedQuery,omitempty"`
	EntitiesTokenized int      `json:"entitiesTokenized,omitempty"`
	TokensUsed        []string `json:"tokensUsed,omitempty"`
	VaultPurged       bool     `json:"vaultPurged,omitempty"`
}

type Publisher interface {
	Publish(ctx context.Context, event Event) error
}

type Sink interface {
	Consume(ctx context.Context, event Event) error
}

type Bus struct {
	sinks []Sink
}

func NewBus(sinks ...Sink) *Bus {
	return &Bus{sinks: sinks}
}

func (b *Bus) Publish(ctx context.Context, event Event) error {
	if event.ID == "" {
		event.ID = uuid.NewString()
	}
	if event.CreatedAt.IsZero() {
		event.CreatedAt = time.Now().UTC()
	}
	var errs []error
	for _, sink := range b.sinks {
		if sink == nil {
			continue
		}
		if err := sink.Consume(ctx, event); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

type MemorySink struct {
	mu     sync.RWMutex
	events []Event
}

func NewMemorySink() *MemorySink { return &MemorySink{} }

func (s *MemorySink) Consume(ctx context.Context, event Event) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, event)
	return nil
}

func (s *MemorySink) Events() []Event {
	s.mu.RLock()
	defer s.mu.RUnlock()
	copyEvents := make([]Event, len(s.events))
	copy(copyEvents, s.events)
	return copyEvents
}

// StorageSink persists events as resource.AuditRecord (the same CRD-style
// envelope every other Sentinel resource uses), matching what
// controllers.AuditController's NATS-driven write path produces, so any
// reader decoding /sentinel/audit/ sees one consistent shape regardless of
// which path wrote it.
type StorageSink struct {
	store *storage.TypedStore
}

func NewStorageSink(store *storage.TypedStore) *StorageSink {
	return &StorageSink{store: store}
}

func (s *StorageSink) Consume(ctx context.Context, event Event) error {
	if s.store == nil {
		return errors.New("typed store is nil")
	}
	if ctx.Err() != nil {
		return ctx.Err()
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
	return s.store.PutAuditRecord(ctx, record)
}

type NATSSink struct {
	conn    *nats.Conn
	subject string
}

func NewNATSSink(conn *nats.Conn, subject string) *NATSSink {
	return &NATSSink{conn: conn, subject: subject}
}

func (s *NATSSink) Consume(ctx context.Context, event Event) error {
	if s.conn == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	return s.conn.Publish(s.subject, payload)
}
