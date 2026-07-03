package secrets

import "context"

// TODO: rotate and rehydrate credentials for providers, datasources, and tools.

type Reference struct {
	Name string
}

type Manager interface {
	Get(ctx context.Context, ref Reference) ([]byte, error)
	Rotate(ctx context.Context, ref Reference) error
	Invalidate(ctx context.Context, ref Reference) error
}
