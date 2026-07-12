package apiserver

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"gopkg.in/yaml.v3"

	"github.com/saraganabavank/sentinel/internal/admission"
	"github.com/saraganabavank/sentinel/internal/audit"
	"github.com/saraganabavank/sentinel/internal/auth"
	"github.com/saraganabavank/sentinel/internal/dataplane"
	"github.com/saraganabavank/sentinel/internal/masking"
	"github.com/saraganabavank/sentinel/internal/mcp"
	"github.com/saraganabavank/sentinel/internal/resource"
	"github.com/saraganabavank/sentinel/internal/storage"
)

type Config struct {
	Address         string
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	ShutdownTimeout time.Duration
	// UIDir is the directory to serve the web UI's static files from at
	// GET /ui/ (see registerUIRoutes). Empty skips registering the route
	// entirely, rather than serving an empty/missing directory.
	UIDir string
	// TLS, when non-nil, makes the listener require a verified client
	// certificate on every connection (ClientAuth: RequireAndVerifyClientCert
	// is expected to already be set on it by the caller — see
	// internal/runtime's Build) and authenticate() derives identity from
	// that certificate's CommonName instead of a JWT bearer token. nil
	// (the default) leaves today's plain-HTTP/JWT behavior unchanged.
	TLS *tls.Config
}

type Server interface {
	Run(ctx context.Context) error
	Stop(ctx context.Context) error
}

type HTTPServer struct {
	cfg             Config
	admission       *admission.Chain
	data            *dataplane.Service
	audit           audit.Publisher
	store           *storage.TypedStore
	validator       auth.Validator
	mcpRegistry     mcp.MCPRegistry
	resources       []resourceEndpoint
	resourcesByKind map[string]resourceEndpoint
	logger          *zap.Logger
	mux             *http.ServeMux
	server          *http.Server
	// mtlsEnabled records whether cfg.TLS was set, independent of
	// s.server.TLSConfig -- the stdlib's own Serve() mutates TLSConfig on a
	// plain HTTP server as a side effect of its automatic HTTP/2 setup (see
	// net/http.Server.shouldConfigureHTTP2ForServe: "if there's no
	// TLSConfig... configure HTTP/2 (to set up s.TLSNextProto)", which
	// populates TLSConfig with a non-nil value even though no TLS was ever
	// requested). Checking s.server.TLSConfig != nil at request time is
	// therefore not a reliable signal of "mTLS is enabled" -- this field is.
	mtlsEnabled bool
}

func NewHTTPServer(cfg Config, admissionChain *admission.Chain, data *dataplane.Service, auditPublisher audit.Publisher, store *storage.TypedStore, validator auth.Validator, mcpRegistry mcp.MCPRegistry, logger *zap.Logger) *HTTPServer {
	mux := http.NewServeMux()
	resources := newResourceEndpoints(store)
	byKind := make(map[string]resourceEndpoint, len(resources)+1)
	for _, endpoint := range resources {
		byKind[endpoint.kind] = endpoint
	}
	secretEndpoint := newSecretApplyEndpoint(store)
	byKind[secretEndpoint.kind] = secretEndpoint
	s := &HTTPServer{
		cfg:             cfg,
		admission:       admissionChain,
		data:            data,
		audit:           auditPublisher,
		store:           store,
		validator:       validator,
		mcpRegistry:     mcpRegistry,
		resources:       resources,
		resourcesByKind: byKind,
		logger:          logger,
		mux:             mux,
	}
	if cfg.UIDir != "" {
		registerUIRoutes(mux, cfg.UIDir)
	}
	mux.HandleFunc("/healthz", s.handleHealthz)
	mux.HandleFunc("/v1/ask", s.handleAsk)
	mux.HandleFunc("GET /v1/whoami", s.handleWhoami)
	mux.HandleFunc("GET /v1/audit", s.handleAudit)
	mux.HandleFunc("POST /v1/apply", s.handleApply)
	// Secrets get a list route, unlike the generic resources below, but it's
	// a separate, explicitly redacted handler — never the generic one — so
	// there's no way this ever accidentally starts returning Data/Token/
	// ClientKey/Password.
	mux.HandleFunc("GET /v1/secrets", s.handleListSecretsRedacted)
	// DELETE reuses the same generic handler the loop below registers for
	// every other kind (delete doesn't return a Secret's plaintext, so it
	// doesn't need the redaction handleListSecretsRedacted/newSecretApplyEndpoint's
	// apply case both do) — there's just no matching GET route, by design.
	mux.HandleFunc("DELETE /v1/secrets/{name}", s.handleResourceDelete(secretEndpoint))
	// Live MCP tool discovery across every currently-connected DataSource —
	// see handleListMCPTools for why this isn't just the generic resource
	// list route.
	mux.HandleFunc("GET /v1/mcp/tools", s.handleListMCPTools)
	for _, endpoint := range resources {
		mux.HandleFunc("GET /v1/"+endpoint.plural, s.handleResourceList(endpoint))
		mux.HandleFunc("GET /v1/"+endpoint.plural+"/{name}", s.handleResourceGet(endpoint))
		mux.HandleFunc("DELETE /v1/"+endpoint.plural+"/{name}", s.handleResourceDelete(endpoint))
	}
	s.mtlsEnabled = cfg.TLS != nil
	s.server = &http.Server{
		Addr:           cfg.Address,
		Handler:        withCORS(mux),
		ReadTimeout:    cfg.ReadTimeout,
		WriteTimeout:   cfg.WriteTimeout,
		IdleTimeout:    60 * time.Second,
		MaxHeaderBytes: 1 << 20,
		TLSConfig:      cfg.TLS,
	}
	return s
}

