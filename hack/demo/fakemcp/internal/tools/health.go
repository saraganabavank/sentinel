package tools

import (
	"context"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/service"
)

type HealthArgs struct{}

type HealthResult struct {
	Status       string `json:"status"`
	Users        int    `json:"users"`
	Transactions int    `json:"transactions"`
}

// RegisterHealth adds the health tool: reports that the server is up and
// how many users/transactions are currently loaded in memory.
func RegisterHealth(server *mcp.Server, logger *slog.Logger, users *service.UserService, transactions *service.TransactionService) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "health",
		Description: "Report server health and the number of users/transactions currently loaded.",
	}, withLogging(logger, "health", func(ctx context.Context, _ *mcp.CallToolRequest, _ HealthArgs) (*mcp.CallToolResult, HealthResult, error) {
		return nil, HealthResult{
			Status:       "healthy",
			Users:        users.Count(),
			Transactions: transactions.Count(),
		}, nil
	}))
}
