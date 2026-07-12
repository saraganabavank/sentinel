package admission

import (
	"context"

	"github.com/saraganabavank/sentinel/internal/auth"
)

// Request is the admission-pipeline request envelope.
type Request struct {
	ID             string
	Tenant         string
	User           string
	Role           string
	Token          string
	Input          string
	Provider       string
	PreparedPrompt string
	Identity       auth.Identity
	Metadata       map[string]any
	Masked         bool
	Approved       bool
}

type AdmissionHandler interface {
	Handle(ctx context.Context, req *Request) (*Request, error)
	Name() string
}

type Chain struct {
	handlers []AdmissionHandler
}

func NewChain(handlers ...AdmissionHandler) *Chain {
	copyHandlers := make([]AdmissionHandler, len(handlers))
	copy(copyHandlers, handlers)
	return &Chain{handlers: copyHandlers}
}

func (c *Chain) Handle(ctx context.Context, req *Request) (*Request, error) {
	current := req
	var err error
	for _, handler := range c.handlers {
		current, err = handler.Handle(ctx, current)
		if err != nil {
			return nil, err
		}
	}
	return current, nil
}
