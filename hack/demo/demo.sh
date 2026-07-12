#!/usr/bin/env bash
# demo.sh backs the `make demo-*` targets (see ../../Makefile): it builds
# sentinel-server/sentinelctl plus the two throwaway fake_llm/fake_mcp
# servers, starts them in the background, applies the manifests in
# resources/, and tears everything down again. Not meant to be run in CI —
# this is a local, interactive "kick the tires" environment.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
BIN_DIR="$ROOT/bin"
DEMO_DIR="$BIN_DIR/demo"
PID_FILE="$DEMO_DIR/pids"

LLM_ADDR="${DEMO_LLM_ADDR:-127.0.0.1:9101}"
MCP_ADDR="${DEMO_MCP_ADDR:-127.0.0.1:9102}"
SERVER_ADDR="${DEMO_SERVER_ADDR:-127.0.0.1:8080}"
# sentinel-server defaults to running its own embedded etcd (see
# internal/config/loader.go's Default()) rather than the process-local
# MemoryClient -- these two just namespace its data/listen addresses under
# $DEMO_DIR like every other demo artifact, and pick ports distinct from
# etcd's own upstream defaults (2379/2380) so this doesn't collide with a
# real etcd already running on the machine.
ETCD_CLIENT_ADDR="${DEMO_ETCD_CLIENT_ADDR:-127.0.0.1:9103}"
ETCD_PEER_ADDR="${DEMO_ETCD_PEER_ADDR:-127.0.0.1:9104}"

cmd_build() {
	mkdir -p "$BIN_DIR"
	CGO_ENABLED=0 go build -o "$BIN_DIR/sentinel-server" "$ROOT/cmd/sentinel-server"
	CGO_ENABLED=0 go build -o "$BIN_DIR/sentinelctl" "$ROOT/cmd/sentinelctl"
	CGO_ENABLED=0 go build -o "$BIN_DIR/fake_llm" "$ROOT/hack/demo/fakellm"
	# hack/demo/fakemcp is its own Go module (see its go.mod) so it can
	# depend on the official MCP SDK without pulling that dependency tree
	# into the main module -- go.work at the repo root is what lets this
	# build command resolve it regardless of CWD. NOTE: this binary is now
	# a real MCP-spec server (stdio/Streamable HTTP via the official SDK,
	# with the initialize handshake and, for HTTP, SSE-framed responses).
	# cmd_up below launches it correctly (MCP_TRANSPORT=http, matching
	# env vars) so it actually binds $MCP_ADDR, but internal/mcp's own
	# HTTPClient still can't complete the real MCP handshake or parse
	# SSE-framed responses -- so Sentinel itself still can't talk to it
	# as a live DataSource. That's a separate, larger piece of work
	# (updating internal/mcp's client), left out of scope here.
	CGO_ENABLED=0 go build -o "$BIN_DIR/fake_mcp" "$ROOT/hack/demo/fakemcp/cmd/server"
	echo "built sentinel-server, sentinelctl, fake_llm, fake_mcp into $BIN_DIR"
}

