package models

import "time"

// Valid transaction domains -- the actual data/transactions.json content
// only ever uses a subset of these (see data/transactions.json), but the
// validator accepts the full realistic domain for a banking system rather
// than whatever happens to be present in one dataset snapshot.
const (
	TransactionTypeDebit  = "DEBIT"
	TransactionTypeCredit = "CREDIT"

	ChannelATM  = "ATM"
	ChannelCard = "CARD"
	ChannelIMPS = "IMPS"
	ChannelNEFT = "NEFT"
	ChannelUPI  = "UPI"

	StatusSuccess = "SUCCESS"
	StatusFailed  = "FAILED"
	StatusPending = "PENDING"
)

var (
	ValidTransactionTypes = []string{TransactionTypeDebit, TransactionTypeCredit}
	ValidChannels         = []string{ChannelATM, ChannelCard, ChannelIMPS, ChannelNEFT, ChannelUPI}
	ValidStatuses         = []string{StatusSuccess, StatusFailed, StatusPending}
)

// Transaction mirrors one record in data/transactions.json field-for-field.
type Transaction struct {
	TransactionID   string    `json:"transactionId"`
	UserID          string    `json:"userId"`
	AccountNumber   string    `json:"accountNumber"`
	Timestamp       time.Time `json:"timestamp"`
	TransactionType string    `json:"transactionType"`
	Channel         string    `json:"channel"`
	Amount          float64   `json:"amount"`
	BalanceAfter    float64   `json:"balanceAfter"`
	Status          string    `json:"status"`
}
