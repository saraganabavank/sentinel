package service

import (
	"fmt"
	"strings"

	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/models"
	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/repository"
	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/util"
	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/validator"
)

type TransactionService struct {
	transactions *repository.TransactionsRepository
}

func NewTransactionService(transactions *repository.TransactionsRepository) *TransactionService {
	return &TransactionService{transactions: transactions}
}

// Page is the paginated result shape shared by ListTransactions and
// SearchTransactions -- Total is the pre-pagination match count, so a
// caller can report "showing 20 of 143" without a second query.
type Page struct {
	Transactions []models.Transaction
	Total        int
}

type ListTransactionsInput struct {
	UserID    string
	Limit     int
	Offset    int
	SortOrder string // "asc" | "desc" (default: "desc", newest first)
}

func (s *TransactionService) ListTransactions(in ListTransactionsInput) (Page, error) {
	v := validator.New()
	validator.Required(v, "userId", in.UserID)
	validator.SortOrder(v, in.SortOrder)
	if err := v.ErrorOrNil(); err != nil {
		return Page{}, err
	}

	all := s.transactions.FindByUserID(in.UserID) // newest-first already
	if strings.EqualFold(in.SortOrder, "asc") {
		all = reversed(all)
	}
	page, total := util.Paginate(all, in.Limit, in.Offset)
	return Page{Transactions: page, Total: total}, nil
}

type SearchTransactionsInput struct {
	UserID          string
	AccountNumber   string
	TransactionType string
	Channel         string
	Status          string
	MinAmount       *float64
	MaxAmount       *float64
	FromDate        string
	ToDate          string
	Limit           int
	Offset          int
}

func (s *TransactionService) SearchTransactions(in SearchTransactionsInput) (Page, error) {
	v := validator.New()
	validator.TransactionType(v, in.TransactionType)
	validator.Channel(v, in.Channel)
	validator.Status(v, in.Status)
	validator.AmountRange(v, in.MinAmount, in.MaxAmount)
	from := validator.OptionalDate(v, "fromDate", in.FromDate)
	to := validator.OptionalDate(v, "toDate", in.ToDate)
	validator.DateRange(v, from, to)
	if err := v.ErrorOrNil(); err != nil {
		return Page{}, err
	}

	matches := s.transactions.SearchTransactions(repository.SearchTransactionsFilter{
		UserID:          in.UserID,
		AccountNumber:   in.AccountNumber,
		TransactionType: in.TransactionType,
		Channel:         in.Channel,
		Status:          in.Status,
		MinAmount:       in.MinAmount,
		MaxAmount:       in.MaxAmount,
		FromDate:        from,
		ToDate:          to,
	})
	page, total := util.Paginate(matches, in.Limit, in.Offset)
	return Page{Transactions: page, Total: total}, nil
}

func (s *TransactionService) GetTransaction(transactionID string) (models.Transaction, error) {
	v := validator.New()
	validator.Required(v, "transactionId", transactionID)
	if err := v.ErrorOrNil(); err != nil {
		return models.Transaction{}, err
	}
	txn, ok := s.transactions.FindByID(transactionID)
	if !ok {
		return models.Transaction{}, fmt.Errorf("transaction %q not found", transactionID)
	}
	return txn, nil
}

func (s *TransactionService) GetSummary(userID, fromDateRaw, toDateRaw string) (models.TransactionSummary, error) {
	v := validator.New()
	validator.Required(v, "userId", userID)
	from := validator.OptionalDate(v, "fromDate", fromDateRaw)
	to := validator.OptionalDate(v, "toDate", toDateRaw)
	validator.DateRange(v, from, to)
	if err := v.ErrorOrNil(); err != nil {
		return models.TransactionSummary{}, err
	}
	return s.transactions.GetSummary(userID, from, to), nil
}

// Count returns the total number of loaded transactions, for the health
// tool.
func (s *TransactionService) Count() int { return s.transactions.Count() }

func reversed(txns []models.Transaction) []models.Transaction {
	out := make([]models.Transaction, len(txns))
	for i, t := range txns {
		out[len(txns)-1-i] = t
	}
	return out
}
