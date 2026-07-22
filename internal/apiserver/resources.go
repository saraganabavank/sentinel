package apiserver

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/saraganabavank/sentinel/internal/resource"
	"github.com/saraganabavank/sentinel/internal/storage"
)

// resourceEndpoint binds one resource Kind ("LLMProvider") to its plural
// route segment ("providers") and the typed storage operations backing it,
// so a single set of HTTP handlers can serve every kind generically.
type resourceEndpoint struct {
	plural string
	kind   string
	list   func(ctx context.Context) (any, error)
	get    func(ctx context.Context, name string) (any, error)
	apply  func(ctx context.Context, data []byte) (any, error)
	delete func(ctx context.Context, name string) error
	watch  func(ctx context.Context) (<-chan watchEvent, error)
}

// watchEvent is the shape streamed (one JSON object per line) by
// GET /v1/{plural}?watch=true — a normalized, ndjson-friendly view of
// storage.WatchEvent[T]. Type is the underlying storage.EventType
// ("put"/"delete"); Name is always set (extracted from the storage key),
// since it's the only way to know which resource a delete refers to once
// Object is nil (there is no content to unmarshal from a tombstone).
type watchEvent struct {
	Type   string `json:"type"`
	Name   string `json:"name"`
	Object any    `json:"object"`
}

// watchClosure adapts a typed storage.TypedStore.WatchXxx method (returning
// <-chan storage.WatchEvent[T]) into the type-erased shape resourceEndpoint
// needs, the same way list/get/apply are adapted above.
func watchClosure[T any](fn func(ctx context.Context) (<-chan storage.WatchEvent[T], error)) func(ctx context.Context) (<-chan watchEvent, error) {
	return func(ctx context.Context) (<-chan watchEvent, error) {
		events, err := fn(ctx)
		if err != nil {
			return nil, err
		}
		out := make(chan watchEvent)
		go func() {
			defer close(out)
			for e := range events {
				select {
				case out <- watchEvent{Type: string(e.Type), Name: path.Base(e.Key), Object: e.Object}:
				case <-ctx.Done():
					return
				}
			}
		}()
		return out, nil
	}
}

