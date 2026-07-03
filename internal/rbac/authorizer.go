package rbac

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/example/sentinel/internal/auth"
)

// TODO: implement deterministic authorization and cache-backed permission checks.

type Permission struct {
	Role     string
	Action   string
	Resource string
	Effect   string
}

type Authorizer interface {
	Authorize(ctx context.Context, identity auth.Identity, action string, resource string) error
}

type MemoryAuthorizer struct {
	mu     sync.RWMutex
	roles  map[string]struct{}
	action string
}

func NewMemoryAuthorizer(roles []string) *MemoryAuthorizer {
	allowed := make(map[string]struct{}, len(roles))
	for _, role := range roles {
		allowed[strings.ToLower(strings.TrimSpace(role))] = struct{}{}
	}
	return &MemoryAuthorizer{roles: allowed}
}

// SetRoles atomically replaces the set of roles with an authorized binding,
// letting PolicyController push etcd changes into the running authorizer
// without a process restart.
func (a *MemoryAuthorizer) SetRoles(roles []string) {
	allowed := make(map[string]struct{}, len(roles))
	for _, role := range roles {
		allowed[strings.ToLower(strings.TrimSpace(role))] = struct{}{}
	}
	a.mu.Lock()
	a.roles = allowed
	a.mu.Unlock()
}

func (a *MemoryAuthorizer) Authorize(ctx context.Context, identity auth.Identity, action string, resource string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if identity.Subject == "" {
		return errors.New("identity subject is required")
	}
	if len(identity.Roles) == 0 {
		return errors.New("identity has no roles")
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, role := range identity.Roles {
		if _, ok := a.roles[strings.ToLower(strings.TrimSpace(role))]; ok {
			_ = action
			_ = resource
			return nil
		}
	}
	return fmt.Errorf("identity %q has no authorized role for action %q", identity.Subject, action)
}
