package dataplane

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/example/sentinel/internal/auth"
	"github.com/example/sentinel/internal/cache"
	"github.com/example/sentinel/internal/classifier"
	"github.com/example/sentinel/internal/llm"
	"github.com/example/sentinel/internal/masking"
	"github.com/example/sentinel/internal/mcp"
	"github.com/example/sentinel/internal/policy"
	"github.com/example/sentinel/internal/resource"
	"github.com/example/sentinel/internal/tools"
	"github.com/example/sentinel/internal/vault"
)

type QueryRequest struct {
	Tenant         string
	User           string
	Role           string
	Input          string
	PreparedPrompt string
	Provider       string
	Identity       auth.Identity
	Metadata       map[string]any
}

type QueryResponse struct {
	Tool      string
	Answer    string
	Masked    bool
	RawResult []byte
	Metadata  map[string]any
}

type ResponseRequest struct {
	Role      string
	Tool      string
	RawResult []byte
	Metadata  map[string]any
}

type ResponseBuilder interface {
	Build(ctx context.Context, req *ResponseRequest) (*QueryResponse, error)
}

const knowledgeSystemPrompt = `You are a financial governance AI assistant.
Answer the following question using your knowledge of banking regulations, financial compliance, and industry standards.
Be precise and cite relevant regulations where applicable.
Do not invent specific transaction data or customer information.`

const hybridSystemPrompt = `You are a financial governance AI assistant.
You have been given real data fetched on the user's behalf, plus their original question.
Use both the data provided and your knowledge of banking regulations and compliance to answer.
Do not invent data beyond what was provided.`

// Service orchestrates one request end to end: classify (skip planning
// entirely for knowledge queries), plan a tool call (grounded/hybrid),
// enforce permission, execute, and mask the result. Classifier is optional —
// nil means every query is treated as grounded, i.e. today's original
// single-path behavior, so callers that don't wire one up see no change.
type Service struct {
	promptBuilder PromptBuilder
	planner       Planner
	permissions   PermissionEngine
	executor      Executor
	response      ResponseBuilder
	classifier    classifier.Classifier
	extractor     EntityExtractor
}

func NewService(promptBuilder PromptBuilder, planner Planner, permissions PermissionEngine, executor Executor, response ResponseBuilder) *Service {
	return &Service{
		promptBuilder: promptBuilder,
		planner:       planner,
		permissions:   permissions,
		executor:      executor,
		response:      response,
	}
}

// WithClassifier attaches a query classifier; without one, Handle always
// takes the grounded (plan -> permission -> execute) path.
func (s *Service) WithClassifier(c classifier.Classifier) *Service {
	s.classifier = c
	return s
}

// WithTokenizer attaches the entity extractor that powers the Tokenization
// Gateway; without one, grounded/hybrid queries behave exactly as they did
// before this feature existed — no vault, no tokenization, the query goes
// to the Planner as-is.
func (s *Service) WithTokenizer(extractor EntityExtractor) *Service {
	s.extractor = extractor
	return s
}

func (s *Service) Handle(ctx context.Context, req QueryRequest) (*QueryResponse, error) {
	if s.promptBuilder == nil || s.planner == nil || s.permissions == nil || s.executor == nil || s.response == nil {
		return nil, errors.New("dataplane service is not fully configured")
	}

	result := classifier.ClassificationResult{Type: classifier.QueryTypeGrounded, Method: "unclassified"}
	if s.classifier != nil {
		classified, err := s.classifier.Classify(ctx, req.Input)
		if err != nil {
			// Classifier error is non-fatal: default to grounded (attempt a
			// real data fetch) rather than failing the whole request.
			result = classifier.ClassificationResult{Type: classifier.QueryTypeGrounded, Method: "error_fallback", Reasoning: err.Error()}
		} else {
			result = classified
		}
	}

	var (
		resp *QueryResponse
		err  error
	)
	switch result.Type {
	case classifier.QueryTypeKnowledge:
		// Knowledge queries have no sensitive data to fetch: no vault is
		// created, no extractor runs, no Sentinel MCP Server call happens —
		// this branch goes straight to the LLM, exactly as it did before
		// tokenization existed.
		resp, err = s.handleKnowledge(ctx, req)
	default:
		// grounded or hybrid: both may fetch real data, so both get a
		// request-scoped Token Vault before the query ever reaches the
		// Planner's LLM call.
		resp, err = s.handleTokenizedFlow(ctx, req, result.Type)
	}
	if err != nil {
		return nil, err
	}
	if resp.Metadata == nil {
		resp.Metadata = make(map[string]any)
	}
	resp.Metadata["query_type"] = string(result.Type)
	resp.Metadata["classified_by"] = result.Method
	resp.Metadata["classify_confidence"] = result.Confidence
	resp.Metadata["classify_reasoning"] = result.Reasoning
	return resp, nil
}

