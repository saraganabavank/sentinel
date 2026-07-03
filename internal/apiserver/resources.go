package apiserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/example/sentinel/internal/resource"
	"github.com/example/sentinel/internal/storage"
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
		},
		{
			plural: "tools",
			kind:   "Tool",
			list:   func(ctx context.Context) (any, error) { return store.ListTools(ctx) },
			get:    func(ctx context.Context, name string) (any, error) { return store.GetTool(ctx, name) },
			apply: func(ctx context.Context, data []byte) (any, error) {
				return applyResource(ctx, data, store.GetTool, store.PutTool,
					func(o *resource.Tool) string { return o.Metadata.Name },
					func(o *resource.Tool) *resource.Status { return &o.Status },
					func(o *resource.Tool) *resource.ObjectMeta { return &o.Metadata })
			},
			delete: store.DeleteTool,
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
		},
	}
}

// newSecretApplyEndpoint is deliberately NOT part of newResourceEndpoints:
// it's registered only into the apply Kind-dispatch map, never into the
// GET/DELETE route loop, so there is no way to read a Secret's plaintext
// Data back out over HTTP — only write it.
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
