package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

type MemoryRegistry struct {
	mu    sync.RWMutex
	tools map[string]Tool
}

func NewMemoryRegistry() *MemoryRegistry {
	return &MemoryRegistry{tools: make(map[string]Tool)}
}

func (r *MemoryRegistry) Register(tool Tool) error {
	if tool == nil {
		return errors.New("tool is nil")
	}
	name := strings.TrimSpace(tool.Name())
	if name == "" {
		return errors.New("tool name is required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tools[strings.ToLower(name)] = tool
	return nil
}

func (r *MemoryRegistry) Get(name string) (Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	tool, ok := r.tools[strings.ToLower(strings.TrimSpace(name))]
	return tool, ok
}

func (r *MemoryRegistry) List() []Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	items := make([]Tool, 0, len(r.tools))
	for _, tool := range r.tools {
		items = append(items, tool)
	}
	sort.Slice(items, func(i, j int) bool { return strings.ToLower(items[i].Name()) < strings.ToLower(items[j].Name()) })
	return items
}

type Transaction struct {
	ID            string    `json:"id"`
	Status        string    `json:"status"`
	AccountNumber string    `json:"account_number"`
	SSN           string    `json:"ssn"`
	Amount        float64   `json:"amount"`
	OccurredAt    time.Time `json:"occurred_at"`
	Merchant      string    `json:"merchant"`
}

type QueryResult struct {
	Summary      string        `json:"summary"`
	Count        int           `json:"count"`
	Transactions []Transaction `json:"transactions"`
}

type FakePostgres struct {
	mu           sync.RWMutex
	transactions []Transaction
}

func NewFakePostgres(transactions []Transaction) *FakePostgres {
	copyTransactions := make([]Transaction, len(transactions))
	copy(copyTransactions, transactions)
	return &FakePostgres{transactions: copyTransactions}
}

func DefaultFakePostgres(now time.Time) *FakePostgres {
	return NewFakePostgres([]Transaction{
		{ID: "txn-001", Status: "failed", AccountNumber: "1234567812345678", SSN: "111-22-3333", Amount: 182.25, OccurredAt: now.Add(-2 * time.Hour), Merchant: "Northwind"},
		{ID: "txn-002", Status: "failed", AccountNumber: "9999888877776666", SSN: "222-33-4444", Amount: 94.50, OccurredAt: now.Add(-7 * time.Hour), Merchant: "Contoso"},
		{ID: "txn-003", Status: "succeeded", AccountNumber: "5555444433332222", SSN: "333-44-5555", Amount: 44.10, OccurredAt: now.Add(-1 * time.Hour), Merchant: "Fabrikam"},
		{ID: "txn-004", Status: "failed", AccountNumber: "7777666655554444", SSN: "444-55-6666", Amount: 300.00, OccurredAt: now.Add(-15 * time.Hour), Merchant: "Adventure Works"},
	})
}

func (db *FakePostgres) SearchTransactions(status string, since time.Time, limit int) []Transaction {
	db.mu.RLock()
	defer db.mu.RUnlock()
	results := make([]Transaction, 0, len(db.transactions))
	for _, txn := range db.transactions {
		if status != "" && !strings.EqualFold(txn.Status, status) {
			continue
		}
		if txn.OccurredAt.Before(since) {
			continue
		}
		results = append(results, txn)
	}
	sort.Slice(results, func(i, j int) bool { return results[i].OccurredAt.After(results[j].OccurredAt) })
	if limit > 0 && len(results) > limit {
		results = results[:limit]
	}
	return results
}

type SearchTransactionsTool struct {
	db *FakePostgres
}

func NewSearchTransactionsTool(db *FakePostgres) *SearchTransactionsTool {
	return &SearchTransactionsTool{db: db}
}

func (t *SearchTransactionsTool) Name() string { return "SearchTransactions" }

func (t *SearchTransactionsTool) Description() string {
	return "Search transactions by status and time range"
}

func (t *SearchTransactionsTool) Parameters() []ToolParameter {
	return []ToolParameter{
		{Name: "status", Type: "string", Required: true, Description: "Transaction status"},
		{Name: "hours", Type: "integer", Required: true, Description: "Lookback window in hours"},
		{Name: "limit", Type: "integer", Required: false, Description: "Maximum rows to return"},
	}
}

func (t *SearchTransactionsTool) Execute(ctx context.Context, params map[string]any) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	status := "failed"
	if raw, ok := params["status"].(string); ok && strings.TrimSpace(raw) != "" {
		status = strings.ToLower(strings.TrimSpace(raw))
	}
	hours := 10
	if raw, ok := params["hours"]; ok {
		switch value := raw.(type) {
		case int:
			hours = value
		case int64:
			hours = int(value)
		case float64:
			hours = int(value)
		case string:
			if parsed, err := fmt.Sscanf(value, "%d", &hours); err == nil && parsed == 1 {
				// parsed
			}
		}
	}
	limit := 50
	if raw, ok := params["limit"]; ok {
		switch value := raw.(type) {
		case int:
			limit = value
		case int64:
			limit = int(value)
		case float64:
			limit = int(value)
		}
	}
	since := time.Now().UTC().Add(-time.Duration(hours) * time.Hour)
	transactions := t.db.SearchTransactions(status, since, limit)
	result := QueryResult{
		Summary:      fmt.Sprintf("Found %d %s transactions in the last %d hours", len(transactions), status, hours),
		Count:        len(transactions),
		Transactions: transactions,
	}
	return json.Marshal(result)
}
