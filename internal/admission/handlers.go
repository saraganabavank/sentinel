package admission

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/saraganabavank/sentinel/internal/auth"
	"github.com/saraganabavank/sentinel/internal/masking"
	"github.com/saraganabavank/sentinel/internal/policy"
	"github.com/saraganabavank/sentinel/internal/rbac"
)

type AuthHandler struct {
	validator auth.Validator
}

func NewAuthHandler(validator auth.Validator) *AuthHandler {
	return &AuthHandler{validator: validator}
}

func (h *AuthHandler) Name() string { return "authentication" }

func (h *AuthHandler) Handle(ctx context.Context, req *Request) (*Request, error) {
	if req == nil {
		return nil, errors.New("request is nil")
	}
	if req.Identity.Subject != "" {
		// Identity was already resolved upstream of the admission chain --
		// e.g. HTTPServer.handleAsk deriving it from a verified mTLS client
		// certificate (see HTTPServer.authenticate) when TLS is mandatory.
		// There's no JWT to validate in that mode at all.
		return req, nil
	}
	if h.validator == nil {
		return nil, errors.New("validator is nil")
	}
	identity, err := h.validator.ValidateJWT(ctx, req.Token)
	if err != nil {
		return nil, err
	}
	req.Identity = *identity
	req.User = identity.Subject
	if req.Tenant == "" {
		req.Tenant = identity.Tenant
	}
	if req.Role == "" && len(identity.Roles) > 0 {
		req.Role = identity.Roles[0]
	}
	if req.Metadata == nil {
		req.Metadata = make(map[string]any)
	}
	req.Metadata["identity"] = identity.Claims
	return req, nil
}

type AuthorizationHandler struct {
	authorizer rbac.Authorizer
}

func NewAuthorizationHandler(authorizer rbac.Authorizer) *AuthorizationHandler {
	return &AuthorizationHandler{authorizer: authorizer}
}

func (h *AuthorizationHandler) Name() string { return "authorization" }

// roleResolver is satisfied by rbac.MemoryAuthorizer's ResolveRole -- an
// optional capability (not part of the rbac.Authorizer interface itself,
// to avoid forcing every Authorizer implementation to have an opinion
// about PolicyBinding) that lets AuthorizationHandler fill in Request.Role
// for an mTLS identity, which carries no Roles claim to read (see
// AuthHandler.Handle's identity.Roles[0] a few lines up, the JWT-only
// equivalent).
type roleResolver interface {
	ResolveRole(ctx context.Context, subject string) string
}

func (h *AuthorizationHandler) Handle(ctx context.Context, req *Request) (*Request, error) {
	if h.authorizer == nil {
		return nil, errors.New("authorizer is nil")
	}
	if err := h.authorizer.Authorize(ctx, req.Identity, "ask", "query"); err != nil {
		return nil, err
	}
	if req.Role == "" {
		if resolver, ok := h.authorizer.(roleResolver); ok {
			req.Role = resolver.ResolveRole(ctx, req.Identity.Subject)
		}
	}
	return req, nil
}

type PolicyHandler struct {
	engine policy.Engine
}

func NewPolicyHandler(engine policy.Engine) *PolicyHandler {
	return &PolicyHandler{engine: engine}
}

func (h *PolicyHandler) Name() string { return "policy" }

func (h *PolicyHandler) Handle(ctx context.Context, req *Request) (*Request, error) {
	if h.engine == nil {
		return nil, errors.New("policy engine is nil")
	}
	// datasource is unknown at admission time — the planner hasn't run yet,
	// so it hasn't picked a tool/datasource. This is the coarse "does this
	// role have any policy at all" gate; real per-tool-per-datasource
	// enforcement happens later in dataplane.PolicyPermissionEngine.
	decision, err := h.engine.Evaluate(ctx, req.Role, "", "ask", map[string]any{"input": req.Input})
	if err != nil {
		return nil, err
	}
	if !decision.Allowed {
		return nil, fmt.Errorf("policy denied request: %s", decision.Reason)
	}
	req.Metadata["policy_reason"] = decision.Reason
	return req, nil
}

