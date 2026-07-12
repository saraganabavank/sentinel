// Package service holds the business logic between MCP tool handlers and
// the repository layer: request validation (via internal/validator),
// parsing raw string/pointer arguments into repository-ready types, and
// orchestration that spans more than one repository call. Tool handlers
// never call a repository directly.
package service

import (
	"fmt"

	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/models"
	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/repository"
	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/validator"
)

type UserService struct {
	users *repository.UsersRepository
}

func NewUserService(users *repository.UsersRepository) *UserService {
	return &UserService{users: users}
}

// SearchUsers has no required fields -- an empty criteria is a valid
// request ("list every user"), so there is nothing here to validate
// beyond what SearchUsersCriteria's own field types already guarantee.
func (s *UserService) SearchUsers(criteria repository.SearchUsersCriteria) []models.User {
	return s.users.SearchUsers(criteria)
}

func (s *UserService) GetUser(userID string) (models.User, error) {
	v := validator.New()
	validator.Required(v, "userId", userID)
	if err := v.ErrorOrNil(); err != nil {
		return models.User{}, err
	}
	user, ok := s.users.FindByUserID(userID)
	if !ok {
		return models.User{}, fmt.Errorf("user %q not found", userID)
	}
	return user, nil
}

func (s *UserService) GetAccountDetails(userID string) (models.Account, error) {
	v := validator.New()
	validator.Required(v, "userId", userID)
	if err := v.ErrorOrNil(); err != nil {
		return models.Account{}, err
	}
	account, ok := s.users.GetAccount(userID)
	if !ok {
		return models.Account{}, fmt.Errorf("user %q not found", userID)
	}
	return account, nil
}

func (s *UserService) GetBalance(accountNumber string) (float64, error) {
	v := validator.New()
	validator.Required(v, "accountNumber", accountNumber)
	if err := v.ErrorOrNil(); err != nil {
		return 0, err
	}
	balance, ok := s.users.GetBalance(accountNumber)
	if !ok {
		return 0, fmt.Errorf("account %q not found", accountNumber)
	}
	return balance, nil
}

// Count returns the total number of loaded users, for the health tool.
func (s *UserService) Count() int { return s.users.Count() }
