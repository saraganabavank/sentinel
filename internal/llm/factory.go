package llm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tmc/langchaingo/llms/anthropic"
	"github.com/tmc/langchaingo/llms/cohere"
	"github.com/tmc/langchaingo/llms/huggingface"
	"github.com/tmc/langchaingo/llms/openai"
)

// ProviderCredential is the resolved credential material for one
// LLMProvider, however many fields the actual provider kind needs — a
// single bearer token for most, or a full AWS key/secret/session-token
// triple for Bedrock. ProviderController.resolveCredential populates
// whichever fields the target Provider kind actually uses; NewProvider
// ignores the rest.
type ProviderCredential struct {
	// Token is a bearer/API-key credential: OpenAI, Anthropic, Cohere,
	// HuggingFace, GoogleAI, Ollama, Mistral, Azure OpenAI, and DeepSeek all
	// use this one field.
	Token string
	// AWSAccessKeyID/AWSSecretAccessKey/AWSSessionToken are Bedrock-only;
	// leaving them empty makes NewBedrockProvider fall back to the ambient
	// AWS credential chain (env vars, shared config, IAM role) instead.
	AWSAccessKeyID     string
	AWSSecretAccessKey string
	AWSSessionToken    string
}

// ProviderFactoryConfig is NewProvider's input, built from a
// resource.LLMProviderSpec plus a resolved credential (never the raw spec —
// the spec only ever carries a secretRef).
type ProviderFactoryConfig struct {
	Kind Provider
	Name string
	// Endpoint overrides the provider's default base URL for every kind
	// except Bedrock, which ignores it: langchaingo's Bedrock client always
	// derives its endpoint from Region via the AWS SDK, with no BaseURL
	// override available (see NewBedrockProvider's doc comment).
	Endpoint   string
	Model      string
	AuthType   string // unused by langchaingo's clients; see BuildAuthHeader's doc comment
	AuthHeader string // unused by langchaingo's clients; see BuildAuthHeader's doc comment
	Region     string // Bedrock only
	Credential ProviderCredential
	Timeout    time.Duration
}

// stripKnownSuffix removes a trailing path segment from endpoint if present.
// Every existing LLMProvider resource (see e.g. examples/llmprovider.yaml's
// endpoint: .../v1/chat/completions, examples/anthropic-provider.yaml's
// endpoint: .../v1/messages) was written under the old hand-rolled
// adapters' convention, where Endpoint was the exact literal URL POSTed to.
// langchaingo's clients don't work that way: BaseURL is a prefix they
// append this same suffix to themselves (see
// llms/openai/internal/openaiclient/openaiclient.go's buildURL,
// llms/anthropic/internal/anthropicclient/messages.go's doWithHeaders), so
// handing the full literal URL through unmodified as BaseURL would double
// the path and 404. Stripping the suffix when present means an existing
// provider.yaml's endpoint keeps working unmodified; an endpoint that's
// already just a bare host is returned unchanged.
func stripKnownSuffix(endpoint, suffix string) string {
	trimmed := strings.TrimSuffix(endpoint, "/")
	if strings.HasSuffix(trimmed, suffix) {
		return strings.TrimSuffix(trimmed, suffix)
	}
	return endpoint
}

// placeholderToken papers over a real behavior difference between
// Sentinel's own credential model and every langchaingo client this factory
// builds: an unset LLMProviderSpec.SecretRef means "this endpoint needs no
// credential" (see resolveCredential's doc comment in
// internal/controllers/provider_controller.go — the documented way to point
// Sentinel at an unauthenticated local Ollama server), but
// openai.New/anthropic.New/cohere.New/huggingface.New all hard-require a
// non-empty token at construction time (see e.g. llms/openai/llm.go's
// ErrMissingToken) with no "no auth" option. Using this placeholder instead
// of leaving WithToken unset keeps construction from failing outright;
// a real deployment with no credential still gets exactly the same
// real-endpoint 401 it would have gotten from a missing Authorization
// header before.
const placeholderToken = "sentinel-no-credential-configured"

// tokenOrPlaceholder returns token unless it's empty, in which case it
// returns placeholderToken -- see placeholderToken's doc comment.
func tokenOrPlaceholder(token string) string {
	if token == "" {
		return placeholderToken
	}
	return token
}

