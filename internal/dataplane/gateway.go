package dataplane

import (
	"context"
	"errors"
	"fmt"

	"github.com/saraganabavank/sentinel/internal/tracelog"
	"github.com/saraganabavank/sentinel/internal/vault"
)

// SentinelMCPServer is the in-process (not a network service) component
// that mediates between the Planner's tool-call output and the real data
// provider — whether that's an external MCP server or a native Go tool.
// The LLM only ever produced tokenized arguments (it never saw a real
// value); this is where that gets undone, and only for the span of one
// call:
//
//  1. detokenize the arguments using this request's Vault
//  2. call the underlying Executor with the real arguments — the one place
//     in the whole request where a real value crosses back out toward a
//     data source, and it never leaves Sentinel's own process boundary
//
// Masking the raw result by role is deliberately NOT done here — it stays
// exactly where it already lived, in ResponseBuilder — because
// ResponseBuilder special-cases the native SearchTransactions shape to
// produce a nicer partial mask (account_number -> "****1234", preserving
// the last 4 digits). Masking here too, ahead of that, would feed
// ResponseBuilder already-redacted values (e.g. a bare "****" with no
// digits left to preserve) and silently degrade that formatting — a real
// regression this exact change surfaced against TestAskFlow during
// development. One masking pass, in one place, stays the source of truth.
//
// It implements the same Executor interface RegistryExecutor does, so
// wiring it in (runtime.Build) is a drop-in wrap: no other call site in the
// pipeline needs to change to detokenize through it.
type SentinelMCPServer struct {
	executor Executor
}

func NewSentinelMCPServer(executor Executor) *SentinelMCPServer {
	return &SentinelMCPServer{executor: executor}
}

func (g *SentinelMCPServer) Execute(ctx context.Context, req ExecuteRequest) ([]byte, error) {
	v, ok := vault.FromContext(ctx)
	if !ok {
		// No vault attached to this request — tokenization isn't active for
		// this call (e.g. a caller that never wired one up). Behave exactly
		// like the plain executor rather than fail a request that never
		// asked for tokenization in the first place.
		return g.executor.Execute(ctx, req)
	}
	if v.Purged() {
		return nil, errors.New("sentinel mcp server: token vault has already been purged")
	}

	realParams, err := detokenizeParams(v, req.Params)
	if err != nil {
		return nil, fmt.Errorf("sentinel mcp server: %w", err)
	}
	tracelog.Emit("MCP", fmt.Sprintf("tool=%s datasource=%s", req.Tool, req.DataSource), req.Params, realParams)
	execReq := req
	execReq.Params = realParams

	rawResult, err := g.executor.Execute(ctx, execReq)
	// Real values existed, in memory, only for the span of the call above.
	// Drop every local reference to them immediately so nothing holds them
	// any longer than necessary.
	realParams = nil
	execReq.Params = nil
	if err != nil {
		return nil, err
	}
	return rawResult, nil
}

// detokenizeParams replaces every token-shaped string value in params with
// its real value from v. Non-string and non-token values pass through
// unchanged — most tool arguments (numbers, booleans, plain strings the LLM
// invented itself, like a status filter) were never tokens to begin with.
func detokenizeParams(v *vault.Vault, params map[string]any) (map[string]any, error) {
	if params == nil {
		return nil, nil
	}
	out := make(map[string]any, len(params))
	for key, value := range params {
		strVal, ok := value.(string)
		if !ok || !vault.IsToken(strVal) {
			out[key] = value
			continue
		}
		real, err := v.Detokenize(strVal)
		if err != nil {
			return nil, err
		}
		out[key] = real
	}
	return out, nil
}

var _ Executor = (*SentinelMCPServer)(nil)
