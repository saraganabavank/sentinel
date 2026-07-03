package controllers

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/example/sentinel/internal/cache"
	"github.com/example/sentinel/internal/informer"
	"github.com/example/sentinel/internal/llm"
	"github.com/example/sentinel/internal/resource"
	"github.com/example/sentinel/internal/storage"
	"github.com/example/sentinel/internal/workqueue"
)

// ProviderController watches /sentinel/providers/, health-checks each
// LLMProvider's endpoint, registers reachable providers in the runtime
// provider cache, and reports Pending -> Connecting -> Ready/AuthenticationFailed.
type ProviderController struct {
	store    *storage.TypedStore
	cache    *cache.ProviderCache
	informer *informer.Informer[resource.LLMProvider]
	queue    workqueue.Queue
	client   *http.Client
	logger   *zap.Logger
}

func NewProviderController(store *storage.TypedStore, providerCache *cache.ProviderCache, logger *zap.Logger) *ProviderController {
	queue := workqueue.New()
	nameFunc := func(p *resource.LLMProvider) string { return p.Metadata.Name }
	return &ProviderController{
		store:    store,
		cache:    providerCache,
		informer: informer.New(store.ListLLMProviders, store.WatchLLMProviders, nameFunc, defaultResyncPeriod, queue, logger),
		queue:    queue,
		client:   &http.Client{Timeout: 5 * time.Second},
		logger:   logger,
	}
}

// Enqueue schedules a reconcile for the named provider, e.g. when its secret rotates.
func (c *ProviderController) Enqueue(name string) {
	c.queue.Add(name)
}

func (c *ProviderController) Run(ctx context.Context) error {
	informerErr := make(chan error, 1)
	go func() { informerErr <- c.informer.Run(ctx) }()
	runWorkers(ctx, 2, c.queue, c.Reconcile, c.logger)
	return <-informerErr
}

func (c *ProviderController) Reconcile(ctx context.Context, key string) error {
	provider, ok := c.informer.Get(key)
	if !ok {
		c.cache.Delete(key)
		return nil
	}
	if provider.Status.Phase == "" || provider.Status.Phase == resource.PhasePending {
		c.setPhase(ctx, provider, resource.PhaseConnecting, "Connecting", "checking provider endpoint")
	}
	credential, err := c.resolveCredential(ctx, provider)
	if err != nil {
		c.setPhase(ctx, provider, resource.PhaseAuthenticationFailed, "SecretResolutionFailed", err.Error())
		return err
	}
	healthy, latency, healthErr := c.healthCheck(ctx, provider, credential)
	if healthErr != nil {
		c.setPhase(ctx, provider, resource.PhaseDegraded, "EndpointUnreachable", healthErr.Error())
		return healthErr
	}
	if !healthy {
		c.setPhase(ctx, provider, resource.PhaseAuthenticationFailed, "Unauthorized", "provider endpoint rejected the request")
		return nil
	}
	httpProvider := llm.NewHTTPProvider(llm.HTTPProviderConfig{
		Name:       provider.Metadata.Name,
		Endpoint:   provider.Spec.Endpoint,
		Method:     provider.Spec.Method,
		Model:      provider.Spec.Model,
		AuthType:   provider.Spec.AuthType,
		AuthHeader: provider.Spec.AuthHeader,
		Credential: credential,
		Timeout:    time.Duration(provider.Spec.TimeoutSeconds) * time.Second,
	})
	c.cache.Set(provider.Metadata.Name, &cache.ProviderEntry{
		Spec:      provider.Spec,
		Client:    c.client,
		Provider:  httpProvider,
		Healthy:   true,
		Latency:   latency,
		CheckedAt: time.Now().UTC(),
	})
	c.setPhase(ctx, provider, resource.PhaseReady, "HealthCheckPassed", fmt.Sprintf("endpoint responded in %s", latency))
	return nil
}

// resolveCredential turns a provider's secretRef into the raw value its
// HTTP client needs: "user:pass" for Basic auth, or a bearer token for
// everything else. The spec itself never carries the credential directly.
func (c *ProviderController) resolveCredential(ctx context.Context, provider *resource.LLMProvider) (string, error) {
	if provider.Spec.SecretRef == "" {
		return "", nil
	}
	secret, err := c.store.GetSecret(ctx, provider.Spec.SecretRef)
	if err != nil {
		return "", fmt.Errorf("resolve secret %q: %w", provider.Spec.SecretRef, err)
	}
	if strings.EqualFold(provider.Spec.AuthType, resource.AuthTypeBasic) {
		return secret.Spec.Data["username"] + ":" + secret.Spec.Data["password"], nil
	}
	if token := secret.Spec.Data["apiKey"]; token != "" {
		return token, nil
	}
	return secret.Spec.Data["token"], nil
}

// healthCheck probes the endpoint using the same method and auth header a
// real Generate call would use — a bare unauthenticated GET would read back
// 401 from almost any real provider API and never let it reach Ready.
func (c *ProviderController) healthCheck(ctx context.Context, provider *resource.LLMProvider, credential string) (healthy bool, latency time.Duration, err error) {
	if provider.Spec.Endpoint == "" {
		return false, 0, fmt.Errorf("provider %q has no endpoint", provider.Metadata.Name)
	}
	method := provider.Spec.Method
	if method == "" {
		method = http.MethodGet
	}
	var body io.Reader
	if method != http.MethodGet && method != http.MethodDelete {
		body = strings.NewReader("{}")
	}
	req, err := http.NewRequestWithContext(ctx, method, provider.Spec.Endpoint, body)
	if err != nil {
		return false, 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if header, value := llm.BuildAuthHeader(provider.Spec.AuthType, provider.Spec.AuthHeader, credential); header != "" {
		req.Header.Set(header, value)
	}
	start := time.Now()
	resp, err := c.client.Do(req)
	if err != nil {
		return false, 0, err
	}
	defer resp.Body.Close()
	latency = time.Since(start)
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return false, latency, nil
	}
	if resp.StatusCode >= 500 {
		return false, latency, fmt.Errorf("provider endpoint returned %s", resp.Status)
	}
	return true, latency, nil
}

func (c *ProviderController) setPhase(ctx context.Context, provider *resource.LLMProvider, phase resource.Phase, reason, message string) {
	if statusUnchanged(provider.Status, phase, reason) {
		return
	}
	provider.Status.Phase = phase
	provider.Status.Conditions = append(provider.Status.Conditions, resource.Condition{
		Type:               "Ready",
		Status:             conditionStatusFor(phase),
		Reason:             reason,
		Message:            message,
		LastTransitionTime: time.Now().UTC(),
	})
	if err := c.store.PutLLMProvider(ctx, provider); err != nil && c.logger != nil {
		c.logger.Error("failed to persist provider status", zap.String("provider", provider.Metadata.Name), zap.Error(err))
	}
}
