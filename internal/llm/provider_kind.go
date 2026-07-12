package llm

// Provider names one of the LLM backends Sentinel knows a native request/
// response shape for. It's the value of resource.LLMProviderSpec.Provider —
// NewProvider (see factory.go) switches on it to pick which
// github.com/tmc/langchaingo/llms client to build; everything not listed
// here (including "", the empty default) falls back to langchaingo's
// llms/openai client pointed at whatever LLMProviderSpec.Endpoint says,
// which covers OpenAI itself, Azure OpenAI, Ollama, Mistral, DeepSeek, and
// Gemini's own OpenAI-compatible endpoint (see examples/gemini-provider.yaml
// and examples/*.yaml generally, all of which drive Endpoint/Model/secretRef
// from the resource, never a hardcoded value in Go) with zero code changes —
// see NewProvider's own doc comment.
type Provider string

const (
	ProviderOpenAI      Provider = "openai"
	ProviderAnthropic   Provider = "anthropic"
	ProviderGoogleAI    Provider = "googleai"
	ProviderGemini      Provider = "gemini" // alias for ProviderGoogleAI seen in the wild on real resources
	ProviderOllama      Provider = "ollama" // local/self-hosted models
	ProviderCohere      Provider = "cohere"
	ProviderMistral     Provider = "mistral"
	ProviderHuggingFace Provider = "huggingface"
	ProviderBedrock     Provider = "bedrock" // AWS Bedrock (Claude, Titan, Llama, etc. via AWS)
	ProviderAzureOpenAI Provider = "azureopenai"
	// ProviderDeepSeek has no native langchaingo client and needs none --
	// it's OpenAI-compatible, so it's handled by NewProvider's default case
	// like Ollama/Mistral/Gemini, driven entirely by the resource's own
	// Endpoint/Model/secretRef.
	ProviderDeepSeek Provider = "deepseek"
)
