package models

// TransactionSummary is get_transaction_summary's result shape.
type TransactionSummary struct {
	TotalDebit    float64 `json:"totalDebit"`
	TotalCredit   float64 `json:"totalCredit"`
	DebitCount    int     `json:"debitCount"`
	CreditCount   int     `json:"creditCount"`
	HighestDebit  float64 `json:"highestDebit"`
	HighestCredit float64 `json:"highestCredit"`
	AverageDebit  float64 `json:"averageDebit"`
	AverageCredit float64 `json:"averageCredit"`
}
