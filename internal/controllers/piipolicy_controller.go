package controllers

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/saraganabavank/sentinel/internal/informer"
	"github.com/saraganabavank/sentinel/internal/pii"
	"github.com/saraganabavank/sentinel/internal/resource"
	"github.com/saraganabavank/sentinel/internal/storage"
	"github.com/saraganabavank/sentinel/internal/workqueue"
)

// PIIReloader is satisfied by pii.MemoryEngine: it lets PIIPolicyController
// push the merged rule set into the running tokenizer/masking layers
// without a restart, mirroring PolicyReloader for RBAC.
type PIIReloader interface {
	Reload(docs []pii.Document)
}

// PIIPolicyController watches /sentinel/piipolicies/ and, on any change,
// recompiles every resource's rules and reloads the merged set into the
// active pii.MemoryEngine. A resource with any invalid rule is marked
// Degraded and contributes zero rules — fail closed on the whole resource
// rather than silently applying only the rules that happened to compile.
type PIIPolicyController struct {
	store    *storage.TypedStore
	engine   PIIReloader
	informer *informer.Informer[resource.PIIPolicy]
	queue    workqueue.Queue
	logger   *zap.Logger
}

func NewPIIPolicyController(store *storage.TypedStore, engine PIIReloader, logger *zap.Logger) *PIIPolicyController {
	queue := workqueue.New()
	nameFunc := func(p *resource.PIIPolicy) string { return p.Metadata.Name }
	return &PIIPolicyController{
		store:    store,
		engine:   engine,
		informer: informer.New(store.ListPIIPolicies, store.WatchPIIPolicies, nameFunc, defaultResyncPeriod, queue, logger),
		queue:    queue,
		logger:   logger,
	}
}

func (c *PIIPolicyController) Run(ctx context.Context) error {
	informerErr := make(chan error, 1)
	go func() { informerErr <- c.informer.Run(ctx) }()
	runWorkers(ctx, 1, c.queue, c.Reconcile, c.logger)
	return <-informerErr
}

// Reconcile ignores which specific key fired and always reloads the full
// set from the local cache, the same "engine takes a complete set, not a
// delta" contract PolicyController uses for RBAC.
func (c *PIIPolicyController) Reconcile(ctx context.Context, key string) error {
	policies := c.informer.List()
	docs := make([]pii.Document, 0, len(policies))
	for _, p := range policies {
		rules, err := compilePIIRules(p.Spec.Rules)
		if err != nil {
			c.setPhase(ctx, p, resource.PhaseDegraded, "InvalidRule", err.Error())
			continue
		}
		docs = append(docs, pii.Document{Name: p.Metadata.Name, Rules: rules})
		c.setPhase(ctx, p, resource.PhaseReady, "Loaded", "policy is active in the PII engine")
	}
	if c.engine != nil {
		c.engine.Reload(docs)
	}
	return nil
}

func compilePIIRules(specs []resource.PIIRule) ([]pii.Rule, error) {
	rules := make([]pii.Rule, 0, len(specs))
	for _, spec := range specs {
		name := strings.TrimSpace(spec.Name)
		if name == "" {
			return nil, fmt.Errorf("rule missing name")
		}
		action := pii.ActionType(strings.ToUpper(strings.TrimSpace(spec.Action)))
		switch action {
		case pii.ActionRedact, pii.ActionMask, pii.ActionHash:
		default:
			return nil, fmt.Errorf("rule %q: unknown action %q (expected REDACT, MASK, or HASH)", name, spec.Action)
		}

		ruleType := pii.RuleType(strings.ToLower(strings.TrimSpace(spec.Type)))
		switch ruleType {
		case pii.RuleRegex, pii.RuleRegexLuhn:
			pattern, err := regexp.Compile(spec.Pattern)
			if err != nil {
				return nil, fmt.Errorf("rule %q: invalid pattern: %w", name, err)
			}
			rules = append(rules, pii.Rule{
				Name:        name,
				Type:        ruleType,
				Pattern:     pattern,
				Action:      action,
				MaskChar:    spec.MaskChar,
				PreserveEnd: spec.PreserveEnd,
			})
		case pii.RuleML:
			label := strings.TrimSpace(spec.Label)
			if label == "" {
				return nil, fmt.Errorf("rule %q: type %q requires a non-empty label", name, pii.RuleML)
			}
			minScore := spec.MinScore
			if minScore == 0 {
				minScore = pii.DefaultMLMinScore
			}
			if minScore < 0 || minScore > 1 {
				return nil, fmt.Errorf("rule %q: minScore %v must be between 0 and 1", name, spec.MinScore)
			}
			rules = append(rules, pii.Rule{
				Name:        name,
				Type:        ruleType,
				Label:       label,
				MinScore:    minScore,
				Action:      action,
				MaskChar:    spec.MaskChar,
				PreserveEnd: spec.PreserveEnd,
			})
		default:
			return nil, fmt.Errorf("rule %q: unknown type %q (expected %q, %q, or %q)", name, spec.Type, pii.RuleRegex, pii.RuleRegexLuhn, pii.RuleML)
		}
	}
	return rules, nil
}

func (c *PIIPolicyController) setPhase(ctx context.Context, p *resource.PIIPolicy, phase resource.Phase, reason, message string) {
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
	if err := c.store.PutPIIPolicy(ctx, p); err != nil && c.logger != nil {
		c.logger.Error("failed to persist piipolicy status", zap.String("piipolicy", p.Metadata.Name), zap.Error(err))
	}
}
