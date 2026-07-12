package tools

import (
	"context"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/models"
	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/service"
)

type GetTransactionArgs struct {
	TransactionID string `json:"transactionId" jsonschema:"exact transaction ID, e.g. TXN00000100"`
}

// RegisterGetTransaction adds the get_transaction tool: returns exactly
// one transaction by ID, or a descriptive tool error if it's missing or
// unknown.
func RegisterGetTransaction(server *mcp.Server, logger *slog.Logger, transactions *service.TransactionService) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_transaction",
		Description: "Get a single transaction by its exact transactionId.",
	}, withLogging(logger, "get_transaction", func(ctx context.Context, _ *mcp.CallToolRequest, args GetTransactionArgs) (*mcp.CallToolResult, models.Transaction, error) {
		txn, err := transactions.GetTransaction(args.TransactionID)
		if err != nil {
			return nil, models.Transaction{}, err
		}
		return nil, txn, nil
	}))
}
