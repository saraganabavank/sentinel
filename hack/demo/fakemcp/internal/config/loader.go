package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/models"
)

// LoadUsers reads and decodes dir/users.json once. Called exactly once at
// startup (see cmd/server/main.go) -- nothing in this project re-reads the
// file on a per-request basis.
func LoadUsers(dir string) ([]models.User, error) {
	path := filepath.Join(dir, "users.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var users []models.User
	if err := json.Unmarshal(raw, &users); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	return users, nil
}

// LoadTransactions reads and decodes dir/transactions.json once.
func LoadTransactions(dir string) ([]models.Transaction, error) {
	path := filepath.Join(dir, "transactions.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var transactions []models.Transaction
	if err := json.Unmarshal(raw, &transactions); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	return transactions, nil
}
