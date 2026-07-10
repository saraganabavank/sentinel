#!/usr/bin/env bash
# trace.sh backs the `make demo-trace-*` targets (see ../../Makefile): it
# spins up the same demo environment as demo.sh, but with SENTINEL_TRACE=1
# so sentinel-server prints labeled before/after payloads at three
# chokepoints (see internal/tracelog and its three call sites):
#
#   pii  - internal/dataplane/service.go DefaultResponseBuilder.Build:
#          the raw MCP/tool result vs. the masked result (PII masking)
#   mcp  - internal/dataplane/gateway.go SentinelMCPServer.Execute:
#          the tokenized args the Planner produced vs. the real args
#          detokenized right before the call actually leaves Sentinel
#   llm  - internal/llm/http_provider.go HTTPProvider.Generate:
#          the exact request body sent to the LLM vs. its raw response
#
# It runs one sample `sentinelctl ask`, then greps the shared server log for
# just the requested stage's block, and tears the environment down again.
# Not meant for CI -- like demo.sh, this is a local, interactive tool.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
DEMO="$ROOT/hack/demo/demo.sh"
BIN_DIR="$ROOT/bin"
DEMO_DIR="$BIN_DIR/demo"

stage="${1:-}"
case "$stage" in
pii) tag="PII" ;;
mcp) tag="MCP" ;;
llm) tag="LLM" ;;
*)
	echo "usage: $0 {pii|mcp|llm} [question]" >&2
	exit 1
	;;
esac
shift || true
QUESTION="${*:-why did my payment fail for account 403832645883?}"

export SENTINEL_TRACE=1
"$DEMO" down >/dev/null 2>&1 || true
"$DEMO" build
"$DEMO" up
"$DEMO" apply
sleep 2

BIN="$BIN_DIR/sentinelctl"
"$BIN" use-provider demo-llm

echo ""
echo "== asking: $QUESTION =="
"$BIN" ask "$QUESTION" || true

echo ""
echo "== [TRACE:$tag] output (full server log: $DEMO_DIR/server.log) =="
if ! awk "/\\[TRACE:$tag:BEGIN/,/\\[TRACE:$tag:END\\]/" "$DEMO_DIR/server.log"; then
	echo "(no [TRACE:$tag] output found -- see $DEMO_DIR/server.log)"
fi

"$DEMO" down