func (s *Service) buildPrompt(ctx context.Context, req QueryRequest) (*PromptResponse, error) {
	if req.PreparedPrompt != "" {
		metadata := make(map[string]any, len(req.Metadata)+1)
		for key, value := range req.Metadata {
			metadata[key] = value
		}
		metadata["prepared_prompt"] = req.PreparedPrompt
		return &PromptResponse{
			Prompt:   req.PreparedPrompt,
			Masked:   req.Metadata != nil && req.Metadata["prompt_masked"] == true,
			Metadata: metadata,
		}, nil
	}
	return s.promptBuilder.Build(ctx, &PromptRequest{
		Tenant:  req.Tenant,
		User:    req.User,
		Role:    req.Role,
		Input:   req.Input,
		Context: req.Metadata,
	})
}

// handleGrounded is the original (pre-classifier) request path: plan a tool
// call, enforce permission, execute, mask.
func (s *Service) handleGrounded(ctx context.Context, req QueryRequest) (*QueryResponse, error) {
	prompt, err := s.buildPrompt(ctx, req)
	if err != nil {
		return nil, err
	}
	plan, err := s.planner.Plan(ctx, prompt, req.Role, req.Provider)
	if err != nil {
		return nil, err
	}
	if err := s.permissions.Allow(ctx, req.Role, plan.DataSource, plan.Tool, plan.Params); err != nil {
		return nil, &PermissionDeniedError{Tool: plan.Tool, DataSource: plan.DataSource, Reason: err.Error()}
	}
	rawResult, err := s.executor.Execute(ctx, ExecuteRequest{
		Tenant:     req.Tenant,
		User:       req.User,
		RequestID:  requestIDFrom(req.Metadata),
		Role:       req.Role,
		DataSource: plan.DataSource,
		Tool:       plan.Tool,
		Params:     plan.Params,
	})
	if err != nil {
		return nil, err
	}
	response, err := s.response.Build(ctx, &ResponseRequest{
		Role:      req.Role,
		Tool:      plan.Tool,
		RawResult: rawResult,
		Metadata:  req.Metadata,
	})
	if err != nil {
		return nil, err
	}
	if response.Metadata == nil {
		response.Metadata = make(map[string]any)
	}
	response.Metadata["prompt"] = prompt.Prompt
	response.Metadata["plan"] = map[string]any{"tool": plan.Tool, "params": plan.Params, "data_source": plan.DataSource}
	response.Metadata["masked_prompt"] = prompt.Masked
	response.Metadata["mcp_source"] = plan.DataSource
	response.Tool = plan.Tool
	return response, nil
}

// handleTokenizedFlow wraps handleGrounded/handleHybrid with the
// Tokenization Gateway: a request-scoped Vault is created, its purge is
// deferred FIRST (defers run LIFO, so registering it before doing anything
// else guarantees it runs LAST — after any inner cleanup — and still runs
// on a panic or an early return), the query is tokenized, and only the
// tokenized text is ever handed to the Planner. Real values are
// detokenized again only inside SentinelMCPServer, right before a data
// provider call, and never elsewhere. If no extractor is wired (
// WithTokenizer was never called), this degrades to the exact pre-existing
// behavior: the query goes to the Planner unmodified.
func (s *Service) handleTokenizedFlow(ctx context.Context, req QueryRequest, queryType classifier.QueryType) (*QueryResponse, error) {
	if s.extractor == nil {
		return s.dispatchGroundedOrHybrid(ctx, req, queryType)
	}

	v := vault.New()
	// Registered before any other step in this function runs, so it is
	// guaranteed to fire — even on panic — no matter where below this point
	// an error originates.
	defer v.Purge()
	ctx = vault.WithVault(ctx, v)

	extraction, err := s.extractor.Extract(ctx, v, req.Input)
	if err != nil {
		return nil, fmt.Errorf("tokenize query: %w", err)
	}

	tokenizedReq := req
	tokenizedReq.Input = extraction.Tokenized
	metadataCopy := make(map[string]any, len(req.Metadata)+1)
	for key, value := range req.Metadata {
		metadataCopy[key] = value
	}
	metadataCopy["prompt_masked"] = true
	tokenizedReq.Metadata = metadataCopy
	// Bypasses buildPrompt's own regex-based MaskText pass: the query is
	// already tokenized (there's no real PII left in it to mask), and
	// running MaskText's crude digit-run regex over token text risks
	// corrupting a token whose UUID segment happens to be all-decimal
	// (an 8-hex-char segment has roughly a 1-in-40 chance of that; rare,
	// but real, and a corrupted token just fails detokenization loudly
	// later rather than silently — still better avoided outright).
	tokenizedReq.PreparedPrompt = extraction.Tokenized

	resp, err := s.dispatchGroundedOrHybrid(ctx, tokenizedReq, queryType)
	if err != nil {
		return nil, err
	}
	if resp.Metadata == nil {
		resp.Metadata = make(map[string]any)
	}
	resp.Metadata["tokenized_query"] = extraction.Tokenized
	resp.Metadata["entities_tokenized"] = extraction.EntitiesFound
	resp.Metadata["tokens_used"] = v.UsedTokens()
	// True by construction: the defer above always runs once this function
	// returns, whether that's here or via an early return above.
	resp.Metadata["vault_purged"] = true
	return resp, nil
}

