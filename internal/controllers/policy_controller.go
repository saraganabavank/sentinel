package controllers

import (
	"context"
	"time"

	"go.uber.org/zap"

	"github.com/saraganabavank/sentinel/internal/informer"
	"github.com/saraganabavank/sentinel/internal/policy"
	"github.com/saraganabavank/sentinel/internal/resource"
	"github.com/saraganabavank/sentinel/internal/storage"
	"github.com/saraganabavank/sentinel/internal/workqueue"
)

// PolicyReloader is satisfied by policy.MemoryEngine: it lets PolicyController
// push the full policy set into the running admission pipeline without a restart.
type PolicyReloader interface {
	Reload(docs []policy.PolicyDocument)
}

// RoleSetter is satisfied by rbac.MemoryAuthorizer: it lets PolicyController
// keep the authorizer's known-role set in sync with policy-bound roles.
type RoleSetter interface {
	SetRoles(roles []string)
}

// PolicyController watches /sentinel/policies/ and, on any change, reloads the
// full policy set into the RBAC/policy caches used by the admission pipeline.
type PolicyController struct {
	store      *storage.TypedStore
	engine     PolicyReloader
	authorizer RoleSetter
	informer   *informer.Informer[resource.Policy]
	queue      workqueue.Queue
	logger     *zap.Logger
}

func NewPolicyController(store *storage.TypedStore, engine PolicyReloader, authorizer RoleSetter, logger *zap.Logger) *PolicyController {
	queue := workqueue.New()
	nameFunc := func(p *resource.Policy) string { return p.Metadata.Name }
	return &PolicyController{
		store:      store,
		engine:     engine,
		authorizer: authorizer,
		informer:   informer.New(store.ListPolicies, store.WatchPolicies, nameFunc, defaultResyncPeriod, queue, logger),
		queue:      queue,
		logger:     logger,
	}
}

func (c *PolicyController) Run(ctx context.Context) error {
	informerErr := make(chan error, 1)
	go func() { informerErr <- c.informer.Run(ctx) }()
	runWorkers(ctx, 1, c.queue, c.Reconcile, c.logger)
	return <-informerErr
}

// Reconcile ignores which specific policy key fired and always reloads the
// full set from the local cache, since the policy/RBAC engines take a
// complete policy set rather than a per-role delta.
func (c *PolicyController) Reconcile(ctx context.Context, key string) error {
	policies := c.informer.List()
	docs := make([]policy.PolicyDocument, 0, len(policies))
	roles := make([]string, 0, len(policies))
	for _, p := range policies {
		access := make([]policy.DataSourceAccess, 0, len(p.Spec.AllowedDataSources))
		for _, ds := range p.Spec.AllowedDataSources {
			access = append(access, policy.DataSourceAccess{
				Name:         ds.Name,
				AllowedTools: append([]string(nil), ds.AllowedTools...),
				DeniedTools:  append([]string(nil), ds.DeniedTools...),
			})
		}
		docs = append(docs, policy.PolicyDocument{
			Role:               p.Spec.Role,
			AllowedDataSources: access,
		})
		roles = append(roles, p.Spec.Role)
		c.setPhase(ctx, p, resource.PhaseReady, "Loaded", "policy is active in the RBAC cache")
	}
	if c.engine != nil {
		c.engine.Reload(docs)
	}
	if c.authorizer != nil {
		c.authorizer.SetRoles(roles)
	}
	return nil
}

func (c *PolicyController) setPhase(ctx context.Context, p *resource.Policy, phase resource.Phase, reason, message string) {
	if statusUnchanged(p.Status, phase, reason) {
		return
	}
	p.Status.Phase = phase
	p.Status.Conditions = append(p.Status.Conditions, resource.Condition{
		Type:               "Ready",
		Status:             conditionStatusFor(phase),
		Reason:             reason,
		Message:            message,
		LastTransitionTime: time.Now().UTC(),
	})
	if err := c.store.PutPolicy(ctx, p); err != nil && c.logger != nil {
		c.logger.Error("failed to persist policy status", zap.String("policy", p.Metadata.Name), zap.Error(err))
	}
}
