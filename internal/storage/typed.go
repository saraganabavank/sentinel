// Package storage contains typed etcd key helpers and storage wrappers for Sentinel.
package storage

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/example/sentinel/internal/resource"
)

type WatchEvent[T any] struct {
	Type   EventType
	Key    string
	Object *T
}

type TypedStore struct {
	client Client
}

func NewTypedStore(client Client) *TypedStore {
	return &TypedStore{client: client}
}

func (s *TypedStore) GetUser(ctx context.Context, name string) (*resource.User, error) {
	return getTyped[resource.User](ctx, s.client, UserKey(name))
}

func (s *TypedStore) PutUser(ctx context.Context, obj *resource.User) error {
	return putTyped(ctx, s.client, UserKey(obj.Metadata.Name), obj)
}

func (s *TypedStore) DeleteUser(ctx context.Context, name string) error {
	return s.client.Delete(ctx, UserKey(name))
}

func (s *TypedStore) WatchUsers(ctx context.Context) (<-chan WatchEvent[resource.User], error) {
	return watchTyped[resource.User](ctx, s.client, UsersPrefix)
}

func (s *TypedStore) GetRole(ctx context.Context, name string) (*resource.Role, error) {
	return getTyped[resource.Role](ctx, s.client, RoleKey(name))
}

func (s *TypedStore) PutRole(ctx context.Context, obj *resource.Role) error {
	return putTyped(ctx, s.client, RoleKey(obj.Metadata.Name), obj)
}

func (s *TypedStore) DeleteRole(ctx context.Context, name string) error {
	return s.client.Delete(ctx, RoleKey(name))
}

func (s *TypedStore) WatchRoles(ctx context.Context) (<-chan WatchEvent[resource.Role], error) {
	return watchTyped[resource.Role](ctx, s.client, RolesPrefix)
}

func (s *TypedStore) GetPolicy(ctx context.Context, name string) (*resource.Policy, error) {
	return getTyped[resource.Policy](ctx, s.client, PolicyKey(name))
}

func (s *TypedStore) PutPolicy(ctx context.Context, obj *resource.Policy) error {
	return putTyped(ctx, s.client, PolicyKey(obj.Metadata.Name), obj)
}

func (s *TypedStore) DeletePolicy(ctx context.Context, name string) error {
	return s.client.Delete(ctx, PolicyKey(name))
}

func (s *TypedStore) WatchPolicies(ctx context.Context) (<-chan WatchEvent[resource.Policy], error) {
	return watchTyped[resource.Policy](ctx, s.client, PoliciesPrefix)
}

func (s *TypedStore) ListPolicies(ctx context.Context) ([]*resource.Policy, error) {
	return listTyped[resource.Policy](ctx, s.client, PoliciesPrefix)
}

func (s *TypedStore) GetLLMProvider(ctx context.Context, name string) (*resource.LLMProvider, error) {
	return getTyped[resource.LLMProvider](ctx, s.client, ProviderKey(name))
}

func (s *TypedStore) PutLLMProvider(ctx context.Context, obj *resource.LLMProvider) error {
	return putTyped(ctx, s.client, ProviderKey(obj.Metadata.Name), obj)
}

func (s *TypedStore) DeleteLLMProvider(ctx context.Context, name string) error {
	return s.client.Delete(ctx, ProviderKey(name))
}

func (s *TypedStore) WatchLLMProviders(ctx context.Context) (<-chan WatchEvent[resource.LLMProvider], error) {
	return watchTyped[resource.LLMProvider](ctx, s.client, ProvidersPrefix)
}

func (s *TypedStore) ListLLMProviders(ctx context.Context) ([]*resource.LLMProvider, error) {
	return listTyped[resource.LLMProvider](ctx, s.client, ProvidersPrefix)
}

func (s *TypedStore) GetDataSource(ctx context.Context, name string) (*resource.DataSource, error) {
	return getTyped[resource.DataSource](ctx, s.client, DatasourceKey(name))
}

func (s *TypedStore) PutDataSource(ctx context.Context, obj *resource.DataSource) error {
	return putTyped(ctx, s.client, DatasourceKey(obj.Metadata.Name), obj)
}

func (s *TypedStore) DeleteDataSource(ctx context.Context, name string) error {
	return s.client.Delete(ctx, DatasourceKey(name))
}

func (s *TypedStore) WatchDataSources(ctx context.Context) (<-chan WatchEvent[resource.DataSource], error) {
	return watchTyped[resource.DataSource](ctx, s.client, DatasourcesPrefix)
}

func (s *TypedStore) ListDataSources(ctx context.Context) ([]*resource.DataSource, error) {
	return listTyped[resource.DataSource](ctx, s.client, DatasourcesPrefix)
}

func (s *TypedStore) GetTool(ctx context.Context, name string) (*resource.Tool, error) {
	return getTyped[resource.Tool](ctx, s.client, ToolKey(name))
}

func (s *TypedStore) PutTool(ctx context.Context, obj *resource.Tool) error {
	return putTyped(ctx, s.client, ToolKey(obj.Metadata.Name), obj)
}

func (s *TypedStore) DeleteTool(ctx context.Context, name string) error {
	return s.client.Delete(ctx, ToolKey(name))
}