func newResourceEndpoints(store *storage.TypedStore) []resourceEndpoint {
	return []resourceEndpoint{
		{
			plural: "providers",
			kind:   "LLMProvider",
			list:   func(ctx context.Context) (any, error) { return store.ListLLMProviders(ctx) },
			get:    func(ctx context.Context, name string) (any, error) { return store.GetLLMProvider(ctx, name) },
			apply: func(ctx context.Context, data []byte) (any, error) {
				return applyResource(ctx, data, store.GetLLMProvider, store.PutLLMProvider,
					func(o *resource.LLMProvider) string { return o.Metadata.Name },
					func(o *resource.LLMProvider) *resource.Status { return &o.Status },
					func(o *resource.LLMProvider) *resource.ObjectMeta { return &o.Metadata })
			},
			delete: store.DeleteLLMProvider,
			watch:  watchClosure(store.WatchLLMProviders),
		},
		{
			plural: "datasources",
			kind:   "DataSource",
			list:   func(ctx context.Context) (any, error) { return store.ListDataSources(ctx) },
			get:    func(ctx context.Context, name string) (any, error) { return store.GetDataSource(ctx, name) },
			apply: func(ctx context.Context, data []byte) (any, error) {
				return applyResource(ctx, data, store.GetDataSource, store.PutDataSource,
					func(o *resource.DataSource) string { return o.Metadata.Name },
					func(o *resource.DataSource) *resource.Status { return &o.Status },
					func(o *resource.DataSource) *resource.ObjectMeta { return &o.Metadata })
			},
			delete: store.DeleteDataSource,
			watch:  watchClosure(store.WatchDataSources),
		},
		{
			plural: "policies",
			kind:   "Policy",
			list:   func(ctx context.Context) (any, error) { return store.ListPolicies(ctx) },
			get:    func(ctx context.Context, name string) (any, error) { return store.GetPolicy(ctx, name) },
			apply: func(ctx context.Context, data []byte) (any, error) {
				return applyResource(ctx, data, store.GetPolicy, store.PutPolicy,
					func(o *resource.Policy) string { return o.Metadata.Name },
					func(o *resource.Policy) *resource.Status { return &o.Status },
					func(o *resource.Policy) *resource.ObjectMeta { return &o.Metadata })
			},
			delete: store.DeletePolicy,
			watch:  watchClosure(store.WatchPolicies),
		},
		{
			plural: "serviceaccounts",
			kind:   "ServiceAccount",
			list:   func(ctx context.Context) (any, error) { return store.ListServiceAccounts(ctx) },
			get:    func(ctx context.Context, name string) (any, error) { return store.GetServiceAccount(ctx, name) },
			apply: func(ctx context.Context, data []byte) (any, error) {
				return applyResource(ctx, data, store.GetServiceAccount, store.PutServiceAccount,
					func(o *resource.ServiceAccount) string { return o.Metadata.Name },
					func(o *resource.ServiceAccount) *resource.Status { return &o.Status },
					func(o *resource.ServiceAccount) *resource.ObjectMeta { return &o.Metadata })
			},
			delete: store.DeleteServiceAccount,
			watch:  watchClosure(store.WatchServiceAccounts),
		},
		{
			plural: "policybindings",
			kind:   "PolicyBinding",
			list:   func(ctx context.Context) (any, error) { return store.ListPolicyBindings(ctx) },
			get:    func(ctx context.Context, name string) (any, error) { return store.GetPolicyBinding(ctx, name) },
			apply: func(ctx context.Context, data []byte) (any, error) {
				// Reference validation has no existing precedent elsewhere in
				// this file (applyResource itself only checks metadata.name is
				// non-empty) -- a PolicyBinding pointing at a ServiceAccount or
				// Policy that doesn't exist would silently grant nothing ever,
				// so it's worth catching at apply time rather than leaving it
				// as a binding nobody notices is dead.
				var peek struct {
					Spec resource.PolicyBindingSpec `yaml:"spec"`
				}
				if err := yaml.Unmarshal(data, &peek); err != nil {
					return nil, fmt.Errorf("decode resource: %w", err)
				}
				if peek.Spec.ServiceAccount == "" {
					return nil, errors.New("spec.serviceAccount is required")
				}
				if peek.Spec.Policy == "" {
					return nil, errors.New("spec.policy is required")
				}
				if _, err := store.GetServiceAccount(ctx, peek.Spec.ServiceAccount); err != nil {
					return nil, fmt.Errorf("referenced serviceAccount %q not found: %w", peek.Spec.ServiceAccount, err)
				}
				if _, err := store.GetPolicy(ctx, peek.Spec.Policy); err != nil {
					return nil, fmt.Errorf("referenced policy %q not found: %w", peek.Spec.Policy, err)
				}
				return applyResource(ctx, data, store.GetPolicyBinding, store.PutPolicyBinding,
					func(o *resource.PolicyBinding) string { return o.Metadata.Name },
					func(o *resource.PolicyBinding) *resource.Status { return &o.Status },
					func(o *resource.PolicyBinding) *resource.ObjectMeta { return &o.Metadata })
			},
			delete: store.DeletePolicyBinding,
			watch:  watchClosure(store.WatchPolicyBindings),
		},
		{
			plural: "piipolicies",
			kind:   "PIIPolicy",
			list:   func(ctx context.Context) (any, error) { return store.ListPIIPolicies(ctx) },
			get:    func(ctx context.Context, name string) (any, error) { return store.GetPIIPolicy(ctx, name) },
			apply: func(ctx context.Context, data []byte) (any, error) {
				return applyResource(ctx, data, store.GetPIIPolicy, store.PutPIIPolicy,
					func(o *resource.PIIPolicy) string { return o.Metadata.Name },
					func(o *resource.PIIPolicy) *resource.Status { return &o.Status },
					func(o *resource.PIIPolicy) *resource.ObjectMeta { return &o.Metadata })
			},
			delete: store.DeletePIIPolicy,
			watch:  watchClosure(store.WatchPIIPolicies),
		},
		{
			plural: "gitbackups",
			kind:   "GitBackup",
			list:   func(ctx context.Context) (any, error) { return store.ListGitBackups(ctx) },
			get:    func(ctx context.Context, name string) (any, error) { return store.GetGitBackup(ctx, name) },
			apply: func(ctx context.Context, data []byte) (any, error) {
				var peek struct {
					Spec resource.GitBackupSpec `yaml:"spec"`
				}
				if err := yaml.Unmarshal(data, &peek); err != nil {
					return nil, fmt.Errorf("decode resource: %w", err)
				}
				if peek.Spec.RepoURL == "" {
					return nil, errors.New("spec.repoUrl is required")
				}
				return applyResource(ctx, data, store.GetGitBackup, store.PutGitBackup,
					func(o *resource.GitBackup) string { return o.Metadata.Name },
					func(o *resource.GitBackup) *resource.Status { return &o.Status },
					func(o *resource.GitBackup) *resource.ObjectMeta { return &o.Metadata })
			},
			delete: store.DeleteGitBackup,
			watch:  watchClosure(store.WatchGitBackups),
		},
	}
}