// NewProvider builds the LLMProvider for cfg.Kind, backed by a
// github.com/tmc/langchaingo/llms.Model wrapped in langchainAdapter.
// Anything not explicitly listed — including "", the empty/unset default,
// GoogleAI/Gemini, and DeepSeek — falls back to langchaingo's llms/openai
// client, which already speaks the OpenAI-chat-completions shape that
// OpenAI, Azure OpenAI, Ollama, Mistral, DeepSeek, and Gemini's own
// OpenAI-compatible endpoint all understand natively, entirely driven by
// cfg.Endpoint/cfg.Model/cfg.Credential from the LLMProvider resource — see
// e.g. examples/gemini-provider.yaml, which configures Gemini exactly this
// way, with zero code here needing to know the difference. Only the
// providers with a genuinely different wire shape or SDK — Anthropic,
// Cohere, HuggingFace, Bedrock — get their own branch.
func NewProvider(ctx context.Context, cfg ProviderFactoryConfig) (LLMProvider, error) {
	switch cfg.Kind {
	case ProviderAnthropic:
		opts := []anthropic.Option{anthropic.WithToken(tokenOrPlaceholder(cfg.Credential.Token))}
		if cfg.Model != "" {
			opts = append(opts, anthropic.WithModel(cfg.Model))
		}
		if cfg.Endpoint != "" {
			opts = append(opts, anthropic.WithBaseURL(stripKnownSuffix(cfg.Endpoint, "/messages")))
		}
		model, err := anthropic.New(opts...)
		if err != nil {
			return nil, err
		}
		return &langchainAdapter{name: cfg.Name, model: model, timeout: cfg.Timeout}, nil

	case ProviderCohere:
		// langchaingo's cohere client only speaks Cohere's legacy, deprecated
		// /v1/generate completion API, not the v2 Chat API -- Endpoint should
		// be a bare host (e.g. https://api.cohere.com), since the client
		// appends /v1/generate itself; see examples/cohere-provider.yaml.
		opts := []cohere.Option{cohere.WithToken(tokenOrPlaceholder(cfg.Credential.Token))}
		if cfg.Model != "" {
			opts = append(opts, cohere.WithModel(cfg.Model))
		}
		if cfg.Endpoint != "" {
			opts = append(opts, cohere.WithBaseURL(cfg.Endpoint))
		}
		model, err := cohere.New(opts...)
		if err != nil {
			return nil, err
		}
		return &langchainAdapter{name: cfg.Name, model: model, timeout: cfg.Timeout, combineSystemIntoHuman: true}, nil

	case ProviderHuggingFace:
		// langchaingo's huggingface client wants Endpoint as a bare host and
		// the model as a separate field -- it builds {url}/models/{model}
		// itself; see examples/huggingface-provider.yaml.
		opts := []huggingface.Option{huggingface.WithToken(tokenOrPlaceholder(cfg.Credential.Token))}
		if cfg.Model != "" {
			opts = append(opts, huggingface.WithModel(cfg.Model))
		}
		if cfg.Endpoint != "" {
			opts = append(opts, huggingface.WithURL(cfg.Endpoint))
		}
		model, err := huggingface.New(opts...)
		if err != nil {
			return nil, err
		}
		return &langchainAdapter{name: cfg.Name, model: model, timeout: cfg.Timeout, combineSystemIntoHuman: true}, nil

	case ProviderBedrock:
		return NewBedrockProvider(ctx, BedrockProviderConfig{
			Name:            cfg.Name,
			Endpoint:        cfg.Endpoint,
			Region:          cfg.Region,
			Model:           cfg.Model,
			AccessKeyID:     cfg.Credential.AWSAccessKeyID,
			SecretAccessKey: cfg.Credential.AWSSecretAccessKey,
			SessionToken:    cfg.Credential.AWSSessionToken,
			Timeout:         cfg.Timeout,
		})

	default:
		// ProviderOpenAI, ProviderOllama, ProviderMistral,
		// ProviderAzureOpenAI, ProviderGoogleAI, ProviderGemini,
		// ProviderDeepSeek, "", and anything else unrecognized.
		opts := []openai.Option{openai.WithToken(tokenOrPlaceholder(cfg.Credential.Token))}
		if cfg.Model != "" {
			opts = append(opts, openai.WithModel(cfg.Model))
		}
		if cfg.Endpoint != "" {
			opts = append(opts, openai.WithBaseURL(stripKnownSuffix(cfg.Endpoint, "/chat/completions")))
		}
		model, err := openai.New(opts...)
		if err != nil {
			return nil, fmt.Errorf("provider %q: %w", cfg.Name, err)
		}
		return &langchainAdapter{name: cfg.Name, model: model, timeout: cfg.Timeout}, nil
	}
}
