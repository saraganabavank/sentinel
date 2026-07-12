// Package repository is the only layer that touches the in-memory dataset
// loaded at startup (see internal/config's loader) -- every index (by
// user ID, by account number, ...) is built once here, never recomputed
// per request, and tools/service code never iterates the raw dataset
// directly.
package repository

import (
	"strings"

	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/models"
)

// SearchUsersCriteria is search_user's fully-parsed argument set. Every
// field is optional and AND-ed together; UserID/CustomerID match exactly
// (they're unique identifiers), the rest match case-insensitive substrings
// (genuine "search" semantics for free-text fields).
type SearchUsersCriteria struct {
	UserID     string
	CustomerID string
	FirstName  string
	LastName   string
	Email      string
	Phone      string
	City       string
}

func (c SearchUsersCriteria) isZero() bool {
	return c == SearchUsersCriteria{}
}

// UsersRepository is an in-memory, read-only view over data/users.json,
// indexed once at construction for O(1) ID/account lookups.
type UsersRepository struct {
	users        []models.User
	byUserID     map[string]models.User
	byCustomerID map[string]models.User
	byAccount    map[string]models.User
}

// NewUsersRepository builds every index in one pass over users. The
// caller retains ownership of the passed-in slice; the repository never
// mutates it.
func NewUsersRepository(users []models.User) *UsersRepository {
	r := &UsersRepository{
		users:        users,
		byUserID:     make(map[string]models.User, len(users)),
		byCustomerID: make(map[string]models.User, len(users)),
		byAccount:    make(map[string]models.User, len(users)),
	}
	for _, u := range users {
		r.byUserID[u.UserID] = u
		r.byCustomerID[u.CustomerID] = u
		if u.Account.AccountNumber != "" {
			r.byAccount[u.Account.AccountNumber] = u
		}
	}
	return r
}

// Count returns the total number of loaded users, for the health tool.
func (r *UsersRepository) Count() int { return len(r.users) }

func (r *UsersRepository) FindByUserID(userID string) (models.User, bool) {
	u, ok := r.byUserID[userID]
	return u, ok
}

func (r *UsersRepository) FindByCustomerID(customerID string) (models.User, bool) {
	u, ok := r.byCustomerID[customerID]
	return u, ok
}

// GetAccount returns the account owned by userID.
func (r *UsersRepository) GetAccount(userID string) (models.Account, bool) {
	u, ok := r.byUserID[userID]
	if !ok {
		return models.Account{}, false
	}
	return u.Account, true
}

// GetBalance returns the current balance for accountNumber directly,
// without the caller needing to know which user owns it.
func (r *UsersRepository) GetBalance(accountNumber string) (float64, bool) {
	u, ok := r.byAccount[accountNumber]
	if !ok {
		return 0, false
	}
	return u.Account.Balance, true
}

// SearchUsers returns every user matching every non-empty field in
// criteria. An all-empty criteria matches every user, mirroring
// search_transactions' same "every filter optional" contract.
func (r *UsersRepository) SearchUsers(criteria SearchUsersCriteria) []models.User {
	if criteria.isZero() {
		out := make([]models.User, len(r.users))
		copy(out, r.users)
		return out
	}
	var out []models.User
	for _, u := range r.users {
		if criteria.UserID != "" && !strings.EqualFold(u.UserID, criteria.UserID) {
			continue
		}
		if criteria.CustomerID != "" && !strings.EqualFold(u.CustomerID, criteria.CustomerID) {
			continue
		}
		if criteria.FirstName != "" && !containsFold(u.FirstName, criteria.FirstName) {
			continue
		}
		if criteria.LastName != "" && !containsFold(u.LastName, criteria.LastName) {
			continue
		}
		if criteria.Email != "" && !containsFold(u.Email, criteria.Email) {
			continue
		}
		if criteria.Phone != "" && !containsFold(u.Phone, criteria.Phone) {
			continue
		}
		if criteria.City != "" && !containsFold(u.City, criteria.City) {
			continue
		}
		out = append(out, u)
	}
	if out == nil {
		out = []models.User{}
	}
	return out
}

func containsFold(haystack, needle string) bool {
	return strings.Contains(strings.ToLower(haystack), strings.ToLower(needle))
}