cmd_up() {
	if [ -f "$PID_FILE" ]; then
		echo "demo already appears to be running (found $PID_FILE) -- run 'make demo-down' first" >&2
		exit 1
	fi
	mkdir -p "$DEMO_DIR"
	: >"$PID_FILE"

	"$BIN_DIR/fake_llm" "$LLM_ADDR" >"$DEMO_DIR/llm.log" 2>&1 &
	echo $! >>"$PID_FILE"
	# fake_mcp (hack/demo/fakemcp) reads its config from the environment,
	# not argv -- see internal/config/config.go. MCP_TRANSPORT=http makes
	# it bind $MCP_ADDR via the Streamable HTTP transport instead of the
	# stdio default (which would exit as soon as it saw EOF on stdin here).
	MCP_TRANSPORT=http PORT="$MCP_ADDR" DATA_DIRECTORY="$ROOT/testdata" \
		"$BIN_DIR/fake_mcp" >"$DEMO_DIR/mcp.log" 2>&1 &
	echo $! >>"$PID_FILE"
	sleep 1

	# --client-config.context=demo: writes/updates only the "demo" cluster/
	# user/context in sentinelconfig (see internal/clientconfig) and makes it
	# current, without disturbing any other context you already have.
	# --etcd.* below is only explicit for clarity/logging -- --etcd.embedded
	# is already the default -- pointed at $DEMO_DIR so `make demo-down`
	# (below) can wipe it for a predictable fresh start every session,
	# instead of quietly reusing state from a previous one.
	"$BIN_DIR/sentinel-server" \
		--server.address="$SERVER_ADDR" \
		--client-config.context=demo \
		--etcd.embedded \
		--etcd.data-dir="$DEMO_DIR/etcd-data" \
		--etcd.client-url="http://$ETCD_CLIENT_ADDR" \
		--etcd.peer-url="http://$ETCD_PEER_ADDR" \
		>"$DEMO_DIR/server.log" 2>&1 &
	echo $! >>"$PID_FILE"
	sleep 2

	if ! kill -0 "$(tail -n1 "$PID_FILE")" 2>/dev/null; then
		echo "sentinel-server failed to start -- check $DEMO_DIR/server.log" >&2
		cat "$DEMO_DIR/server.log" >&2
		exit 1
	fi

	echo "fake LLM listening on $LLM_ADDR (log: $DEMO_DIR/llm.log)"
	echo "fake MCP listening on $MCP_ADDR (log: $DEMO_DIR/mcp.log)"
	echo "sentinel-server listening on $SERVER_ADDR (log: $DEMO_DIR/server.log)"
	echo "sentinel-server's own etcd listening on $ETCD_CLIENT_ADDR (data: $DEMO_DIR/etcd-data)"
	echo "sentinelctl context \"demo\" written and set as current"
}

