package rbac

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/saraganabavank/sentinel/internal/auth"
	"github.com/saraganabavank/sentinel/internal/storage"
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

// MemoryAuthorizer authorizes an identity two ways, either being enough:
//
//   - roles: a flat set of role names kept in sync by PolicyController
//     (SetRoles) from every Policy's Spec.Role -- this is the legacy path,
//     checked against identity.Roles, the JWT's own embedded claim. Kept for
//     the bootstrap-admin token flow (--client-config.roles), which has no
//     ServiceAccount/PolicyBinding behind it.
//   - store: a live PolicyBinding lookup, resolved fresh from etcd on every
//     call rather than cached -- identity.Subject is treated as a
//     ServiceAccount name, and access is granted if any PolicyBinding
//     currently references it and points at a Policy that still exists.
//     This is what makes revocation instant: deleting a PolicyBinding denies
//     the very next request, not just once its JWT expires.
type MemoryAuthorizer struct {
	mu    sync.RWMutex
	roles map[string]struct{}
	store *storage.TypedStore
}

func NewMemoryAuthorizer(store *storage.TypedStore, roles []string) *MemoryAuthorizer {
	allowed := make(map[string]struct{}, len(roles))
	for _, role := range roles {
		allowed[strings.ToLower(strings.TrimSpace(role))] = struct{}{}
	}
	return &MemoryAuthorizer{roles: allowed, store: store}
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
	if a.hasKnownRole(identity.Roles) {
		return nil
	}
	if a.store != nil {
		_, ok, err := a.resolveBoundRole(ctx, identity.Subject)
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
	}
	return fmt.Errorf("identity %q has no authorized role for action %q", identity.Subject, action)
}

// ResolveRole is the mTLS-identity counterpart to identity.Roles[0]
// (AuthHandler.Handle's own way of picking a Request.Role for the JWT
// path, see internal/admission/handlers.go): a client-certificate identity
// carries no Roles claim at all -- the whole point of the binding model is
// that access comes from PolicyBinding, not something embedded in the
// credential -- so PolicyHandler (which needs Request.Role to look up the
// matching Policy) has nothing to read otherwise. Returns "" if subject has
// no active PolicyBinding pointing at a Policy that still exists, or if
// this authorizer has no store (nothing to resolve against).
func (a *MemoryAuthorizer) ResolveRole(ctx context.Context, subject string) string {
	if a.store == nil {
		return ""
	}
	role, ok, err := a.resolveBoundRole(ctx, subject)
	if err != nil || !ok {
		return ""
	}
	return role
}

func (a *MemoryAuthorizer) hasKnownRole(roles []string) bool {
	if len(roles) == 0 {
		return false
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, role := range roles {
		if _, ok := a.roles[strings.ToLower(strings.TrimSpace(role))]; ok {
			return true
		}
	}
	return false
}

// resolveBoundRole is the live-lookup path -- see MemoryAuthorizer's doc
// comment. It re-lists PolicyBindings on every call rather than caching
// them, so a binding's deletion takes effect on the very next request.
// Returns the bound Policy's Spec.Role and ok=true for the first
// PolicyBinding found that references subject and points at a Policy that
// still exists.
func (a *MemoryAuthorizer) resolveBoundRole(ctx context.Context, subject string) (role string, ok bool, err error) {
	bindings, err := a.store.ListPolicyBindings(ctx)
	if err != nil {
		return "", false, fmt.Errorf("list policy bindings: %w", err)
	}
	for _, binding := range bindings {
		if binding.Spec.ServiceAccount != subject {
			continue
		}
		if policy, err := a.store.GetPolicy(ctx, binding.Spec.Policy); err == nil {
			return policy.Spec.Role, true, nil
		}
	}
	return "", false, nil
}
