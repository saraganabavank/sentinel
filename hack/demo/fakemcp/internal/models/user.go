package models

// Account is a user's single bank account, embedded in User exactly as it
// appears in data/users.json -- this demo dataset gives each user one
// account, so there's no separate accounts collection to join against.
type Account struct {
	AccountNumber string  `json:"accountNumber"`
	Balance       float64 `json:"balance"`
	Type          string  `json:"type"`
}

// User mirrors one record in data/users.json field-for-field.
type User struct {
	UserID     string  `json:"userId"`
	CustomerID string  `json:"customerId"`
	FirstName  string  `json:"firstName"`
	LastName   string  `json:"lastName"`
	Email      string  `json:"email"`
	Phone      string  `json:"phone"`
	City       string  `json:"city"`
	Account    Account `json:"account"`
}