cmd_apply() {
	mkdir -p "$DEMO_DIR"
	# demo-gemini's secret is rendered here (never checked in with a real key):
	# GEMINI_API_KEY substituted into the template and applied first, so
	# 2b-provider-gemini.yaml's secretRef already resolves by the time it's
	# applied in the loop below. Without the env var, demo-gemini is left
	# applied-but-unauthenticated -- harmless, same as any other unreachable
	# provider.
	if [ -n "${GEMINI_API_KEY:-}" ]; then
		echo "== applying demo-gemini-secret (from \$GEMINI_API_KEY) =="
		sed "s#\${GEMINI_API_KEY}#${GEMINI_API_KEY}#" "$ROOT/hack/demo/resources/gemini-secret.yaml.tmpl" >"$DEMO_DIR/gemini-secret.yaml"
		"$BIN_DIR/sentinelctl" apply -f "$DEMO_DIR/gemini-secret.yaml"
	else
		echo "== \$GEMINI_API_KEY not set -- skipping demo-gemini-secret (demo-gemini provider will stay unauthenticated) =="
	fi
	for f in "$ROOT"/hack/demo/resources/*.yaml; do
		echo "== applying $(basename "$f") =="
		"$BIN_DIR/sentinelctl" apply -f "$f"
	done
}

# cmd_add_provider applies one extra LLMProvider+Secret from env vars, so
# you can point a running demo at any real provider (openai, anthropic,
# googleai, ollama, cohere, mistral, huggingface, azureopenai, deepseek,
# or any other OpenAI-compatible endpoint -- see internal/llm/factory.go
# for which of those get a native adapter vs. the generic HTTP client)
# without hand-writing YAML each time. Run after `make demo-up`.
#
# Required:
#   SENTINEL_LLM_PROVIDER   -- e.g. openai, anthropic, googleai, ollama,
#                              cohere, mistral, huggingface, azureopenai
#   SENTINEL_LLM_MODEL
#   SENTINEL_LLM_ENDPOINT
#   SENTINEL_LLM_API_KEY
# Optional (defaults match resource.LLMProviderSpec's own defaults):
#   SENTINEL_LLM_NAME            -- default: demo-$SENTINEL_LLM_PROVIDER
#   SENTINEL_LLM_METHOD          -- default: POST
#   SENTINEL_LLM_AUTH_TYPE       -- default: Bearer
#   SENTINEL_LLM_AUTH_HEADER     -- default: Authorization
#   SENTINEL_LLM_TIMEOUT_SECONDS -- default: 60
#
# Not for Bedrock: that needs an AWS key/secret/region triple, not a single
# apiKey -- see examples/bedrock-provider.yaml and apply it directly instead.
#
# Rendered to bin/demo/ (gitignored) so the real key never sits in a
# tracked file, same as demo-gemini's secret in cmd_apply above.
cmd_add_provider() {
	: "${SENTINEL_LLM_PROVIDER:?SENTINEL_LLM_PROVIDER is required, e.g. openai, anthropic, googleai, ollama, cohere, mistral, huggingface, azureopenai}"
	: "${SENTINEL_LLM_MODEL:?SENTINEL_LLM_MODEL is required}"
	: "${SENTINEL_LLM_ENDPOINT:?SENTINEL_LLM_ENDPOINT is required}"
	: "${SENTINEL_LLM_API_KEY:?SENTINEL_LLM_API_KEY is required}"

	local name="${SENTINEL_LLM_NAME:-demo-${SENTINEL_LLM_PROVIDER}}"
	local method="${SENTINEL_LLM_METHOD:-POST}"
	local auth_type="${SENTINEL_LLM_AUTH_TYPE:-Bearer}"
	local auth_header="${SENTINEL_LLM_AUTH_HEADER:-Authorization}"
	local timeout="${SENTINEL_LLM_TIMEOUT_SECONDS:-60}"
	local secret_name="${name}-secret"

	mkdir -p "$DEMO_DIR"
	local rendered="$DEMO_DIR/${name}-provider.yaml"
	cat >"$rendered" <<EOF
apiVersion: sentinel.io/v1
kind: Secret
metadata: {name: ${secret_name}}
spec: {data: {apiKey: "${SENTINEL_LLM_API_KEY}"}}
---
apiVersion: sentinel.io/v1
kind: LLMProvider
metadata: {name: ${name}}
spec:
  provider: ${SENTINEL_LLM_PROVIDER}
  model: ${SENTINEL_LLM_MODEL}
  endpoint: ${SENTINEL_LLM_ENDPOINT}
  method: ${method}
  secretRef: ${secret_name}
  authType: ${auth_type}
  authHeader: ${auth_header}
  timeoutSeconds: ${timeout}
EOF

	echo "== applying $name (provider=$SENTINEL_LLM_PROVIDER, model=$SENTINEL_LLM_MODEL) =="
	"$BIN_DIR/sentinelctl" apply -f "$rendered"
	echo "check it: $BIN_DIR/sentinelctl get provider $name -o yaml"
	echo "use it:   $BIN_DIR/sentinelctl use-provider $name"
}

cmd_status() {
	if [ ! -f "$PID_FILE" ]; then
		echo "demo is not running (no $PID_FILE)"
		exit 0
	fi
	while read -r pid; do
		if kill -0 "$pid" 2>/dev/null; then
			echo "pid $pid: running"
		else
			echo "pid $pid: NOT running"
		fi
	done <"$PID_FILE"
}

cmd_logs() {
	tail -f "$DEMO_DIR"/*.log
}

cmd_down() {
	if [ ! -f "$PID_FILE" ]; then
		echo "demo is not running (no $PID_FILE)"
		exit 0
	fi
	while read -r pid; do
		kill "$pid" 2>/dev/null || true
	done <"$PID_FILE"
	rm -f "$PID_FILE"
	# sentinel-server's embedded etcd (see cmd_up) persists real state across
	# a restart by design -- but demo.sh's contract (see the file header) is
	# a predictable fresh start every session, the same thing MemoryClient
	# gave for free before etcd became the default storage. Wiped here, not
	# in cmd_up, so a crashed/killed-outside-demo.sh session still leaves
	# its data behind for post-mortem inspection until the next explicit
	# `make demo-down`.
	rm -rf "$DEMO_DIR/etcd-data"
	echo "demo stopped"
}

case "${1:-}" in
build) cmd_build ;;
up) cmd_up ;;
apply) cmd_apply ;;
add-provider) cmd_add_provider ;;
status) cmd_status ;;
logs) cmd_logs ;;
down) cmd_down ;;
*)
	echo "usage: $0 {build|up|apply|add-provider|status|logs|down}" >&2
	exit 1
	;;
esac
