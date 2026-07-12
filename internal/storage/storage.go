package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
)

// EventType mirrors a minimal etcd-style watch event taxonomy.
type EventType string

const (
	EventPut     EventType = "put"
	EventDelete  EventType = "delete"
	EventExpire  EventType = "expire"
	EventUnknown EventType = "unknown"
)

type Event struct {
	Type  EventType
	Key   string
	Value []byte
}

type Client interface {
	Get(ctx context.Context, key string) ([]byte, error)
	Put(ctx context.Context, key string, value []byte) error
	Delete(ctx context.Context, key string) error
	Watch(ctx context.Context, prefix string) (<-chan Event, error)
	List(ctx context.Context, prefix string) (map[string][]byte, error)
}

type EtcdOptions struct {
	Endpoints   []string
	Username    string
	Password    string
	DialTimeout time.Duration
	Prefix      string
}

type EtcdClient struct {
	client *clientv3.Client
	prefix string
}

func NewEtcdClient(ctx context.Context, opts EtcdOptions) (*EtcdClient, error) {
	if len(opts.Endpoints) == 0 {
		return nil, errors.New("etcd endpoints are required")
	}
	dialTimeout := opts.DialTimeout
	if dialTimeout == 0 {
		dialTimeout = 5 * time.Second
	}
	client, err := clientv3.New(clientv3.Config{
		Endpoints:   opts.Endpoints,
		Username:    opts.Username,
		Password:    opts.Password,
		DialTimeout: dialTimeout,
	})
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		_ = client.Close()
		return nil, ctx.Err()
	}
	return &EtcdClient{client: client, prefix: strings.TrimRight(opts.Prefix, "/")}, nil
}

func (c *EtcdClient) Get(ctx context.Context, key string) ([]byte, error) {
	resp, err := c.client.Get(ctx, c.fullKey(key))
	if err != nil {
		return nil, err
	}
	if len(resp.Kvs) == 0 {
		return nil, fmt.Errorf("key %q not found", key)
	}
	return append([]byte(nil), resp.Kvs[0].Value...), nil
}

func (c *EtcdClient) Put(ctx context.Context, key string, value []byte) error {
	_, err := c.client.Put(ctx, c.fullKey(key), string(value))
	return err
}

func (c *EtcdClient) Delete(ctx context.Context, key string) error {
	_, err := c.client.Delete(ctx, c.fullKey(key))
	return err
}

func (c *EtcdClient) Watch(ctx context.Context, prefix string) (<-chan Event, error) {
	out := make(chan Event, 16)
	watch := c.client.Watch(ctx, c.fullKey(prefix), clientv3.WithPrefix())
	go func() {
		defer close(out)
		for watchResponse := range watch {
			for _, event := range watchResponse.Events {
				typeValue := EventUnknown
				switch event.Type {
				case clientv3.EventTypePut:
					typeValue = EventPut
				case clientv3.EventTypeDelete:
					typeValue = EventDelete
				}
				select {
				case out <- Event{Type: typeValue, Key: string(event.Kv.Key), Value: append([]byte(nil), event.Kv.Value...)}:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out, nil
}

func (c *EtcdClient) List(ctx context.Context, prefix string) (map[string][]byte, error) {
	resp, err := c.client.Get(ctx, c.fullKey(prefix), clientv3.WithPrefix())
	if err != nil {
		return nil, err
	}
	items := make(map[string][]byte, len(resp.Kvs))
	for _, kv := range resp.Kvs {
		items[string(kv.Key)] = append([]byte(nil), kv.Value...)
	}
	return items, nil
}

func (c *EtcdClient) Close() error {
	if c == nil || c.client == nil {
		return nil
	}
	return c.client.Close()
}

// Snapshot streams a full point-in-time etcd snapshot -- the same
// Maintenance API `etcdctl snapshot save` calls under the hood. Satisfies
// BackupManager's SnapshotSource interface (see backup.go).
func (c *EtcdClient) Snapshot(ctx context.Context) (io.ReadCloser, error) {
	return c.client.Snapshot(ctx)
}

func (c *EtcdClient) fullKey(key string) string {
	key = strings.TrimSpace(key)
	if c.prefix == "" {
		return key
	}
	return strings.TrimRight(c.prefix, "/") + "/" + strings.TrimLeft(key, "/")
}

type MemoryClient struct {
	mu       sync.RWMutex
	data     map[string][]byte
	watchers map[string]map[chan Event]struct{}
}

func NewMemoryClient() *MemoryClient {
	return &MemoryClient{
		data:     make(map[string][]byte),
		watchers: make(map[string]map[chan Event]struct{}),
	}
}

func (c *MemoryClient) Get(ctx context.Context, key string) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	value, ok := c.data[key]
	if !ok {
		return nil, fmt.Errorf("key %q not found", key)
	}
	return append([]byte(nil), value...), nil
}

func (c *MemoryClient) Put(ctx context.Context, key string, value []byte) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	copyValue := append([]byte(nil), value...)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.data[key] = copyValue
	// Sends happen while still holding the lock so they can't race with a
	// watcher's cleanup goroutine closing the same channel after ctx.Done();
	// the select has a default case so this can't block while the lock is held.
	for _, ch := range c.snapshotWatchersLocked(key) {
		select {
		case ch <- Event{Type: EventPut, Key: key, Value: copyValue}:
		default:
		}
	}
	return nil
}

func (c *MemoryClient) Delete(ctx context.Context, key string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.data, key)
	for _, ch := range c.snapshotWatchersLocked(key) {
		select {
		case ch <- Event{Type: EventDelete, Key: key}:
		default:
		}
	}
	return nil
}

func (c *MemoryClient) Watch(ctx context.Context, prefix string) (<-chan Event, error) {
	if prefix == "" {
		return nil, errors.New("prefix is required")
	}
	out := make(chan Event, 16)
	c.mu.Lock()
	if c.watchers[prefix] == nil {
		c.watchers[prefix] = make(map[chan Event]struct{})
	}
	c.watchers[prefix][out] = struct{}{}
	c.mu.Unlock()
	go func() {
		<-ctx.Done()
		c.mu.Lock()
		delete(c.watchers[prefix], out)
		close(out)
		c.mu.Unlock()
	}()
	return out, nil
}

func (c *MemoryClient) List(ctx context.Context, prefix string) (map[string][]byte, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	items := make(map[string][]byte)
	for key, value := range c.data {
		if strings.HasPrefix(key, prefix) {
			items[key] = append([]byte(nil), value...)
		}
	}
	return items, nil
}

func (c *MemoryClient) Snapshot() map[string][]byte {
	c.mu.RLock()
	defer c.mu.RUnlock()
	snapshot := make(map[string][]byte, len(c.data))
	for key, value := range c.data {
		snapshot[key] = append([]byte(nil), value...)
	}
	return snapshot
}

func (c *MemoryClient) snapshotWatchersLocked(key string) []chan Event {
	var watchers []chan Event
	for prefix, set := range c.watchers {
		if strings.HasPrefix(key, prefix) {
			for ch := range set {
				watchers = append(watchers, ch)
			}
		}
	}
	return watchers
}
