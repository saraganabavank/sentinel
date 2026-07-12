package tools

import (
	"context"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/models"
	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/repository"
	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/service"
)

type SearchUserArgs struct {
	UserID     string `json:"userId,omitempty" jsonschema:"exact user ID, e.g. USR000001"`
	CustomerID string `json:"customerId,omitempty" jsonschema:"exact customer ID, e.g. CUST000001"`
	FirstName  string `json:"firstName,omitempty" jsonschema:"first name (case-insensitive substring match)"`
	LastName   string `json:"lastName,omitempty" jsonschema:"last name (case-insensitive substring match)"`
	Email      string `json:"email,omitempty" jsonschema:"email address (case-insensitive substring match)"`
	Phone      string `json:"phone,omitempty" jsonschema:"phone number (substring match)"`
	City       string `json:"city,omitempty" jsonschema:"city (case-insensitive substring match)"`
}

type SearchUserResult struct {
	Users []models.User `json:"users"`
	Count int           `json:"count"`
}

// RegisterSearchUser adds the search_user tool: every parameter is
// optional and AND-ed together (see repository.SearchUsersCriteria); an
// all-empty request matches every user.
func RegisterSearchUser(server *mcp.Server, logger *slog.Logger, users *service.UserService) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "search_user",
		Description: "Search users by any combination of userId, customerId, firstName, lastName, email, phone, and city. All parameters are optional; an empty request returns every user.",
	}, withLogging(logger, "search_user", func(ctx context.Context, _ *mcp.CallToolRequest, args SearchUserArgs) (*mcp.CallToolResult, SearchUserResult, error) {
		matches := users.SearchUsers(repository.SearchUsersCriteria{
			UserID:     args.UserID,
			CustomerID: args.CustomerID,
			FirstName:  args.FirstName,
			LastName:   args.LastName,
			Email:      args.Email,
			Phone:      args.Phone,
			City:       args.City,
		})
		return nil, SearchUserResult{Users: matches, Count: len(matches)}, nil
	}))
}
