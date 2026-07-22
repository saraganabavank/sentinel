#!/usr/bin/env bash
# demo.sh backs the `make demo-*` targets (see ../../Makefile): it builds
# sentinel-server/sentinelctl plus the two throwaway fake_llm/fake_mcp
# servers, starts them in the background, applies the manifests in
# resources/, and tears everything down again. Not meant to be run in CI —
# this is a local, interactive "kick the tires" environment.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
# DEMO_BIN_DIR: same override pattern as DEMO_LLM_ADDR etc. below -- lets
# verification/testing point an entire demo session at a scratch directory
# instead of the real repo's bin/, without touching this script's logic.
BIN_DIR="${DEMO_BIN_DIR:-$ROOT/bin}"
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

# prompt_git_backup asks whether to enable the GitBackup disaster-recovery
# mechanism for this demo session, and if so collects+verifies a repo URL/
# username/token *before* sentinel-server ever starts (sentinelctl gitbackup
# verify runs entirely client-side, no server needed for that check). State
# is written to $DEMO_DIR/git-backup-state so the later `demo.sh apply` call
# -- a separate process, run after sentinel-server is actually up -- can
# apply the matching Secret+GitBackup resource. Skips the prompt entirely
# (defaults to disabled) when stdin isn't a terminal, so this never hangs a
# non-interactive invocation.
prompt_git_backup() {
	GIT_BACKUP_ENABLED=false
	GIT_BACKUP_REPO_URL=""
	GIT_BACKUP_USERNAME=""
	GIT_BACKUP_TOKEN_FILE=""

	if [ ! -t 0 ]; then
		echo "git backup: stdin is not a terminal, skipping prompt (disabled for this demo)"
	else
		local enable=""
		read -r -p "Enable git backup for this demo (push resource state to a git repo)? [y/N] " enable || true
		case "$enable" in
		[Yy]*)
			local url="" username="" token=""
			read -r -p "Git repo URL (e.g. https://github.com/your-org/sentinel-backup.git): " url
			read -r -p "Git username [x-access-token]: " username
			username="${username:-x-access-token}"
			read -r -s -p "Git token: " token
			echo

			if [ -z "$url" ] || [ -z "$token" ]; then
				echo "git backup: repo URL and token are both required -- disabling git backup for this demo" >&2
			else
				mkdir -p "$DEMO_DIR"
				local token_file="$DEMO_DIR/git-backup-token"
				(umask 077 && printf '%s' "$token" >"$token_file")
				unset token

				echo "verifying git repo URL and token..."
				if "$BIN_DIR/sentinelctl" gitbackup verify \
					--repo-url="$url" --username="$username" --token-file="$token_file"; then
					echo "git backup verified -- enabling for this demo session"
					GIT_BACKUP_ENABLED=true
					GIT_BACKUP_REPO_URL="$url"
					GIT_BACKUP_USERNAME="$username"
					GIT_BACKUP_TOKEN_FILE="$token_file"
				else
					echo "git backup verification failed -- continuing WITHOUT git backup for this demo" >&2
					rm -f "$token_file"
				fi
			fi
			;;
		*)
			echo "git backup disabled for this demo"
			;;
		esac
	fi

	mkdir -p "$DEMO_DIR"
	{
		printf 'GIT_BACKUP_ENABLED=%s\n' "$GIT_BACKUP_ENABLED"
		printf 'GIT_BACKUP_REPO_URL=%q\n' "$GIT_BACKUP_REPO_URL"
		printf 'GIT_BACKUP_USERNAME=%q\n' "$GIT_BACKUP_USERNAME"
		printf 'GIT_BACKUP_TOKEN_FILE=%q\n' "$GIT_BACKUP_TOKEN_FILE"
	} >"$DEMO_DIR/git-backup-state"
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

	prompt_git_backup

	# --client-config.context=demo: writes/updates only the "demo" cluster/
	# user/context in sentinelconfig (see internal/clientconfig) and makes it
	# current, without disturbing any other context you already have.
	# --etcd.* below is only explicit for clarity/logging -- --etcd.embedded
	# is already the default -- pointed at $DEMO_DIR so `make demo-down`
	# (below) can wipe it for a predictable fresh start every session,
	# instead of quietly reusing state from a previous one.
	# --jwt.ttl-seconds=0: the bootstrap admin token this writes into
	# sentinelconfig (see writeClientConfig in cmd/sentinel-server) never
	# expires -- this is a local, throwaway demo environment, not something
	# exposed beyond localhost, so there's no reason to have it go stale and
	# force a `make demo` restart just to keep using it.
	server_args=(
		--server.address="$SERVER_ADDR"
		--client-config.context=demo
		--jwt.ttl-seconds=0
		--etcd.embedded
		--etcd.data-dir="$DEMO_DIR/etcd-data"
		--etcd.client-url="http://$ETCD_CLIENT_ADDR"
		--etcd.peer-url="http://$ETCD_PEER_ADDR"
	)
	# --git-backup.*: only added when prompt_git_backup above collected and
	# verified a repo URL/token -- this is the bootstrap-restore path (see
	# internal/gitbackup.RestoreIfEmpty), a no-op unless this demo etcd is
	# genuinely empty of GitBackup resources. Ongoing sync additionally
	# needs an applied GitBackup resource, which cmd_apply below adds once
	# the server is actually up.
	if [ "$GIT_BACKUP_ENABLED" = true ]; then
		server_args+=(
			--git-backup.enabled
			--git-backup.repo-url="$GIT_BACKUP_REPO_URL"
			--git-backup.username="$GIT_BACKUP_USERNAME"
			--git-backup.token-file="$GIT_BACKUP_TOKEN_FILE"
			--git-backup.work-dir="$DEMO_DIR/git-backup"
		)
	fi

	"$BIN_DIR/sentinel-server" "${server_args[@]}" \
		>"$DEMO_DIR/server.log" 2>&1 &
	echo $! >>"$PID_FILE"

	# Poll /healthz instead of a fixed sleep: startup time isn't constant --
	# e.g. --git-backup.enabled adds a synchronous git clone (see
	# internal/gitbackup.RestoreIfEmpty) before the HTTP listener ever binds,
	# which a short fixed sleep can undershoot, leaving the very next `demo.sh
	# apply` to hit connection-refused against a process that's alive
	# (kill -0 would say so) but not yet actually serving.
	local waited=0
	until curl -fsS -o /dev/null "http://$SERVER_ADDR/healthz" 2>/dev/null; do
		if ! kill -0 "$(tail -n1 "$PID_FILE")" 2>/dev/null; then
			echo "sentinel-server failed to start -- check $DEMO_DIR/server.log" >&2
			cat "$DEMO_DIR/server.log" >&2
			exit 1
		fi
		if [ "$waited" -ge 30 ]; then
			echo "sentinel-server did not become healthy within 30s -- check $DEMO_DIR/server.log" >&2
			cat "$DEMO_DIR/server.log" >&2
			exit 1
		fi
		sleep 1
		waited=$((waited + 1))
	done

	echo "fake LLM listening on $LLM_ADDR (log: $DEMO_DIR/llm.log)"
	echo "fake MCP listening on $MCP_ADDR (log: $DEMO_DIR/mcp.log)"
	echo "sentinel-server listening on $SERVER_ADDR (log: $DEMO_DIR/server.log)"
	echo "sentinel-server's own etcd listening on $ETCD_CLIENT_ADDR (data: $DEMO_DIR/etcd-data)"
	echo "sentinelctl context \"demo\" written and set as current"
	# No --client-config.path was passed above, so sentinel-server wrote it to
	# its default (see internal/clientconfig.DefaultPath): $SENTINELCONFIG if
	# set, otherwise ~/.sentinel/config.yaml.
	echo "sentinelconfig file: ${SENTINELCONFIG:-$HOME/.sentinel/config.yaml}"
	if [ "$GIT_BACKUP_ENABLED" = true ]; then
		echo "git backup: enabled for this session (repo: $GIT_BACKUP_REPO_URL) -- 'demo.sh apply' will apply its GitBackup resource"
	fi
}

