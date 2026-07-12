package tools

import (
	"context"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/models"
	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/service"
)

type GetTransactionSummaryArgs struct {
	UserID   string `json:"userId" jsonschema:"user ID to summarize, e.g. USR000001"`
	FromDate string `json:"fromDate,omitempty" jsonschema:"only include transactions at or after this RFC3339 or YYYY-MM-DD date"`
	ToDate   string `json:"toDate,omitempty" jsonschema:"only include transactions at or before this RFC3339 or YYYY-MM-DD date"`
}

// RegisterGetTransactionSummary adds the get_transaction_summary tool:
// aggregate debit/credit totals, counts, highs, and averages for one user,
// optionally bounded by a date range.
func RegisterGetTransactionSummary(server *mcp.Server, logger *slog.Logger, transactions *service.TransactionService) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_transaction_summary",
		Description: "Summarize a user's transactions (total/highest/average debit and credit, and counts of each), optionally bounded by fromDate/toDate.",
	}, withLogging(logger, "get_transaction_summary", func(ctx context.Context, _ *mcp.CallToolRequest, args GetTransactionSummaryArgs) (*mcp.CallToolResult, models.TransactionSummary, error) {
		summary, err := transactions.GetSummary(args.UserID, args.FromDate, args.ToDate)
		if err != nil {
			return nil, models.TransactionSummary{}, err
		}
		return nil, summary, nil
	}))
}