func (s *HTTPServer) Handler() http.Handler {
	return withCORS(s.mux)
}

func (s *HTTPServer) Run(ctx context.Context) error {
	if s.server == nil {
		return errors.New("server is not configured")
	}
	errCh := make(chan error, 1)
	go func() {
		if s.mtlsEnabled {
			// Empty cert/key path strings are valid here: the certificate is
			// already loaded into TLSConfig.Certificates (see
			// internal/runtime's ensureServerCert), there's no file for
			// ListenAndServeTLS to read from disk itself.
			errCh <- s.server.ListenAndServeTLS("", "")
			return
		}
		errCh <- s.server.ListenAndServe()
	}()
	select {
	case <-ctx.Done():
		return s.Stop(context.Background())
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func (s *HTTPServer) Stop(ctx context.Context) error {
	if s.server == nil {
		return nil
	}
	stopCtx := ctx
	if _, ok := ctx.Deadline(); !ok && s.cfg.ShutdownTimeout > 0 {
		var cancel context.CancelFunc
		stopCtx, cancel = context.WithTimeout(ctx, s.cfg.ShutdownTimeout)
		defer cancel()
	}
	return s.server.Shutdown(stopCtx)
}

func (s *HTTPServer) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func (s *HTTPServer) handleAsk(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	start := time.Now()
	ctx := r.Context()
	var request AskRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid request body", err)
		return
	}
	request.Prompt = strings.TrimSpace(request.Prompt)
	if request.Prompt == "" {
		writeJSONError(w, http.StatusBadRequest, "prompt is required", nil)
		return
	}
	admitReq := &admission.Request{
		ID:       uuid.NewString(),
		Input:    request.Prompt,
		Provider: strings.TrimSpace(request.Provider),
		Metadata: map[string]any{
			"request_id": uuid.NewString(),
		},
	}
	if s.mtlsEnabled {
		// mTLS mode: identity comes from the verified client certificate,
		// not a bearer token -- see HTTPServer.authenticate and
		// AuthHandler.Handle's matching short-circuit.
		identity, ok := s.authenticate(w, r)
		if !ok {
			return
		}
		admitReq.Identity = *identity
		admitReq.User = identity.Subject
		admitReq.Tenant = identity.Tenant
	} else {
		token := bearerToken(r.Header.Get("Authorization"))
		if token == "" {
			writeJSONError(w, http.StatusUnauthorized, "bearer token is required", nil)
			return
		}
		admitReq.Token = token
	}
	admitted, err := s.admission.Handle(ctx, admitReq)
	if err != nil {
		writeJSONError(w, http.StatusForbidden, "request rejected", err)
		return
	}
	result, err := s.data.Handle(ctx, dataplane.QueryRequest{
		Tenant:         admitted.Tenant,
		User:           admitted.User,
		Role:           admitted.Role,
		Input:          admitted.Input,
		Provider:       admitted.Provider,
		PreparedPrompt: admitted.PreparedPrompt,
		Identity:       admitted.Identity,
		Metadata:       admitted.Metadata,
	})
	if err != nil {
		var denied *dataplane.PermissionDeniedError
		if errors.As(err, &denied) {
			deniedEvent := audit.Event{
				ID:           uuid.NewString(),
				CreatedAt:    time.Now().UTC(),
				Tenant:       admitted.Tenant,
				User:         admitted.User,
				Role:         admitted.Role,
				Action:       "ask",
				Tool:         denied.Tool,
				Status:       "denied",
				MCPSource:    denied.DataSource,
				DenialReason: denied.Reason,
			}
			if publishErr := s.audit.Publish(ctx, deniedEvent); publishErr != nil && s.logger != nil {
				s.logger.Error("failed to publish denied-request audit event", zap.Error(publishErr))
			}
			writeJSONError(w, http.StatusForbidden, "request denied", err)
			return
		}
		writeJSONError(w, http.StatusInternalServerError, "request execution failed", err)
		return
	}
	auditEvent := audit.Event{
		ID:                 uuid.NewString(),
		CreatedAt:          time.Now().UTC(),
		Tenant:             admitted.Tenant,
		User:               admitted.User,
		Role:               admitted.Role,
		Action:             "ask",
		Tool:               result.Tool,
		Status:             "succeeded",
		Metadata:           result.Metadata,
		QueryType:          stringFromMetadata(result.Metadata, "query_type"),
		ClassifiedBy:       stringFromMetadata(result.Metadata, "classified_by"),
		ClassifyConfidence: stringFromMetadata(result.Metadata, "classify_confidence"),
		ClassifyReasoning:  stringFromMetadata(result.Metadata, "classify_reasoning"),
		MCPSource:          stringFromMetadata(result.Metadata, "mcp_source"),
		// Empty/zero for a knowledge query, which never creates a Vault —
		// see dataplane.Service.handleTokenizedFlow.
		TokenizedQuery:    stringFromMetadata(result.Metadata, "tokenized_query"),
		EntitiesTokenized: intFromMetadata(result.Metadata, "entities_tokenized"),
		TokensUsed:        stringSliceFromMetadata(result.Metadata, "tokens_used"),
		VaultPurged:       boolFromMetadata(result.Metadata, "vault_purged"),
	}
	if err := s.audit.Publish(ctx, auditEvent); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "audit publish failed", err)
		return
	}
	response := AskResponse{
		Answer:         result.Answer,
		Tool:           result.Tool,
		Masked:         result.Masked,
		AuditID:        auditEvent.ID,
		LatencyMS:      time.Since(start).Milliseconds(),
		Metadata:       result.Metadata,
		RenderHint:     result.RenderHint,
		StructuredData: result.StructuredData,
	}
	writeJSON(w, http.StatusOK, response)
}