func (s *Service) dispatchGroundedOrHybrid(ctx context.Context, req QueryRequest, queryType classifier.QueryType) (*QueryResponse, error) {
	if queryType == classifier.QueryTypeHybrid {
		return s.handleHybrid(ctx, req)
	}
	return s.handleGrounded(ctx, req)
}

// handleKnowledge skips planning and tool execution entirely — no MCP call
// is ever made for a knowledge query, by construction (there's no code path
// here that reaches the executor).
func (s *Service) handleKnowledge(ctx context.Context, req QueryRequest) (*QueryResponse, error) {
	text, err := s.planner.Generate(ctx, req.Provider, knowledgeSystemPrompt, req.Input)
	if err != nil {
		return nil, err
	}
	maskedText, masked := masking.MaskText(req.Role, text)
	return &QueryResponse{
		Answer: maskedText,
		Masked: masked,
	}, nil
}

// handleHybrid runs the grounded path to fetch real data, then asks the LLM
// a follow-up question combining that (already-masked) data with the
// original query and the user's regulatory question.
func (s *Service) handleHybrid(ctx context.Context, req QueryRequest) (*QueryResponse, error) {
	grounded, err := s.handleGrounded(ctx, req)
	if err != nil {
		return nil, err
	}
	combinedPrompt := fmt.Sprintf("Data:\n%s\n\nQuestion: %s", grounded.Answer, req.Input)
	text, err := s.planner.Generate(ctx, req.Provider, hybridSystemPrompt, combinedPrompt)
	if err != nil {
		// The data fetch already succeeded; degrade to returning it rather
		// than failing the whole request over the follow-up call.
		grounded.Metadata["hybrid_followup_error"] = err.Error()
		return grounded, nil
	}
	maskedText, _ := masking.MaskText(req.Role, text)
	grounded.Answer = maskedText
	return grounded, nil
}

func requestIDFrom(metadata map[string]any) string {
	if id, ok := metadata["request_id"].(string); ok {
		return id
	}
	return ""
}

// LLMPlanner selects a provider from the runtime ProviderCache by name
// (falling back to defaultProvider when the request didn't pick one) instead
// of holding a single fixed llm.LLMProvider, so which model answers a
// request is driven by what the caller selected, not a startup-time
// constant. It also discovers MCP-backed tools available to a role
// (mcpRegistry + policyLookup, both optional) in addition to the static
// native tool list, tagging each Plan with the datasource it came from.
type LLMPlanner struct {
	providers       *cache.ProviderCache
	defaultProvider string
	tools           []string
	mcpRegistry     mcp.MCPRegistry
	policyLookup    PolicyLookup
}

// PolicyLookup is satisfied by policy.MemoryEngine: it lets LLMPlanner find
// which datasources/tools a role's policy allows without a separate etcd
// read on the request path.
type PolicyLookup interface {
	Document(role string) (policy.PolicyDocument, bool)
}

func NewLLMPlanner(providers *cache.ProviderCache, defaultProvider string, tools []string) *LLMPlanner {
	copyTools := make([]string, len(tools))
	copy(copyTools, tools)
	return &LLMPlanner{providers: providers, defaultProvider: defaultProvider, tools: copyTools}
}

// WithMCP attaches MCP tool discovery; without it, Plan only ever offers the
// static native tool list it was constructed with.
func (p *LLMPlanner) WithMCP(registry mcp.MCPRegistry, policyLookup PolicyLookup) *LLMPlanner {
	p.mcpRegistry = registry
	p.policyLookup = policyLookup
	return p
}

