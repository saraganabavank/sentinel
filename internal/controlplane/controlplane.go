package controlplane

import "context"

// TODO: hold control-plane-only routing, tenant config, and RBAC cache state.

type TenantRouter interface {
	ResolveTenant(ctx context.Context, tenant string) (string, error)
}

type ConfigManager interface {
	Reload(ctx context.Context) error
	Defaults() map[string]any
}

type CacheInvalidator interface {
	Invalidate(ctx context.Context, key string) error
}