func stringFromMetadata(metadata map[string]any, key string) string {
	if value, ok := metadata[key].(string); ok {
		return value
	}
	return ""
}

func intFromMetadata(metadata map[string]any, key string) int {
	if value, ok := metadata[key].(int); ok {
		return value
	}
	return 0
}

func boolFromMetadata(metadata map[string]any, key string) bool {
	if value, ok := metadata[key].(bool); ok {
		return value
	}
	return false
}

func stringSliceFromMetadata(metadata map[string]any, key string) []string {
	if value, ok := metadata[key].([]string); ok {
		return value
	}
	return nil
}

// authenticate validates the request's bearer token and writes a 401 if it's
// missing or invalid. Unlike /v1/ask, these endpoints don't run the full
// admission pipeline (no policy/rate-limit/PII concerns for resource
// management) but still require a valid identity.
// authenticate has two paths. When the listener requires client
// certificates (s.mtlsEnabled — see NewHTTPServer/Config.TLS),
// tls.RequireAndVerifyClientCert has already rejected the TLS handshake
// itself for any connection without one, so r.TLS.PeerCertificates is
// guaranteed non-empty here: identity comes straight from the certificate's
// CommonName, no JWT involved at all. Otherwise, today's Bearer-JWT flow is
// unchanged.
func (s *HTTPServer) authenticate(w http.ResponseWriter, r *http.Request) (*auth.Identity, bool) {
	if s.mtlsEnabled {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
			writeJSONError(w, http.StatusUnauthorized, "client certificate is required", nil)
			return nil, false
		}
		cn := r.TLS.PeerCertificates[0].Subject.CommonName
		if cn == "" {
			writeJSONError(w, http.StatusUnauthorized, "client certificate has no CommonName", nil)
			return nil, false
		}
		return &auth.Identity{Subject: cn, Tenant: "default"}, true
	}
	token := bearerToken(r.Header.Get("Authorization"))
	if token == "" {
		writeJSONError(w, http.StatusUnauthorized, "bearer token is required", nil)
		return nil, false
	}
	identity, err := s.validator.ValidateJWT(r.Context(), token)
	if err != nil {
		writeJSONError(w, http.StatusUnauthorized, "invalid token", err)
		return nil, false
	}
	return identity, true
}