// newSecretApplyEndpoint is deliberately NOT part of newResourceEndpoints:
// it's registered only into the apply Kind-dispatch map and its own
// explicit DELETE route (see server.go) — never into the generic GET/DELETE
// route loop newResourceEndpoints' entries share — so there is still no way
// to read a Secret's plaintext Data back out over HTTP, only write or
// delete it.
func newSecretApplyEndpoint(store *storage.TypedStore) resourceEndpoint {
	return resourceEndpoint{
		plural: "secrets",
		kind:   "Secret",
		apply: func(ctx context.Context, data []byte) (any, error) {
			obj, err := applyResource(ctx, data, store.GetSecret, store.PutSecret,
				func(o *resource.Secret) string { return o.Metadata.Name },
				func(o *resource.Secret) *resource.Status { return &o.Status },
				func(o *resource.Secret) *resource.ObjectMeta { return &o.Metadata })
			if err != nil {
				return nil, err
			}
			redacted := *obj
			redacted.Spec.Data = nil
			redacted.Spec.Token = ""
			redacted.Spec.ClientKey = ""
			redacted.Spec.Password = ""
			return &redacted, nil
		},
		delete: store.DeleteSecret,
	}
}

// applyResource decodes a YAML (or JSON, a YAML subset) resource body,
// preserves whatever Status is already stored for that name (clients only
// ever submit apiVersion/kind/metadata/spec, never status) plus its original
// CreationTimestamp (set once, on first apply), and writes it.
func applyResource[T any](
	ctx context.Context,
	data []byte,
	get func(context.Context, string) (*T, error),
	put func(context.Context, *T) error,
	nameOf func(*T) string,
	statusOf func(*T) *resource.Status,
	metaOf func(*T) *resource.ObjectMeta,
) (*T, error) {
	var obj T
	if err := yaml.Unmarshal(data, &obj); err != nil {
		return nil, fmt.Errorf("decode resource: %w", err)
	}
	name := strings.TrimSpace(nameOf(&obj))
	if name == "" {
		return nil, errors.New("metadata.name is required")
	}
	if existing, err := get(ctx, name); err == nil {
		*statusOf(&obj) = *statusOf(existing)
		// A zero CreationTimestamp means the resource was seeded directly
		// (e.g. runtime.Build's default policies) and never went through
		// applyResource before — backfill it now instead of carrying a
		// permanent zero value forward.
		if existingCreated := metaOf(existing).CreationTimestamp; !existingCreated.IsZero() {
			metaOf(&obj).CreationTimestamp = existingCreated
		} else {
			metaOf(&obj).CreationTimestamp = time.Now().UTC()
		}
	} else {
		metaOf(&obj).CreationTimestamp = time.Now().UTC()
	}
	if err := put(ctx, &obj); err != nil {
		return nil, err
	}
	return &obj, nil
}
