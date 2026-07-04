# Sentinel

Sentinel is a Kubernetes-inspired AI governance platform written in Go: instead of
Pods and Services, it manages LLM providers, datasources, tools, and policies as
declarative resources in etcd, reconciled by controllers, fronted by an admission
pipeline that keeps security decisions in deterministic Go code — never in the LLM.

```
sentinelctl apply -f resource.yaml
        │
        ▼
   API Server ──────► etcd
        │                │
        │          Controllers watch + reconcile
        │                │
        ▼                ▼
  Admission Pipeline   Runtime cache (providers, datasources, tools)
        │
        ▼
  Planner (LLM: intent only) → Permission Engine (deterministic) → Tool Executor
        │
        ▼
  Response Builder → Audit fan-out (etcd + NATS)
```

## Architecture

### Control plane vs. data plane

Every resource Sentinel manages — `LLMProvider`, `DataSource`, `Tool`,
`Policy`, `Secret` — is declarative: `apply`'d as YAML like a k8s manifest,
watched and reconciled by a controller, and read by the data plane through a
runtime cache. Nothing on the request-serving path reads etcd directly.

```
                              sentinelctl (apply / get / describe / ask / audit)
                                              │
                                              ▼
┌───────────────────────────────────────────────────────────────────────────────┐
│                              API Server (net/http)                            │
│  /v1/apply   /v1/{providers,datasources,tools,policies}                        │
│  /v1/secrets (write-only — no route ever returns a Secret's plaintext values)  │
│  /v1/ask   /v1/audit                                                          │
└───────────────────────┬───────────────────────────────────────┬───────────────┘
                         │ apply / get / list / delete           │ ask
                         ▼                                       ▼
                 ┌───────────────┐                    ┌───────────────────────┐
                 │     etcd      │                    │      Data plane        │
                 │ (typed store,  │                    │  (see request flow     │
                 │  one prefix    │                    │   diagram below)       │
                 │  per Kind)     │                    └───────────┬───────────┘
                 └───────┬───────┘                                │ reads
                         │ watch                                  ▼
                         ▼                              ┌────────────────────────┐
        ┌─────────────────────────────────┐             │     Runtime caches      │
        │            Controllers          │───write────►│ Provider / Datasource / │
        │  Provider · Datasource · Tool ·  │             │       Tool cache        │
        │  Policy · Secret · Audit         │             └────────────────────────┘
        └────────────────┬─────────────────┘
                         │ DatasourceController, for Type: mcp
                         ▼
              ┌───────────────────────────┐      JSON-RPC 2.0      ┌───────────────────┐
              │    internal/mcp client     │◄────(http/stdio/sse)──►│  External MCP      │
              │  + per-role tool registry   │      _sentinel meta:   │  servers (bankA,    │
              │  (GetToolsForRole scopes    │    tenant_id/user_id/  │  fraud-mcp, etc.)   │
              │   tools by Policy)          │      request_id        └───────────────────┘
              └───────────────────────────┘
```

### Request flow (`sentinelctl ask` → answer)

The admission pipeline always runs first; everything after that branches on
the query classifier's verdict. A `knowledge` query never reaches a
datasource, MCP server, or Token Vault, by construction — there is no code
path from `handleKnowledge` to either. A `grounded`/`hybrid` query gets a
request-scoped **Token Vault** before the Planner ever sees it: sensitive
entities (account numbers, SSNs, cards, IBANs, PANs, IFSCs, phone numbers,
emails, and optionally customer names) are replaced with UUID tokens, so the
LLM only ever sees `ACCT-<uuid>`-style placeholders — never a real value.
Real values only ever exist again, briefly, inside `SentinelMCPServer`,
immediately before a tool call leaves the process toward a data provider.