func (s *HTTPServer) handleWhoami(w http.ResponseWriter, r *http.Request) {
	identity, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, identity)
}

// RedactedSecret is the only shape a Secret is ever returned in: no Data,
// Token, ClientKey, or Password field exists on this type at all, so there's
// no field to accidentally forget to blank out.
type RedactedSecret struct {
	Name              string    `json:"name"`
	AuthType          string    `json:"authType,omitempty"`
	CreationTimestamp time.Time `json:"creationTimestamp,omitempty"`
}

func (s *HTTPServer) handleListSecretsRedacted(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authenticate(w, r); !ok {
		return
	}
	if r.URL.Query().Get("watch") == "true" {
		events, err := s.store.WatchSecrets(r.Context())
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "watch failed", err)
			return
		}
		// Redact even in the streaming path — the same invariant
		// handleListSecretsRedacted enforces for the plain list: no route,
		// in any form, ever returns a Secret's plaintext values.
		out := make(chan watchEvent)
		go func() {
			defer close(out)
			for e := range events {
				var obj any
				if e.Object != nil {
					obj = RedactedSecret{
						Name:              e.Object.Metadata.Name,
						AuthType:          e.Object.Spec.AuthType,
						CreationTimestamp: e.Object.Metadata.CreationTimestamp,
					}
				}
				select {
				case out <- watchEvent{Type: string(e.Type), Name: path.Base(e.Key), Object: obj}:
				case <-r.Context().Done():
					return
				}
			}
		}()
		streamWatch(w, r, out)
		return
	}
	secrets, err := s.store.ListSecrets(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "list failed", err)
		return
	}
	redacted := make([]RedactedSecret, 0, len(secrets))
	for _, secret := range secrets {
		redacted = append(redacted, RedactedSecret{
			Name:              secret.Metadata.Name,
			AuthType:          secret.Spec.AuthType,
			CreationTimestamp: secret.Metadata.CreationTimestamp,
		})
	}
	writeJSON(w, http.StatusOK, redacted)
}

// mcpToolDTO is the wire shape for handleListMCPTools -- mcp.MCPTool/
// mcp.MCPParameter carry no json tags (their only prior consumer,
// GetToolsForRole, feeds an LLM prompt as text, never JSON), so this gives
// the response the same camelCase convention as every other endpoint
// without changing those internal types.
type mcpToolDTO struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Parameters  []mcpParameterDTO `json:"parameters,omitempty"`
	DataSource  string            `json:"dataSource"`
}

