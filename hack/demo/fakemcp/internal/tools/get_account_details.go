package tools

import (
	"context"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/models"
	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/service"
)

type GetAccountDetailsArgs struct {
	UserID string `json:"userId" jsonschema:"user ID that owns the account, e.g. USR000001"`
}

// RegisterGetAccountDetails adds the get_account_details tool: returns the
// account number, type, and balance for the account owned by userId.
func RegisterGetAccountDetails(server *mcp.Server, logger *slog.Logger, users *service.UserService) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_account_details",
		Description: "Get the account number, account type, and balance for the account owned by a user.",
	}, withLogging(logger, "get_account_details", func(ctx context.Context, _ *mcp.CallToolRequest, args GetAccountDetailsArgs) (*mcp.CallToolResult, models.Account, error) {
		account, err := users.GetAccountDetails(args.UserID)
		if err != nil {
			return nil, models.Account{}, err
		}
		return nil, account, nil
	}))
}
