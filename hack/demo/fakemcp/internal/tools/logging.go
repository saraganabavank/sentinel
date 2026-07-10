// Package tools adapts internal/service's business logic to the MCP
// protocol: one file per tool, each defining that tool's argument schema
// (inferred by the SDK from Go struct tags -- see each Register* function)
// and its handler. No tool talks to a repository directly; every handler
// goes through internal/service, which is where validation happens.
package tools

import (
	"context"
	"log/slog"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// withLogging wraps a typed tool handler so every tool call logs its name,
// execution time, and outcome the same way -- the "tool execution",
// "execution time", "validation failures", and "repository errors" log
// requirements are all satisfied by this one wrapper rather than
// duplicated in every handler (validation/repository errors both surface
// as the handler's returned error, logged here uniformly).
func withLogging[In, Out any](logger *slog.Logger, name string, h mcp.ToolHandlerFor[In, Out]) mcp.ToolHandlerFor[In, Out] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		start := time.Now()
		result, out, err := h(ctx, req, in)
		elapsed := time.Since(start)
		if err != nil {
			logger.WarnContext(ctx, "tool call failed", "tool", name, "duration_ms", elapsed.Milliseconds(), "error", err.Error())
		} else {
			logger.InfoContext(ctx, "tool call succeeded", "tool", name, "duration_ms", elapsed.Milliseconds())
		}
		return result, out, err
	}
}
