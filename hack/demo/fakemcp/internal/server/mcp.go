// Package server builds the *mcp.Server: every tool this project exposes,
// registered against the service layer, ready to run on either transport.
package server

import (
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/service"
	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/tools"
)

const (
	name    = "banking-mcp"
	version = "1.0.0"
)

// New builds an *mcp.Server with every banking tool registered. Logger is
// threaded into both the SDK's own protocol-level logging
// (ServerOptions.Logger) and every tool handler (internal/tools'
// withLogging), so protocol and tool activity land in one stream.
func New(logger *slog.Logger, users *service.UserService, transactions *service.TransactionService) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{
		Name:    name,
		Version: version,
	}, &mcp.ServerOptions{
		Logger:       logger,
		Instructions: "Read-only banking data server backed by an in-memory dataset: search/get users and accounts, list/search/get transactions, and summarize a user's transaction history.",
	})

	tools.RegisterSearchUser(s, logger, users)
	tools.RegisterGetUser(s, logger, users)
	tools.RegisterGetAccountDetails(s, logger, users)
	tools.RegisterGetBalance(s, logger, users)
	tools.RegisterListTransactions(s, logger, transactions)
	tools.RegisterSearchTransactions(s, logger, transactions)
	tools.RegisterGetTransaction(s, logger, transactions)
	tools.RegisterGetTransactionSummary(s, logger, transactions)
	tools.RegisterHealth(s, logger, users, transactions)

	return s
}
