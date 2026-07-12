package tools

import (
	"context"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/service"
)

type GetBalanceArgs struct {
	AccountNumber string `json:"accountNumber" jsonschema:"exact account number"`
}

type GetBalanceResult struct {
	AccountNumber string  `json:"accountNumber"`
	Balance       float64 `json:"balance"`
}

// RegisterGetBalance adds the get_balance tool: returns the current
// balance for an exact account number.
func RegisterGetBalance(server *mcp.Server, logger *slog.Logger, users *service.UserService) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_balance",
		Description: "Get the current balance for an exact account number.",
	}, withLogging(logger, "get_balance", func(ctx context.Context, _ *mcp.CallToolRequest, args GetBalanceArgs) (*mcp.CallToolResult, GetBalanceResult, error) {
		balance, err := users.GetBalance(args.AccountNumber)
		if err != nil {
			return nil, GetBalanceResult{}, err
		}
		return nil, GetBalanceResult{AccountNumber: args.AccountNumber, Balance: balance}, nil
	}))
}
