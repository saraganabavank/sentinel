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
- **Controller framework** (`internal/workqueue`, `internal/informer`,
  `internal/controllers`): a deduplicating, heap-based-backoff work queue; a
  client-go-style local Indexer (list + watch + relist-on-failure + periodic
  resync); six controllers (Provider, Datasource, Tool, Policy, Secret, Audit)
  reconciling into runtime caches, run together by a `Manager` that's wired
  into `runtime.Build`.
- **Admission pipeline** (`internal/admission`): Authentication → Authorization
  → Policy → RateLimit → PIIScanner → PromptBuilder, each a pluggable handler;
  role-based masking (`internal/masking`) happens in PromptBuilder, before the
  LLM ever sees the data.
- **Real LLM providers** (`internal/llm`): a generic OpenAI-chat-completions-
  compatible HTTP client, configured entirely from `LLMProviderSpec`
  (endpoint/method/authType/authHeader/timeout) — no per-provider code
  branches. Credentials are never stored in the spec, only a `secretRef`,
  resolved at reconcile time.
- **Data plane** (`internal/dataplane`): planner selects a provider by name
  from the runtime cache (falling back to a built-in "local" rule-based
  provider), a deterministic permission engine checks the LLM's proposed tool
  call against policy, the tool executor runs it, the response builder masks
  the result by role.
- **API server** (`internal/apiserver`): `/v1/ask`, `/v1/whoami`,
  `/v1/apply` (Kind-dispatched YAML), resource CRUD for providers/datasources/
  tools/policies, `/v1/audit`. Secrets are write-only over HTTP — there is no
  route that reads one back.
- **`sentinelctl`**: `login`, `use-provider`, `apply`, `get`, `describe`,
  `ask`, `audit`, `token issue` — one file and one `NewCmdXxx` constructor per
  command, mirroring kubectl's `cmd/kubectl/cmd/` pattern. Server/token/
  provider resolve from flags > env > `~/.sentinel/config.yaml`
  (`$SENTINELCONFIG` to override).
- **Audit fan-out**: every `/v1/ask` call persists a `resource.AuditRecord`
  (sync write) and publishes to NATS if configured, independent consumers.

## What's not implemented yet

- **RBAC** (`internal/rbac`): role-membership only, no verb/resource-scoped
  rules (`PolicyRule{Verbs, APIGroups, Resources, ResourceNames}` — deferred
  as its own design pass, since it reshapes the Policy/Role YAML schema).
- **`internal/secrets`**: interface only, no rotation/rehydration manager
  beyond what `SecretController` already does (re-enqueue dependents on
  change).
- **`internal/metrics`**: interface only, no Prometheus wiring.
- **`internal/controlplane`**: interface only, unused.
- **gRPC**: the spec called for gRPC + grpc-gateway; what exists is a plain
  `net/http` server. `grpc`/`grpc-gateway` are pinned as dependencies but
  nothing uses them yet.
- **Tools**: only `SearchTransactions` (against an in-memory fake Postgres)
  is implemented; `SearchLogs`, `GetCustomer`, `GenerateReport`, `FindFraud`,
  `RefundPayment`, `QueryElastic` are not.
- No `sentinelctl delete` command (server/SDK support it, no CLI exposed).
- No multi-context `sentinelconfig` (kubeconfig-style multiple logins) — one
  cached server/token/provider today.
- No systemd/Terraform deploy artifacts.

## Layout

```
cmd/sentinel-server/   # API server + controller manager binary
cmd/sentinelctl/       # CLI (cmd/ subpackage: one file per command)
internal/              # everything else — see package doc comments
pkg/sdk/                # HTTP client used by sentinelctl and external callers
pkg/proto/, pkg/version/  # not yet used
api/v1/                 # duplicate of internal/resource types; unused, candidate for removal
```

## Testing

```bash
make test        # go test ./...
make test-race    # go test -race ./... — recommended, this is concurrency-heavy code
```

Coverage: `internal/workqueue` (dedup/backoff/heap-timer), `internal/informer`
(relist/watch/resync), `internal/controllers` (full reconcile loops against an
in-memory etcd), `internal/llm` (HTTP provider against a mocked server),
`internal/runtime` (one end-to-end test: JWT → admission → planner → tool →
masked response → audit record).