func (p *LLMPlanner) resolveProvider(providerName string) (*cache.ProviderEntry, error) {
	name := strings.TrimSpace(providerName)
	if name == "" {
		name = p.defaultProvider
	}
	if name == "" {
		return nil, errors.New("no llm provider selected and no default provider configured")
	}
	entry, ok := p.providers.Get(name)
	if !ok {
		return nil, fmt.Errorf("llm provider %q is not registered", name)
	}
	if !entry.Healthy || entry.Provider == nil {
		return nil, fmt.Errorf("llm provider %q is not ready", name)
	}
	return entry, nil
}

func (p *LLMPlanner) Plan(ctx context.Context, req *PromptResponse, role string, providerName string) (*Plan, error) {
	if p.providers == nil {
		return nil, errors.New("provider cache is nil")
	}
	entry, err := p.resolveProvider(providerName)
	if err != nil {
		return nil, err
	}

	availableTools := append([]string(nil), p.tools...)
	toolDataSource := make(map[string]string, len(availableTools))
	if p.mcpRegistry != nil && p.policyLookup != nil {
		if doc, ok := p.policyLookup.Document(role); ok {
			spec := resource.PolicySpec{Role: doc.Role}
			for _, access := range doc.AllowedDataSources {
				spec.AllowedDataSources = append(spec.AllowedDataSources, resource.DataSourceAccess{
					Name:         access.Name,
					AllowedTools: access.AllowedTools,
					DeniedTools:  access.DeniedTools,
				})
			}
			for _, tool := range p.mcpRegistry.GetToolsForRole(role, spec) {
				availableTools = append(availableTools, tool.Name)
				toolDataSource[tool.Name] = tool.DataSource
			}
		}
	}

	// The system prompt is built here, dynamically, from availableTools —
	// not left to whatever static list an upstream prompt builder (e.g.
	// admission.PromptBuilderHandler) baked in at startup — since MCP tools
	// are discovered at runtime and HTTPProvider doesn't transmit
	// GenerateRequest.Tools over the wire; text is the only channel that
	// actually reaches the model.
	systemPrompt := fmt.Sprintf("Choose exactly one tool from [%s] and return tool intent only, as JSON {\"tool\":..., \"args\":...}.", strings.Join(availableTools, ", "))
	response, err := entry.Provider.Generate(ctx, &llm.GenerateRequest{
		SystemPrompt: systemPrompt,
		UserPrompt:   req.Prompt,
		Tools:        availableTools,
		Metadata:     req.Metadata,
	})
	if err != nil {
		return nil, err
	}
	if response.ToolName == "" {
		return nil, errors.New("llm returned no tool name")
	}
	return &Plan{Tool: response.ToolName, Params: response.Args, DataSource: toolDataSource[response.ToolName]}, nil
}

// Generate answers a prompt directly with no tool call — used for
// knowledge/hybrid queries, going through the same provider-selection
// mechanism as Plan so a user's chosen provider answers every query type.
func (p *LLMPlanner) Generate(ctx context.Context, providerName string, systemPrompt string, userPrompt string) (string, error) {
	if p.providers == nil {
		return "", errors.New("provider cache is nil")
	}
	entry, err := p.resolveProvider(providerName)
	if err != nil {
		return "", err
	}
	response, err := entry.Provider.Generate(ctx, &llm.GenerateRequest{SystemPrompt: systemPrompt, UserPrompt: userPrompt})
	if err != nil {
		return "", err
	}
	return response.Text, nil
}

// PermissionDeniedError lets callers (the apiserver handler) distinguish a
// policy denial from any other kind of failure, so a denial can be audited
// with its tool name and reason rather than silently skipped like other errors.
type PermissionDeniedError struct {
	Tool       string
	DataSource string
	Reason     string
}

func (e *PermissionDeniedError) Error() string {
	return fmt.Sprintf("tool %q denied: %s", e.Tool, e.Reason)
}

type PolicyPermissionEngine struct {
	engine policy.Engine
}

func NewPolicyPermissionEngine(engine policy.Engine) *PolicyPermissionEngine {
	return &PolicyPermissionEngine{engine: engine}
}

func (e *PolicyPermissionEngine) Allow(ctx context.Context, role string, datasource string, tool string, params map[string]any) error {
	if e.engine == nil {
		return errors.New("policy engine is nil")
	}
	decision, err := e.engine.Evaluate(ctx, role, datasource, tool, params)
	if err != nil {
		return err
	}
	if !decision.Allowed {
		return errors.New(decision.Reason)
	}
	return nil
}