```
POST /v1/ask
     │
     ▼
┌────────────────────────────────────────────────────────────────────────┐
│ Admission pipeline (internal/admission) — each step is pluggable        │
│ Authentication (JWT) → Authorization (rbac) → Policy (coarse role       │
│ gate) → RateLimit → PIIScanner (flags, doesn't block) → PromptBuilder   │
│ (builds a masked tool-selection prompt — used only by grounded/hybrid)  │
└────────────────────────────────────┬───────────────────────────────────┘
                                     ▼
                     ┌───────────────────────────────┐
                     │        Query Classifier        │
                     │      (internal/classifier)     │
                     │  rule pass first, LLM escalation│
                     │  only on low confidence, always │
                     │   falls back to the rule result │
                     └────────────────┬───────────────┘
                                     │
             ┌───────────────────────┼─────────────────────────────┐
             ▼                       ▼                             ▼
        knowledge                grounded                       hybrid
   (no Vault, no MCP,             │                               │
    straight to the LLM)          └───────────────┬───────────────┘
             │                                     ▼
             │                     ┌──────────────────────────────────────┐
             │                     │  [NEW] Token Vault (internal/vault)   │
             │                     │  v := vault.New()                     │
             │                     │  defer v.Purge()  ← registered FIRST, │
             │                     │    so it runs LAST (defers are LIFO), │
             │                     │    guaranteed even on panic            │
             │                     └──────────────────┬────────────────────┘
             │                                        ▼
             │                     ┌──────────────────────────────────────┐
             │                     │ [NEW] Entity Extractor                │
             │                     │ (internal/tokenizer)                  │
             │                     │ Layer 1: regex (always) — CARD > ACCT │
             │                     │  > IBAN > SSN > PAN > IFSC > PHONE >  │
             │                     │  EMAIL, priority-ordered, overlap-safe │
             │                     │ Layer 2: optional LLM name extraction, │
             │                     │  best-effort, never fails the request │
             │                     │ query → "...account ACCT-a1b2c3d4..." │
             │                     └──────────────────┬────────────────────┘
             │                                        ▼
             │                            planner.Plan()  /  handleGrounded()
             │                            (LLM sees ONLY the tokenized query;
             │                             its tool-call args may echo a token
             │                             back, e.g. account_id: "ACCT-a1b2..")
             │                                        │
             │                                        ▼
             │                     Permission Engine (deterministic —
             │                     the LLM never makes this decision)
             │                                        │
             │                                        ▼
             │                     ┌──────────────────────────────────────┐
             │                     │ [NEW] SentinelMCPServer                │
             │                     │ (internal/dataplane/gateway.go)        │
             │                     │ 1. detokenize args via the Vault       │
             │                     │    (real value re-enters, in-process   │
             │                     │     only, for this call's span)        │
             │                     │ 2. call the real Executor: native      │
             │                     │    tools.Registry OR mcp.Registry       │
             │                     │ 3. drop the real-args reference        │
             │                     │    immediately after the call returns  │
             │                     └──────────────────┬────────────────────┘
             │                                        │ raw (unmasked) result
             ▼                                        ▼
     masking.MaskText                Response Builder → masking.MaskText / MaskJSON
     (direct LLM answer)             (hybrid: masked data + question feed a
             │                        follow-up planner.Generate() call)
             │                                        │
             └────────────────────┬───────────────────┘
                                  ▼
              AuditRecord (etcd + NATS fan-out) — query_type / classified_by /
              confidence / reasoning / tool / datasource / denial reason, plus
              [NEW] tokenized_query (never the raw one), entities_tokenized,
              tokens_used (token IDs only, never real values), and
              vault_purged — all empty/false for a knowledge query, since no
              Vault was ever created for one
                                  │
                                  ▼
                          AskResponse → sentinelctl
```

## Quickstart

```bash
make build          # bin/sentinel-server, bin/sentinelctl
make test           # go test ./...
make test-race      # same, with the race detector

# terminal 1
make run-server

# terminal 2
export SENTINELCONFIG=/tmp/sentinelconfig.yaml   # or use your real ~/.sentinel/config.yaml

TOKEN=$(bin/sentinelctl token issue --subject you@example.com --tenant acme --roles support \
  --secret sentinel-dev-secret --issuer sentinel --audience sentinelctl)

bin/sentinelctl login --server http://127.0.0.1:8080 --token "$TOKEN"
bin/sentinelctl ask "show failed transactions last 10 hours"
bin/sentinelctl audit --tail 5
```

`ask` works out of the box against a built-in rule-based fallback provider (no
setup needed). To route through a real LLM:

```yaml
# secret.yaml
apiVersion: sentinel.io/v1
kind: Secret
metadata: {name: openai-secret}
spec: {data: {apiKey: sk-...}}
---
# provider.yaml
apiVersion: sentinel.io/v1
kind: LLMProvider
metadata: {name: openai-prod}
spec:
  provider: openai
  model: gpt-4o
  endpoint: https://api.openai.com/v1/chat/completions
  method: POST
  secretRef: openai-secret
  authType: Bearer
```

```bash
bin/sentinelctl apply -f secret.yaml
bin/sentinelctl apply -f provider.yaml
bin/sentinelctl get providers          # Pending -> Connecting -> Ready
bin/sentinelctl use-provider openai-prod
bin/sentinelctl ask "..."
```

## What's implemented

- **Resource model + storage** (`internal/resource`, `internal/storage`): typed
  Get/Put/Delete/List/Watch over an etcd or in-memory backend, one file per kind
  (`LLMProvider`, `DataSource`, `Tool`, `Policy`, `Secret`, `AuditRecord`, `User`, `Role`).
  `Policy` is scoped per-datasource (`PolicySpec{Role, AllowedDataSources
  []DataSourceAccess{Name, AllowedTools, DeniedTools}}`), not a single global
  allow/deny-tools list — needed because two different MCP servers can expose
  tools with the same name. `Secret` has a redacting `String()` method so a
  stray log line can never leak `Token`/`ClientKey`/`Password`.
