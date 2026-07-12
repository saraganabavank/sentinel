package controllers

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/saraganabavank/sentinel/internal/cache"
	"github.com/saraganabavank/sentinel/internal/informer"
	"github.com/saraganabavank/sentinel/internal/llm"
	"github.com/saraganabavank/sentinel/internal/resource"
	"github.com/saraganabavank/sentinel/internal/storage"
	"github.com/saraganabavank/sentinel/internal/workqueue"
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
	llmProvider, err := llm.NewProvider(ctx, llm.ProviderFactoryConfig{
		Kind:       llm.Provider(provider.Spec.Provider),
		Name:       provider.Metadata.Name,
		Endpoint:   provider.Spec.Endpoint,
		Model:      provider.Spec.Model,
		AuthType:   provider.Spec.AuthType,
		AuthHeader: provider.Spec.AuthHeader,
		Region:     provider.Spec.Region,
		Credential: credential,
		Timeout:    time.Duration(provider.Spec.TimeoutSeconds) * time.Second,
	})
	if err != nil {
		c.setPhase(ctx, provider, resource.PhaseDegraded, "ProviderConstructionFailed", err.Error())
		return err
	}
	c.cache.Set(provider.Metadata.Name, &cache.ProviderEntry{
		Spec:      provider.Spec,
		Client:    c.client,
		Provider:  llmProvider,
		Healthy:   true,
		Latency:   latency,
		CheckedAt: time.Now().UTC(),
	})
	c.setPhase(ctx, provider, resource.PhaseReady, "HealthCheckPassed", fmt.Sprintf("endpoint responded in %s", latency))
	return nil
}

// resolveCredential turns a provider's secretRef into whatever credential
// shape its Provider kind actually needs: an AWS access-key/secret-key/
// session-token triple for Bedrock (Secret keys awsAccessKeyId/
// awsSecretAccessKey/awsSessionToken — all empty is valid too, meaning
// "use the ambient AWS credential chain"), "user:pass" for Basic auth, or a
// bearer token for everything else (including Anthropic/Cohere/HuggingFace,
// which all take a single API key, just via a different header). The spec
// itself never carries the credential directly.
func (c *ProviderController) resolveCredential(ctx context.Context, provider *resource.LLMProvider) (llm.ProviderCredential, error) {
	if provider.Spec.SecretRef == "" {
		return llm.ProviderCredential{}, nil
	}
	secret, err := c.store.GetSecret(ctx, provider.Spec.SecretRef)
	if err != nil {
		return llm.ProviderCredential{}, fmt.Errorf("resolve secret %q: %w", provider.Spec.SecretRef, err)
	}
	if llm.Provider(provider.Spec.Provider) == llm.ProviderBedrock {
		return llm.ProviderCredential{
			AWSAccessKeyID:     secret.Spec.Data["awsAccessKeyId"],
			AWSSecretAccessKey: secret.Spec.Data["awsSecretAccessKey"],
			AWSSessionToken:    secret.Spec.Data["awsSessionToken"],
		}, nil
	}
	if strings.EqualFold(provider.Spec.AuthType, resource.AuthTypeBasic) {
		return llm.ProviderCredential{Token: secret.Spec.Data["username"] + ":" + secret.Spec.Data["password"]}, nil
	}
	if token := secret.Spec.Data["apiKey"]; token != "" {
		return llm.ProviderCredential{Token: token}, nil
	}
	return llm.ProviderCredential{Token: secret.Spec.Data["token"]}, nil
}

// healthCheck probes the endpoint using the same method and auth header a
// real Generate call would use — a bare unauthenticated GET would read back
// 401 from almost any real provider API and never let it reach Ready.
// Anthropic gets its own branch (x-api-key + anthropic-version, not a
// bearer Authorization header); Bedrock gets its own entirely, since SigV4
// requires a signed request even to probe reachability, and actually
// signing+sending one here would spend real Bedrock invocation cost on
// every reconcile just to check liveness — see bedrockHealthCheck. Cohere
// and HuggingFace both take a plain bearer token, so they're already
// covered by the generic path below with no special-casing needed.
func (c *ProviderController) healthCheck(ctx context.Context, provider *resource.LLMProvider, credential llm.ProviderCredential) (healthy bool, latency time.Duration, err error) {
	if provider.Spec.Endpoint == "" {
		return false, 0, fmt.Errorf("provider %q has no endpoint", provider.Metadata.Name)
	}
	switch llm.Provider(provider.Spec.Provider) {
	case llm.ProviderBedrock:
		return c.bedrockHealthCheck(ctx, provider, credential)
	case llm.ProviderAnthropic:
		return c.anthropicHealthCheck(ctx, provider, credential)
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
	if header, value := llm.BuildAuthHeader(provider.Spec.AuthType, provider.Spec.AuthHeader, credential.Token); header != "" {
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

// anthropicHealthCheck mirrors the generic path above but with Anthropic's
// own auth headers (x-api-key + anthropic-version, not a bearer
// Authorization header). Anthropic has no GET-able health endpoint, so this
// still POSTs the same deliberately-invalid "{}" probe body the generic
// path uses, relying on the same status-code convention: 401/403 means bad
// credentials, 5xx means unreachable, anything else (including the 400 a
// real Anthropic endpoint returns for a body missing required fields)
// means the endpoint is reachable and the credentials were accepted.
func (c *ProviderController) anthropicHealthCheck(ctx context.Context, provider *resource.LLMProvider, credential llm.ProviderCredential) (healthy bool, latency time.Duration, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, provider.Spec.Endpoint, strings.NewReader("{}"))
	if err != nil {
		return false, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("anthropic-version", llm.AnthropicAPIVersion)
	if credential.Token != "" {
		req.Header.Set("x-api-key", credential.Token)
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

// bedrockHealthCheck can't do a bare HTTP probe the way every other kind
// does: Bedrock requires a SigV4-signed request even to reach the
// InvokeModel endpoint, and actually signing and sending one here would
// spend real Bedrock invocation cost on every controller reconcile just to
// check liveness. Instead, this only verifies that credentials resolve at
// all (a real access key/secret pair, or a working ambient AWS credential
// chain) — building the *llm.BedrockProvider is exactly that check, since
// NewBedrockProvider does the same resolution a real Generate call would.
// Whether those credentials are actually valid/authorized for Bedrock is
// only confirmed on the first real Generate call.
func (c *ProviderController) bedrockHealthCheck(ctx context.Context, provider *resource.LLMProvider, credential llm.ProviderCredential) (healthy bool, latency time.Duration, err error) {
	start := time.Now()
	_, buildErr := llm.NewBedrockProvider(ctx, llm.BedrockProviderConfig{
		Name:            provider.Metadata.Name,
		Endpoint:        provider.Spec.Endpoint,
		Region:          provider.Spec.Region,
		Model:           provider.Spec.Model,
		AccessKeyID:     credential.AWSAccessKeyID,
		SecretAccessKey: credential.AWSSecretAccessKey,
		SessionToken:    credential.AWSSessionToken,
	})
	latency = time.Since(start)
	if buildErr != nil {
		return false, latency, buildErr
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