type RateLimiter interface {
	Allow(key string) bool
}

type MemoryRateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	buckets map[string]*rateBucket
}

type rateBucket struct {
	count int
	start time.Time
}

func NewMemoryRateLimiter(limit int, window time.Duration) *MemoryRateLimiter {
	if limit <= 0 {
		limit = 60
	}
	if window <= 0 {
		window = time.Minute
	}
	return &MemoryRateLimiter{limit: limit, window: window, buckets: make(map[string]*rateBucket)}
}

func (l *MemoryRateLimiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now().UTC()
	bucket := l.buckets[key]
	if bucket == nil || now.Sub(bucket.start) >= l.window {
		l.buckets[key] = &rateBucket{count: 1, start: now}
		return true
	}
	if bucket.count >= l.limit {
		return false
	}
	bucket.count++
	return true
}

type RateLimitHandler struct {
	limiter RateLimiter
}

func NewRateLimitHandler(limiter RateLimiter) *RateLimitHandler {
	return &RateLimitHandler{limiter: limiter}
}

func (h *RateLimitHandler) Name() string { return "rate-limit" }

func (h *RateLimitHandler) Handle(ctx context.Context, req *Request) (*Request, error) {
	if h.limiter == nil {
		return nil, errors.New("rate limiter is nil")
	}
	key := strings.ToLower(req.Tenant + ":" + req.User + ":" + req.Role)
	if !h.limiter.Allow(key) {
		return nil, fmt.Errorf("rate limit exceeded for %s", key)
	}
	return req, nil
}

type PIIScannerHandler struct {
	accountNumberPattern *regexp.Regexp
	ssnPattern           *regexp.Regexp
}

func NewPIIScannerHandler() *PIIScannerHandler {
	return &PIIScannerHandler{
		accountNumberPattern: regexp.MustCompile(`\b\d{6,}\b`),
		ssnPattern:           regexp.MustCompile(`\b\d{3}-?\d{2}-?\d{4}\b`),
	}
}

func (h *PIIScannerHandler) Name() string { return "pii-scan" }

func (h *PIIScannerHandler) Handle(ctx context.Context, req *Request) (*Request, error) {
	if req.Metadata == nil {
		req.Metadata = make(map[string]any)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	detected := make([]string, 0, 2)
	if h.accountNumberPattern.MatchString(req.Input) {
		detected = append(detected, "account_number")
	}
	if h.ssnPattern.MatchString(req.Input) {
		detected = append(detected, "ssn")
	}
	req.Metadata["pii_detected"] = len(detected) > 0
	req.Metadata["pii_fields"] = detected
	return req, nil
}

type PromptBuilderHandler struct {
	masker masking.Engine
	tools  []string
}

func NewPromptBuilderHandler(masker masking.Engine, tools []string) *PromptBuilderHandler {
	copyTools := make([]string, len(tools))
	copy(copyTools, tools)
	return &PromptBuilderHandler{masker: masker, tools: copyTools}
}

func (h *PromptBuilderHandler) Name() string { return "prompt-builder" }

func (h *PromptBuilderHandler) Handle(ctx context.Context, req *Request) (*Request, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	maskedInput, masked := masking.MaskText(req.Role, req.Input)
	req.Masked = masked
	if req.Metadata == nil {
		req.Metadata = make(map[string]any)
	}
	req.PreparedPrompt = fmt.Sprintf(
		"You are Sentinel's planner. Choose exactly one tool from [%s] and provide JSON arguments only. User request: %s",
		strings.Join(h.tools, ", "),
		maskedInput,
	)
	req.Metadata["prepared_prompt"] = req.PreparedPrompt
	return req, nil
}