- **Controller framework** (`internal/workqueue`, `internal/informer`,
  `internal/controllers`): a deduplicating, heap-based-backoff work queue; a
  client-go-style local Indexer (list + watch + relist-on-failure + periodic
  resync); six controllers (Provider, Datasource, Tool, Policy, Secret, Audit)
  reconciling into runtime caches, run together by a `Manager` that's wired
  into `runtime.Build`. `DatasourceController` speaks real MCP (see below) for
  `Type: mcp` datasources; `SecretController` re-reconciles dependent
  DataSources on credential rotation with no restart needed.
- **MCP client + registry** (`internal/mcp`): a Model Context Protocol client
  (JSON-RPC 2.0 over HTTP, stdio, or SSE transport — SSE has no MCP-standard
  wire format, so it's an honest fallback to HTTP semantics) plus a
  thread-safe registry that discovers a datasource's tools once (at
  reconcile time) and re-scopes them per request against the caller's role's
  policy. Every tool call carries a `_sentinel` metadata block
  (`tenant_id`/`user_id`/`request_id`) for governance and audit.
- **Query classifier** (`internal/classifier`): classifies each `ask` as
  knowledge / grounded / hybrid before planning — fast rule-based pass first,
  optional LLM escalation only on low confidence, always falling back to the
  rule result if the LLM call fails or replies unparseably. Purely
  conversational or definitional questions never trigger a tool/MCP call.
- **Admission pipeline** (`internal/admission`): Authentication → Authorization
  → Policy → RateLimit → PIIScanner → PromptBuilder, each a pluggable handler;
  role-based masking (`internal/masking`, handles both JSON objects and
  arrays) happens before the LLM ever sees fetched data — native tool results
  and MCP tool results both pass through it.
- **Real LLM providers** (`internal/llm`): a generic OpenAI-chat-completions-
  compatible HTTP client, configured entirely from `LLMProviderSpec`
  (endpoint/method/authType/authHeader/timeout) — no per-provider code
  branches. Credentials are never stored in the spec, only a `secretRef`,
  resolved at reconcile time.
- **Tokenization Gateway** (`internal/vault`, `internal/tokenizer`,
  `internal/dataplane/gateway.go`): for grounded/hybrid queries, sensitive
  entities (account numbers, SSNs, cards, IBANs, PANs, IFSCs, phone numbers,
  emails, optionally customer names) are replaced with UUID tokens before
  the query ever reaches the Planner's LLM call — the LLM only ever sees
  e.g. `ACCT-a1b2c3d4-...`. Real values live only in a request-scoped,
  in-memory Vault (never etcd, never a log), get swapped back in by
  `SentinelMCPServer` immediately before a tool call leaves the process
  toward a data provider, and are zeroed and purged via a deferred call
  guaranteed to run even on panic. Knowledge queries never create a Vault
  at all. See the request flow diagram above.
- **Data plane** (`internal/dataplane`): the planner builds its tool list
  per-request from native tools plus whatever the caller's role's policy
  allows on each connected MCP datasource, branching on the classifier's
  result (knowledge queries skip tool-planning entirely; hybrid queries run a
  grounded fetch then a follow-up generation combining it with the question).
  A deterministic permission engine checks the LLM's proposed tool call
  against policy — the LLM never makes that decision — the executor routes to
  either the native tool registry or the MCP registry by datasource, and the
  response builder masks the result by role.
