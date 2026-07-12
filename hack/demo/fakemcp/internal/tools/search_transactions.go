package tools

import (
	"context"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/models"
	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/service"
)

type SearchTransactionsArgs struct {
	UserID          string   `json:"userId,omitempty" jsonschema:"exact user ID"`
	AccountNumber   string   `json:"accountNumber,omitempty" jsonschema:"exact account number"`
	TransactionType string   `json:"transactionType,omitempty" jsonschema:"DEBIT or CREDIT"`
	Channel         string   `json:"channel,omitempty" jsonschema:"ATM, CARD, IMPS, NEFT, or UPI"`
	Status          string   `json:"status,omitempty" jsonschema:"SUCCESS, FAILED, or PENDING"`
	MinAmount       *float64 `json:"minAmount,omitempty" jsonschema:"only transactions with amount greater than or equal to this value"`
	MaxAmount       *float64 `json:"maxAmount,omitempty" jsonschema:"only transactions with amount less than or equal to this value"`
	FromDate        string   `json:"fromDate,omitempty" jsonschema:"only transactions at or after this RFC3339 or YYYY-MM-DD date"`
	ToDate          string   `json:"toDate,omitempty" jsonschema:"only transactions at or before this RFC3339 or YYYY-MM-DD date"`
	Limit           int      `json:"limit,omitempty" jsonschema:"maximum rows to return (default 20, max 200)"`
	Offset          int      `json:"offset,omitempty" jsonschema:"number of rows to skip, for pagination (default 0)"`
}

type SearchTransactionsResult struct {
	Transactions []models.Transaction `json:"transactions"`
	Total        int                  `json:"total"`
	Limit        int                  `json:"limit"`
	Offset       int                  `json:"offset"`
}

// RegisterSearchTransactions adds the search_transactions tool: every
// parameter is optional and AND-ed together (see
// repository.SearchTransactionsFilter).
func RegisterSearchTransactions(server *mcp.Server, logger *slog.Logger, transactions *service.TransactionService) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "search_transactions",
		Description: "Search transactions by any combination of userId, accountNumber, transactionType, channel, status, minAmount/maxAmount, and fromDate/toDate. All parameters are optional and combine with AND.",
	}, withLogging(logger, "search_transactions", func(ctx context.Context, _ *mcp.CallToolRequest, args SearchTransactionsArgs) (*mcp.CallToolResult, SearchTransactionsResult, error) {
		page, err := transactions.SearchTransactions(service.SearchTransactionsInput{
			UserID:          args.UserID,
			AccountNumber:   args.AccountNumber,
			TransactionType: args.TransactionType,
			Channel:         args.Channel,
			Status:          args.Status,
			MinAmount:       args.MinAmount,
			MaxAmount:       args.MaxAmount,
			FromDate:        args.FromDate,
			ToDate:          args.ToDate,
			Limit:           args.Limit,
			Offset:          args.Offset,
		})
		if err != nil {
			return nil, SearchTransactionsResult{}, err
		}
		return nil, SearchTransactionsResult{
			Transactions: page.Transactions,
			Total:        page.Total,
			Limit:        args.Limit,
			Offset:       args.Offset,
		}, nil
	}))
}