type mcpParameterDTO struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Description string   `json:"description,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Enum        []string `json:"enum,omitempty"`
}

// handleListMCPTools lists every tool exposed by DataSources that are
// currently active (Status.Phase == resource.PhaseReady) -- unlike
// mcp.MCPRegistry.GetToolsForRole, which is scoped to one role's policy to
// build the LLM's tool-choice prompt, this is the caller-facing "what tools
// does Sentinel currently have access to" listing (e.g. for the UI or an
// operator), across every connected datasource regardless of policy.
//
// Each datasource's tools are fetched with a live tools/list call against
// its already-connected mcp.MCPClient (the one DatasourceController built
// for it via buildMCPClient), so this goes out over whichever transport
// (http/stdio/sse) that datasource is configured with -- exactly like a
// real tool call would, not a stale cache. There are no call arguments
// here to detokenize (tools/list takes none — argument detokenization only
// applies to an actual tools/call, see SentinelMCPServer.Execute in
// gateway.go), but tool Description/parameter text comes from an external
// MCP server Sentinel doesn't control, so the assembled list still goes
// through masking.MaskJSON -- the same free-text PII sweep every other
// response leaving Sentinel gets -- before it's written out.
func (s *HTTPServer) handleListMCPTools(w http.ResponseWriter, r *http.Request) {
	identity, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	role := ""
	if len(identity.Roles) > 0 {
		role = identity.Roles[0]
	}

	datasources, err := s.store.ListDataSources(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "list failed", err)
		return
	}

	toolEntries := make([]mcpToolDTO, 0)
	for _, ds := range datasources {
		if ds.Status.Phase != resource.PhaseReady {
			continue // not active -- e.g. Degraded/AuthenticationFailed/Pending
		}
		entry, ok := s.mcpRegistry.Get(ds.Metadata.Name)
		if !ok || entry.Client == nil {
			continue
		}
		discovered, err := entry.Client.Discover(r.Context())
		if err != nil {
			if s.logger != nil {
				s.logger.Warn("mcp tools/list failed", zap.String("datasource", ds.Metadata.Name), zap.Error(err))
			}
			continue // one datasource's transport erroring shouldn't fail the whole listing
		}
		for _, tool := range discovered {
			params := make([]mcpParameterDTO, 0, len(tool.Parameters))
			for _, p := range tool.Parameters {
				params = append(params, mcpParameterDTO{
					Name:        p.Name,
					Type:        p.Type,
					Description: p.Description,
					Required:    p.Required,
					Enum:        p.Enum,
				})
			}
			toolEntries = append(toolEntries, mcpToolDTO{
				Name:        tool.Name,
				Description: tool.Description,
				Parameters:  params,
				DataSource:  ds.Metadata.Name,
			})
		}
	}

	raw, err := json.Marshal(toolEntries)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "encode failed", err)
		return
	}
	masked, _, err := masking.MaskJSON(role, raw)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "mask failed", err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(masked)
}

func (s *HTTPServer) handleApply(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authenticate(w, r); !ok {
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "failed to read request body", err)
		return
	}
	var peek struct {
		Kind string `yaml:"kind"`
	}
	if err := yaml.Unmarshal(body, &peek); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid resource", err)
		return
	}
	endpoint, ok := s.resourcesByKind[peek.Kind]
	if !ok {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("unknown kind %q", peek.Kind), nil)
		return
	}
	obj, err := endpoint.apply(r.Context(), body)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "apply failed", err)
		return
	}
	writeJSON(w, http.StatusOK, obj)
}

// handleResourceList also serves ?watch=true (the same convention the
// Kubernetes API server uses on its list endpoints): instead of one JSON
// array, the response becomes a long-lived stream of newline-delimited
// watchEvent objects, one per change, until the client disconnects.
func (s *HTTPServer) handleResourceList(endpoint resourceEndpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.authenticate(w, r); !ok {
			return
		}
		if r.URL.Query().Get("watch") == "true" {
			if endpoint.watch == nil {
				writeJSONError(w, http.StatusNotImplemented, "watch is not supported for this resource", nil)
				return
			}
			events, err := endpoint.watch(r.Context())
			if err != nil {
				writeJSONError(w, http.StatusInternalServerError, "watch failed", err)
				return
			}
			streamWatch(w, r, events)
			return
		}
		items, err := endpoint.list(r.Context())
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "list failed", err)
			return
		}
		writeJSON(w, http.StatusOK, items)
	}
}

// streamWatch writes one JSON object per line for every event on events,
// flushing after each one, until events closes or the client disconnects.
func streamWatch(w http.ResponseWriter, r *http.Request, events <-chan watchEvent) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "streaming not supported", nil)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	enc := json.NewEncoder(w)
	for {
		select {
		case event, ok := <-events:
			if !ok {
				return
			}
			if err := enc.Encode(event); err != nil {
				return
			}
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func (s *HTTPServer) handleResourceGet(endpoint resourceEndpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.authenticate(w, r); !ok {
			return
		}
		obj, err := endpoint.get(r.Context(), r.PathValue("name"))
		if err != nil {
			writeJSONError(w, http.StatusNotFound, "not found", err)
			return
		}
		writeJSON(w, http.StatusOK, obj)
	}
}

func (s *HTTPServer) handleResourceDelete(endpoint resourceEndpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.authenticate(w, r); !ok {
			return
		}
		if err := endpoint.delete(r.Context(), r.PathValue("name")); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "delete failed", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *HTTPServer) handleAudit(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authenticate(w, r); !ok {
		return
	}
	tail := 20
	if raw := r.URL.Query().Get("tail"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			tail = parsed
		}
	}
	records, err := s.store.ListAuditRecords(r.Context(), r.URL.Query().Get("tenant"))
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "audit query failed", err)
		return
	}
	sort.Slice(records, func(i, j int) bool { return records[i].Spec.Timestamp > records[j].Spec.Timestamp })
	if len(records) > tail {
		records = records[:tail]
	}
	writeJSON(w, http.StatusOK, records)
}

func bearerToken(header string) string {
	if !strings.HasPrefix(strings.ToLower(header), "bearer ") {
		return ""
	}
	return strings.TrimSpace(header[len("Bearer "):])
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeJSONError(w http.ResponseWriter, status int, message string, err error) {
	if err != nil {
		if message == "" {
			message = err.Error()
		} else {
			message = fmt.Sprintf("%s: %v", message, err)
		}
	}
	writeJSON(w, status, map[string]any{"error": message})
}