// RegistryExecutor routes to the MCP registry when a plan carries a
// DataSource (i.e. an MCP-backed tool), and to the native in-process tool
// registry otherwise — the same Execute call handles both without the rest
// of the pipeline needing to know which kind of tool it invoked.
type RegistryExecutor struct {
	registry    tools.Registry
	mcpRegistry mcp.MCPRegistry
}

func NewRegistryExecutor(registry tools.Registry) *RegistryExecutor {
	return &RegistryExecutor{registry: registry}
}

// WithMCP attaches MCP-backed tool execution; without it, Execute only ever
// dispatches to the native tool registry.
func (e *RegistryExecutor) WithMCP(registry mcp.MCPRegistry) *RegistryExecutor {
	e.mcpRegistry = registry
	return e
}

func (e *RegistryExecutor) Execute(ctx context.Context, req ExecuteRequest) ([]byte, error) {
	if req.DataSource != "" && e.mcpRegistry != nil {
		entry, ok := e.mcpRegistry.Get(req.DataSource)
		if !ok || entry.Client == nil {
			return nil, fmt.Errorf("datasource %q is not connected", req.DataSource)
		}
		resp, err := entry.Client.Call(ctx, mcp.MCPCallRequest{
			ToolName:  req.Tool,
			Arguments: req.Params,
			TenantID:  req.Tenant,
			UserID:    req.User,
			RequestID: req.RequestID,
		})
		if err != nil {
			return nil, err
		}
		if resp.IsError {
			return nil, fmt.Errorf("mcp tool call failed: %s", resp.Error)
		}
		return resp.Result, nil
	}
	if e.registry == nil {
		return nil, errors.New("tool registry is nil")
	}
	registeredTool, ok := e.registry.Get(req.Tool)
	if !ok {
		return nil, fmt.Errorf("tool %q not registered", req.Tool)
	}
	return registeredTool.Execute(ctx, req.Params)
}

type DefaultPromptBuilder struct {
	masker masking.Engine
}

func NewDefaultPromptBuilder(masker masking.Engine) *DefaultPromptBuilder {
	return &DefaultPromptBuilder{masker: masker}
}

func (b *DefaultPromptBuilder) Build(ctx context.Context, req *PromptRequest) (*PromptResponse, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if b.masker == nil {
		return nil, errors.New("masker is nil")
	}
	maskedInput, masked := masking.MaskText(req.Role, req.Input)
	prompt := fmt.Sprintf("You are Sentinel. Use one tool to answer the user's request. User request: %s", maskedInput)
	metadata := map[string]any{
		"tenant": req.Tenant,
		"user":   req.User,
		"role":   req.Role,
	}
	if req.Context != nil {
		for key, value := range req.Context {
			metadata[key] = value
		}
	}
	return &PromptResponse{Prompt: prompt, Masked: masked, Metadata: metadata}, nil
}

// DefaultResponseBuilder formats the native SearchTransactions shape
// specially (existing behavior); any other tool result (in particular,
// arbitrary MCP tool JSON) is masked generically via masking.MaskJSON
// instead, since it has no fixed schema to format against.
type DefaultResponseBuilder struct{}

func NewDefaultResponseBuilder() *DefaultResponseBuilder { return &DefaultResponseBuilder{} }

func (b *DefaultResponseBuilder) Build(ctx context.Context, req *ResponseRequest) (*QueryResponse, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var result tools.QueryResult
	if err := json.Unmarshal(req.RawResult, &result); err == nil && (result.Summary != "" || len(result.Transactions) > 0) {
		lines := make([]string, 0, len(result.Transactions)+1)
		lines = append(lines, result.Summary)
		for _, txn := range result.Transactions {
			line := fmt.Sprintf(
				"- id=%s status=%s amount=$%.2f account_number=%s ssn=%s merchant=%s occurred_at=%s",
				txn.ID,
				txn.Status,
				txn.Amount,
				txn.AccountNumber,
				txn.SSN,
				txn.Merchant,
				txn.OccurredAt.UTC().Format(time.RFC3339),
			)
			maskedLine, _ := masking.MaskText(req.Role, line)
			lines = append(lines, maskedLine)
		}
		return &QueryResponse{
			Answer:    strings.Join(lines, "\n"),
			Masked:    req.Role != "auditor",
			RawResult: append([]byte(nil), req.RawResult...),
			Metadata:  req.Metadata,
		}, nil
	}
	maskedJSON, masked, err := masking.MaskJSON(req.Role, req.RawResult)
	if err != nil {
		return nil, fmt.Errorf("decode tool result: %w", err)
	}
	return &QueryResponse{
		Answer:    string(maskedJSON),
		Masked:    masked,
		RawResult: append([]byte(nil), req.RawResult...),
		Metadata:  req.Metadata,
	}, nil
}