- **API server** (`internal/apiserver`): `/v1/ask`, `/v1/whoami`,
  `/v1/apply` (Kind-dispatched YAML), resource CRUD for providers/datasources/
  tools/policies, `/v1/audit`, `/v1/secrets` (name/type/age only — no route
  anywhere returns a secret's plaintext values).
- **`sentinelctl`**: `login`, `use-provider`, `apply`, `get` (incl.
  `secrets`, with kubectl-style `AGE` columns), `describe`, `ask`, `audit`,
  `token issue` — one file and one `NewCmdXxx` constructor per command,
  mirroring kubectl's `cmd/kubectl/cmd/` pattern. Server/token/provider
  resolve from flags > env > `~/.sentinel/config.yaml` (`$SENTINELCONFIG` to
  override).
- **Audit fan-out**: every `/v1/ask` call persists a `resource.AuditRecord`
  (sync write, includes the classifier result and, for denials, the reason)
  and publishes to NATS if configured, independent consumers.
- **`examples/`**: one YAML per resource kind, including both MCP transport
  styles (http+jwt, stdio+mtls) and a plain non-MCP datasource — see that
  folder's files for the exact shapes.

## What's not implemented yet

- **Classifier LLM escalation has no model wired in**: `runtime.Build` passes
  `nil` for it (`classifier.NewHybridClassifier(nil, logger)`) — there's no
  "classifier model" concept in the resource schema yet, so low-confidence
  queries always resolve via the rule fallback today.
- **RBAC** (`internal/rbac`): role-membership only, no verb/resource-scoped
  rules (`PolicyRule{Verbs, APIGroups, Resources, ResourceNames}` — deferred
  as its own design pass, since it reshapes the Policy/Role YAML schema).
- **`Role`/`User` resources**: the types and storage layer exist, but aren't
  wired into the HTTP apply endpoints — role membership comes from the JWT's
  `roles` claim (`sentinelctl token issue --roles ...`), not a stored object.
- **`internal/secrets`**: interface only, no rotation/rehydration manager
  beyond what `SecretController` already does (re-enqueue dependents on
  change).
- **`internal/metrics`**: interface only, no Prometheus wiring.
- **`internal/controlplane`**: interface only, unused.
- **gRPC**: the spec called for gRPC + grpc-gateway; what exists is a plain
  `net/http` server. Neither is a dependency anymore (removed as unused —
  see Housekeeping below); re-add if this gets built.
- **Tools**: only `SearchTransactions` (against an in-memory fake Postgres)
  is implemented as a *native* tool; `SearchLogs`, `GetCustomer`,
  `GenerateReport`, `FindFraud`, `RefundPayment`, `QueryElastic` are not —
  though equivalent functionality can now come from a real MCP server
  instead of a native Go implementation.
- **MCP SSE transport** has no real wire format — the spec never defined
  one, so `SSEClient` is a documented fallback to HTTP semantics, not a real
  Server-Sent-Events implementation.
- No `sentinelctl delete` command (server/SDK support it, no CLI exposed).
- No multi-context `sentinelconfig` (kubeconfig-style multiple logins) — one
  cached server/token/provider today.
- No systemd/Terraform deploy artifacts.

## Housekeeping

- `internal/deps` (a blank-import pin file) previously pinned `casbin`,
  `grpc-gateway`, `prometheus`, and `testify` with zero real usage anywhere
  in the codebase — removed, and `go mod tidy` dropped them (and bcrypt,
  after removing the unused `BcryptHasher` in `internal/auth`) from `go.mod`
  entirely. `internal/rbac`, `internal/secrets`, `internal/metrics`,
  `internal/controlplane` remain as intentional TODO-stubbed roadmap
  packages (see "What's not implemented yet"), left in place on purpose.

## Layout

```
cmd/sentinel-server/   # API server + controller manager binary
cmd/sentinelctl/       # CLI (cmd/ subpackage: one file per command)
internal/              # everything else — see package doc comments
internal/mcp/          # MCP client (http/stdio/sse) + per-role tool registry
internal/classifier/   # knowledge/grounded/hybrid query classification
internal/vault/        # request-scoped Token Vault (token <-> real value)
internal/tokenizer/    # entity extraction: query text -> tokenized text
examples/              # one example YAML per resource kind
pkg/sdk/                # HTTP client used by sentinelctl and external callers
pkg/proto/, pkg/version/  # not yet used
api/v1/                 # duplicate of internal/resource types; unused, candidate for removal
```

## Testing

```bash
make test        # go test ./...
make test-race    # go test -race ./... — recommended, this is concurrency-heavy code

# just the newest pieces:
go test ./internal/classifier/... -v
go test ./internal/mcp/... -v
go test ./internal/vault/... -race -v
go test ./internal/tokenizer/... -race -v
go test ./internal/dataplane/... -race -v
go test ./internal/runtime/... -run 'TestKnowledgeQuery|TestGroundedQueryViaMCP|TestHybridQuery|TestDeniedToolBlocked' -v
go test ./internal/runtime/... -run TestTokenizationGateway -v
```

Coverage: `internal/workqueue` (dedup/backoff/heap-timer), `internal/informer`
(relist/watch/resync), `internal/controllers` (full reconcile loops against an
in-memory etcd, including MCP datasource reconciliation), `internal/llm`
(HTTP provider against a mocked server), `internal/classifier` (rule
examples, confidence thresholds, LLM escalation/fallback), `internal/mcp`
(client wire format, registry per-role scoping, a reusable mock MCP server),
`internal/vault` (tokenize idempotency, purge-zeroes-memory, concurrent
access), `internal/tokenizer` (per-entity-type extraction, priority/overlap
resolution, optional LLM name layer), `internal/dataplane` (SentinelMCPServer
detokenization + passthrough behavior), `internal/runtime` (end-to-end tests:
JWT → admission → classify → tokenize → planner → tool/MCP → masked response
→ audit record, for all query/permission/tokenization scenarios).
