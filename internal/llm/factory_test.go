package llm

import (
	"context"
	"testing"
)

// TestNewProviderDispatchesByKind exercises every recognized Provider kind
// (plus the empty/unrecognized default) and confirms NewProvider builds
// something usable without error. Every kind now returns the same
// *langchainAdapter wrapper (see langchain_adapter.go), so there's no
// concrete Go type left to distinguish between kinds from the outside —
// Name() is the one thing every LLMProvider promises, so that's what's
// checked here; each kind's actual wire behavior is langchaingo's own
// tested responsibility, not this package's.
func TestNewProviderDispatchesByKind(t *testing.T) {
	kinds := []Provider{
		ProviderAnthropic,
		ProviderCohere,
		ProviderHuggingFace,
		ProviderGoogleAI,
		ProviderGemini,
		ProviderDeepSeek,
		ProviderOpenAI,
		ProviderOllama,
		ProviderMistral,
		ProviderAzureOpenAI,
		Provider(""),
		Provider("some-future-openai-compatible-provider"),
	}
	for _, kind := range kinds {
		t.Run(string(kind), func(t *testing.T) {
			name := "test-" + string(kind)
			provider, err := NewProvider(context.Background(), ProviderFactoryConfig{
				Kind:     kind,
				Name:     name,
				Endpoint: "https://example.invalid",
				Credential: ProviderCredential{
					Token: "test-token",
				},
			})
			if err != nil {
				t.Fatalf("NewProvider: %v", err)
			}
			if provider.Name() != name {
				t.Fatalf("expected Name() %q, got %q", name, provider.Name())
			}
		})
	}
}

func TestNewProviderBedrockRequiresRegionThroughFactory(t *testing.T) {
	_, err := NewProvider(context.Background(), ProviderFactoryConfig{
		Kind:     ProviderBedrock,
		Name:     "bedrock-no-region",
		Endpoint: "https://example.invalid",
		Credential: ProviderCredential{
			AWSAccessKeyID:     "AKIATEST",
			AWSSecretAccessKey: "test-secret",
		},
	})
	if err == nil {
		t.Fatal("expected an error when Bedrock is selected with no Region")
	}
}

func TestNewProviderBedrockWithStaticCredentials(t *testing.T) {
	provider, err := NewProvider(context.Background(), ProviderFactoryConfig{
		Kind:   ProviderBedrock,
		Name:   "bedrock-static-creds",
		Region: "us-east-1",
		Model:  "anthropic.claude-3-sonnet-20240229-v1:0",
		Credential: ProviderCredential{
			AWSAccessKeyID:     "AKIATEST",
			AWSSecretAccessKey: "test-secret",
		},
	})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	if provider.Name() != "bedrock-static-creds" {
		t.Fatalf("expected Name() bedrock-static-creds, got %q", provider.Name())
	}
}
