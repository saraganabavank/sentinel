package tools

import (
	"context"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/models"
	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/service"
)

type ListTransactionsArgs struct {
	UserID    string `json:"userId" jsonschema:"user ID whose transactions to list, e.g. USR000001"`
	Limit     int    `json:"limit,omitempty" jsonschema:"maximum rows to return (default 20, max 200)"`
	Offset    int    `json:"offset,omitempty" jsonschema:"number of rows to skip, for pagination (default 0)"`
	SortOrder string `json:"sortOrder,omitempty" jsonschema:"asc or desc by timestamp (default desc, newest first)"`
}

type ListTransactionsResult struct {
	Transactions []models.Transaction `json:"transactions"`
	Total        int                  `json:"total"`
	Limit        int                  `json:"limit"`
	Offset       int                  `json:"offset"`
}

// RegisterListTransactions adds the list_transactions tool: every
// transaction for one user, newest-first by default, paginated.
func RegisterListTransactions(server *mcp.Server, logger *slog.Logger, transactions *service.TransactionService) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_transactions",
		Description: "List transactions for a user, newest first by default. Supports limit/offset pagination and asc/desc sortOrder.",
	}, withLogging(logger, "list_transactions", func(ctx context.Context, _ *mcp.CallToolRequest, args ListTransactionsArgs) (*mcp.CallToolResult, ListTransactionsResult, error) {
		page, err := transactions.ListTransactions(service.ListTransactionsInput{
			UserID:    args.UserID,
			Limit:     args.Limit,
			Offset:    args.Offset,
			SortOrder: args.SortOrder,
		})
		if err != nil {
			return nil, ListTransactionsResult{}, err
		}
		return nil, ListTransactionsResult{
			Transactions: page.Transactions,
			Total:        page.Total,
			Limit:        args.Limit,
			Offset:       args.Offset,
		}, nil
	}))
}
