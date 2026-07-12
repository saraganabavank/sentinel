package tools

import (
	"context"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/models"
	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/service"
)

type GetUserArgs struct {
	UserID string `json:"userId" jsonschema:"exact user ID, e.g. USR000001"`
}

// RegisterGetUser adds the get_user tool: returns exactly one user by ID,
// or a descriptive tool error if userId is missing or unknown.
func RegisterGetUser(server *mcp.Server, logger *slog.Logger, users *service.UserService) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_user",
		Description: "Get a single user by their exact userId.",
	}, withLogging(logger, "get_user", func(ctx context.Context, _ *mcp.CallToolRequest, args GetUserArgs) (*mcp.CallToolResult, models.User, error) {
		user, err := users.GetUser(args.UserID)
		if err != nil {
			return nil, models.User{}, err
		}
		return nil, user, nil
	}))
}
