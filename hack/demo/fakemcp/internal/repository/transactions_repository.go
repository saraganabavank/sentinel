package repository

import (
	"sort"
	"strings"
	"time"

	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/models"
)

// SearchTransactionsFilter is search_transactions' fully-parsed argument
// set -- every field optional and AND-ed together, per the tool's spec.
type SearchTransactionsFilter struct {
	UserID          string
	AccountNumber   string
	TransactionType string
	Channel         string
	Status          string
	MinAmount       *float64
	MaxAmount       *float64
	FromDate        *time.Time
	ToDate          *time.Time
}

// TransactionsRepository is an in-memory, read-only view over
// data/transactions.json. Every lookup that can be indexed is (by ID, by
// user); SearchTransactions is the one path that scans, since an arbitrary
// combination of optional filters can't be served by a fixed set of
// indexes.
type TransactionsRepository struct {
	transactions []models.Transaction // sorted newest-first, once, at load
	byID         map[string]models.Transaction
	byUserID     map[string][]models.Transaction // each slice also newest-first
}

// NewTransactionsRepository sorts txns newest-first once and builds every
// index in one additional pass. The caller retains ownership of the
// passed-in slice; the repository never mutates it.
func NewTransactionsRepository(txns []models.Transaction) *TransactionsRepository {
	sorted := make([]models.Transaction, len(txns))
	copy(sorted, txns)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Timestamp.After(sorted[j].Timestamp) })

	r := &TransactionsRepository{
		transactions: sorted,
		byID:         make(map[string]models.Transaction, len(sorted)),
		byUserID:     make(map[string][]models.Transaction),
	}
	for _, t := range sorted {
		r.byID[t.TransactionID] = t
		r.byUserID[t.UserID] = append(r.byUserID[t.UserID], t)
	}
	return r
}

// Count returns the total number of loaded transactions, for the health
// tool.
func (r *TransactionsRepository) Count() int { return len(r.transactions) }

func (r *TransactionsRepository) FindByID(transactionID string) (models.Transaction, bool) {
	t, ok := r.byID[transactionID]
	return t, ok
}

// FindByUserID returns every transaction for userID, newest-first,
// unpaginated -- pagination and sort order are the service layer's job
// (internal/service), not the repository's.
func (r *TransactionsRepository) FindByUserID(userID string) []models.Transaction {
	txns := r.byUserID[userID]
	if txns == nil {
		return []models.Transaction{}
	}
	out := make([]models.Transaction, len(txns))
	copy(out, txns)
	return out
}

// SearchTransactions returns every transaction matching every non-empty/
// non-nil field in filter, newest-first, unpaginated. AccountNumber and
// UserID narrow the candidate pool first (via the existing indexes) when
// either is set, since most real queries specify at least one; the
// remaining fields are applied as a scan over that pool.
func (r *TransactionsRepository) SearchTransactions(filter SearchTransactionsFilter) []models.Transaction {
	var pool []models.Transaction
	switch {
	case filter.UserID != "":
		pool = r.byUserID[filter.UserID]
	default:
		pool = r.transactions
	}

	var out []models.Transaction
	for _, t := range pool {
		if filter.AccountNumber != "" && !strings.EqualFold(t.AccountNumber, filter.AccountNumber) {
			continue
		}
		if filter.TransactionType != "" && !strings.EqualFold(t.TransactionType, filter.TransactionType) {
			continue
		}
		if filter.Channel != "" && !strings.EqualFold(t.Channel, filter.Channel) {
			continue
		}
		if filter.Status != "" && !strings.EqualFold(t.Status, filter.Status) {
			continue
		}
		if filter.MinAmount != nil && t.Amount < *filter.MinAmount {
			continue
		}
		if filter.MaxAmount != nil && t.Amount > *filter.MaxAmount {
			continue
		}
		if filter.FromDate != nil && t.Timestamp.Before(*filter.FromDate) {
			continue
		}
		if filter.ToDate != nil && t.Timestamp.After(*filter.ToDate) {
			continue
		}
		out = append(out, t)
	}
	if out == nil {
		out = []models.Transaction{}
	}
	return out
}

// GetSummary aggregates every transaction for userID within [from, to]
// (either bound may be nil, meaning unbounded on that side) into a
// TransactionSummary. Averages are 0, not NaN, when a side has no
// transactions.
func (r *TransactionsRepository) GetSummary(userID string, from, to *time.Time) models.TransactionSummary {
	var summary models.TransactionSummary
	for _, t := range r.byUserID[userID] {
		if from != nil && t.Timestamp.Before(*from) {
			continue
		}
		if to != nil && t.Timestamp.After(*to) {
			continue
		}
		switch t.TransactionType {
		case models.TransactionTypeDebit:
			summary.TotalDebit += t.Amount
			summary.DebitCount++
			if t.Amount > summary.HighestDebit {
				summary.HighestDebit = t.Amount
			}
		case models.TransactionTypeCredit:
			summary.TotalCredit += t.Amount
			summary.CreditCount++
			if t.Amount > summary.HighestCredit {
				summary.HighestCredit = t.Amount
			}
		}
	}
	if summary.DebitCount > 0 {
		summary.AverageDebit = summary.TotalDebit / float64(summary.DebitCount)
	}
	if summary.CreditCount > 0 {
		summary.AverageCredit = summary.TotalCredit / float64(summary.CreditCount)
	}
	return summary
}
