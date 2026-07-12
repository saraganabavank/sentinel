package resource

const (
	AuthTypeBearer = "Bearer"
	AuthTypeBasic  = "Basic"
)

// LLMProviderSpec describes how to reach a provider over HTTP. Credentials
// are never stored here directly — SecretRef points at a Secret resource
// that's resolved at runtime, the same pattern DataSourceSpec uses.
//
// Provider selects which wire shape to speak — one of the llm.Provider
// constants ("openai", "anthropic", "googleai", "ollama", "cohere",
// "mistral", "huggingface", "bedrock", "azureopenai") — via
// ProviderController's llm.NewProvider factory. Anything not in that list,
// including empty, gets the generic OpenAI-chat-completions client, which
// already covers openai/azureopenai/googleai/ollama/mistral (and any other
// OpenAI-compatible endpoint, e.g. DeepSeek) with no special-casing at all;
// only the genuinely different wire shapes (anthropic/cohere/huggingface/
// bedrock) need their own adapter.
type LLMProviderSpec struct {
	Provider       string `json:"provider,omitempty" yaml:"provider,omitempty"`
	Model          string `json:"model,omitempty" yaml:"model,omitempty"`
	Endpoint       string `json:"endpoint,omitempty" yaml:"endpoint,omitempty"`
	Method         string `json:"method,omitempty" yaml:"method,omitempty"` // GET|POST|PUT|DELETE, default POST
	SecretRef      string `json:"secretRef,omitempty" yaml:"secretRef,omitempty"`
	AuthType       string `json:"authType,omitempty" yaml:"authType,omitempty"`             // Bearer|Basic, default Bearer
	AuthHeader     string `json:"authHeader,omitempty" yaml:"authHeader,omitempty"`         // default "Authorization"
	TimeoutSeconds int    `json:"timeoutSeconds,omitempty" yaml:"timeoutSeconds,omitempty"` // default 60
	// Region is Bedrock-only: AWS SigV4 signing needs it independently of
	// Endpoint (which still must be the full region-scoped Bedrock Runtime
	// URL). Ignored by every other Provider kind.
	Region string `json:"region,omitempty" yaml:"region,omitempty"`
}

type LLMProvider struct {
	TypeMeta `json:",inline" yaml:",inline"`
	Metadata ObjectMeta      `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	Spec     LLMProviderSpec `json:"spec,omitempty" yaml:"spec,omitempty"`
	Status   Status          `json:"status,omitempty" yaml:"status,omitempty"`
}

func (r *LLMProvider) GetTypeMeta() TypeMeta         { return r.TypeMeta }
func (r *LLMProvider) GetObjectMeta() ObjectMeta     { return r.Metadata }
func (r *LLMProvider) SetObjectMeta(meta ObjectMeta) { r.Metadata = meta }
func (r *LLMProvider) Key() ObjectKey {
	return ObjectKey{Name: r.Metadata.Name, Namespace: r.Metadata.Namespace}
}
