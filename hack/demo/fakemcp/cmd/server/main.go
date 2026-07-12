// Command server runs the banking MCP server: loads users.json and
// transactions.json once at startup, then serves the tools registered in
// internal/server over either the stdio or Streamable HTTP transport,
// selected by MCP_TRANSPORT (see internal/config).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/config"
	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/repository"
	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/server"
	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/service"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "banking-mcp:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg := config.Load()
	logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)

	users, err := config.LoadUsers(cfg.DataDirectory)
	if err != nil {
		return fmt.Errorf("load users: %w", err)
	}
	transactions, err := config.LoadTransactions(cfg.DataDirectory)
	if err != nil {
		return fmt.Errorf("load transactions: %w", err)
	}

	usersRepo := repository.NewUsersRepository(users)
	transactionsRepo := repository.NewTransactionsRepository(transactions)
	userService := service.NewUserService(usersRepo)
	transactionService := service.NewTransactionService(transactionsRepo)

	mcpServer := server.New(logger, userService, transactionService)

	logger.Info("banking-mcp starting",
		"transport", cfg.Transport,
		"data_directory", cfg.DataDirectory,
		"users_loaded", len(users),
		"transactions_loaded", len(transactions),
	)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch cfg.Transport {
	case config.TransportHTTP:
		return runHTTP(ctx, logger, mcpServer, cfg.Port)
	default:
		return runStdio(ctx, logger, mcpServer)
	}
}

// runStdio serves one session over stdin/stdout. Run blocks until the
// client disconnects or ctx is cancelled (a received SIGINT/SIGTERM),
// at which point it closes the connection itself -- there is no separate
// listener to shut down, unlike the HTTP path below.
func runStdio(ctx context.Context, logger *slog.Logger, mcpServer *sdkmcp.Server) error {
	logger.Info("serving over stdio")
	if err := mcpServer.Run(ctx, &sdkmcp.StdioTransport{}); err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("stdio transport: %w", err)
	}
	logger.Info("banking-mcp stopped")
	return nil
}

// runHTTP serves the Streamable HTTP transport, one *mcp.Server instance
// shared across every session (getServer always returns the same
// mcpServer -- explicitly OK per NewStreamableHTTPHandler's doc). On
// SIGINT/SIGTERM it shuts the underlying http.Server down gracefully,
// giving in-flight requests up to 10s to finish before returning.
func runHTTP(ctx context.Context, logger *slog.Logger, mcpServer *sdkmcp.Server, addr string) error {
	handler := sdkmcp.NewStreamableHTTPHandler(func(*http.Request) *sdkmcp.Server { return mcpServer }, &sdkmcp.StreamableHTTPOptions{
		Logger: logger,
	})
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("serving over streamable http", "addr", addr)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("http transport shutdown: %w", err)
		}
		logger.Info("banking-mcp stopped")
		return nil
	case err := <-errCh:
		if err != nil {
			return fmt.Errorf("http transport: %w", err)
		}
		return nil
	}
}