cmd_apply() {
	mkdir -p "$DEMO_DIR"
	for f in "$ROOT"/hack/demo/resources/*.yaml; do
		echo "== applying $(basename "$f") =="
		"$BIN_DIR/sentinelctl" apply -f "$f"
	done

	apply_git_backup
}

# apply_git_backup applies a Secret+GitBackup resource pair when
# prompt_git_backup (see cmd_up) collected and verified git-backup settings
# for this session -- read from $DEMO_DIR/git-backup-state, since cmd_up and
# cmd_apply are separate `demo.sh` invocations (see the `demo` Makefile
# target: `demo-up` then a separate `demo-apply`). This is the ongoing-sync
# half of git backup: the --git-backup.* flags cmd_up passed to
# sentinel-server only cover the one-shot bootstrap restore, they don't by
# themselves make the server sync anything going forward -- that needs an
# actual GitBackup resource in the store, applied here.
apply_git_backup() {
	local state_file="$DEMO_DIR/git-backup-state"
	[ -f "$state_file" ] || return 0

	GIT_BACKUP_ENABLED=false
	GIT_BACKUP_REPO_URL=""
	GIT_BACKUP_USERNAME=""
	GIT_BACKUP_TOKEN_FILE=""
	# shellcheck source=/dev/null
	. "$state_file"

	[ "$GIT_BACKUP_ENABLED" = true ] || return 0
	[ -f "$GIT_BACKUP_TOKEN_FILE" ] || {
		echo "git backup: token file $GIT_BACKUP_TOKEN_FILE missing, skipping GitBackup apply" >&2
		return 0
	}

	local token
	token="$(cat "$GIT_BACKUP_TOKEN_FILE")"
	local rendered="$DEMO_DIR/git-backup.yaml"
	cat >"$rendered" <<EOF
apiVersion: sentinel.io/v1
kind: Secret
metadata: {name: demo-git-backup-token}
spec: {data: {username: "${GIT_BACKUP_USERNAME}", token: "${token}"}}
---
apiVersion: sentinel.io/v1
kind: GitBackup
metadata: {name: demo-git-backup}
spec:
  repoUrl: ${GIT_BACKUP_REPO_URL}
  branch: main
  secretRef: demo-git-backup-token
EOF

	echo "== applying git backup (repo=$GIT_BACKUP_REPO_URL) =="
	"$BIN_DIR/sentinelctl" apply -f "$rendered"
	echo "check it: $BIN_DIR/sentinelctl get gitbackups demo-git-backup -o yaml"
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
# tracked file.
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