func (s *TypedStore) WatchTools(ctx context.Context) (<-chan WatchEvent[resource.Tool], error) {
	return watchTyped[resource.Tool](ctx, s.client, ToolsPrefix)
}

func (s *TypedStore) ListTools(ctx context.Context) ([]*resource.Tool, error) {
	return listTyped[resource.Tool](ctx, s.client, ToolsPrefix)
}

func (s *TypedStore) GetSecret(ctx context.Context, name string) (*resource.Secret, error) {
	return getTyped[resource.Secret](ctx, s.client, SecretKey(name))
}

func (s *TypedStore) PutSecret(ctx context.Context, obj *resource.Secret) error {
	return putTyped(ctx, s.client, SecretKey(obj.Metadata.Name), obj)
}

func (s *TypedStore) DeleteSecret(ctx context.Context, name string) error {
	return s.client.Delete(ctx, SecretKey(name))
}

func (s *TypedStore) WatchSecrets(ctx context.Context) (<-chan WatchEvent[resource.Secret], error) {
	return watchTyped[resource.Secret](ctx, s.client, SecretsPrefix)
}

func (s *TypedStore) ListSecrets(ctx context.Context) ([]*resource.Secret, error) {
	return listTyped[resource.Secret](ctx, s.client, SecretsPrefix)
}

func (s *TypedStore) GetPIIPolicy(ctx context.Context, name string) (*resource.PIIPolicy, error) {
	return getTyped[resource.PIIPolicy](ctx, s.client, PIIPolicyKey(name))
}

func (s *TypedStore) PutPIIPolicy(ctx context.Context, obj *resource.PIIPolicy) error {
	return putTyped(ctx, s.client, PIIPolicyKey(obj.Metadata.Name), obj)
}

func (s *TypedStore) DeletePIIPolicy(ctx context.Context, name string) error {
	return s.client.Delete(ctx, PIIPolicyKey(name))
}

func (s *TypedStore) WatchPIIPolicies(ctx context.Context) (<-chan WatchEvent[resource.PIIPolicy], error) {
	return watchTyped[resource.PIIPolicy](ctx, s.client, PIIPoliciesPrefix)
}

func (s *TypedStore) ListPIIPolicies(ctx context.Context) ([]*resource.PIIPolicy, error) {
	return listTyped[resource.PIIPolicy](ctx, s.client, PIIPoliciesPrefix)
}

func (s *TypedStore) GetAuditRecord(ctx context.Context, tenant, date, timestamp, id string) (*resource.AuditRecord, error) {
	return getTyped[resource.AuditRecord](ctx, s.client, AuditKey(tenant, date, timestamp, id))
}

func (s *TypedStore) PutAuditRecord(ctx context.Context, obj *resource.AuditRecord) error {
	tenant := obj.Spec.Tenant
	if tenant == "" {
		tenant = obj.Metadata.Namespace
	}
	key := AuditKey(tenant, obj.Spec.Date, obj.Spec.Timestamp, obj.Metadata.Name)
	return putTyped(ctx, s.client, key, obj)
}

func (s *TypedStore) DeleteAuditRecord(ctx context.Context, tenant, date, timestamp, id string) error {
	return s.client.Delete(ctx, AuditKey(tenant, date, timestamp, id))
}

func (s *TypedStore) WatchAuditRecords(ctx context.Context, tenant string) (<-chan WatchEvent[resource.AuditRecord], error) {
	return watchTyped[resource.AuditRecord](ctx, s.client, AuditTenantPrefix(tenant))
}

// ListAuditRecords returns audit records under the given tenant, or across
// every tenant if tenant is empty.
func (s *TypedStore) ListAuditRecords(ctx context.Context, tenant string) ([]*resource.AuditRecord, error) {
	prefix := AuditPrefix
	if tenant != "" {
		prefix = AuditTenantPrefix(tenant)
	}
	return listTyped[resource.AuditRecord](ctx, s.client, prefix)
}

func getTyped[T any](ctx context.Context, client Client, key string) (*T, error) {
	raw, err := client.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	return &value, nil
}

func putTyped[T any](ctx context.Context, client Client, key string, value *T) error {
	if value == nil {
		return fmt.Errorf("value for key %q is nil", key)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return client.Put(ctx, key, raw)
}

func listTyped[T any](ctx context.Context, client Client, prefix string) ([]*T, error) {
	raw, err := client.List(ctx, prefix)
	if err != nil {
		return nil, err
	}
	items := make([]*T, 0, len(raw))
	for _, value := range raw {
		var item T
		if err := json.Unmarshal(value, &item); err != nil {
			return nil, err
		}
		items = append(items, &item)
	}
	return items, nil
}

func watchTyped[T any](ctx context.Context, client Client, prefix string) (<-chan WatchEvent[T], error) {
	rawEvents, err := client.Watch(ctx, prefix)
	if err != nil {
		return nil, err
	}
	out := make(chan WatchEvent[T], 16)
	go func() {
		defer close(out)
		for event := range rawEvents {
			result := WatchEvent[T]{Type: event.Type, Key: event.Key}
			if event.Type == EventPut && len(event.Value) > 0 {
				var value T
				if err := json.Unmarshal(event.Value, &value); err != nil {
					continue
				}
				result.Object = &value
			}
			select {
			case out <- result:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, nil
}
