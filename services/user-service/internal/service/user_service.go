package service

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/ManishMani-Dev/FoodDash/pkg/auth"
	"github.com/ManishMani-Dev/FoodDash/services/user-service/internal/repository"
)

var (
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrInvalidRole        = errors.New("invalid role")
)

// UserService holds business rules: hashing, validation, token issuance.
type UserService struct {
	repo   repository.UserRepository
	tokens *auth.Manager
}

func New(repo repository.UserRepository, tokens *auth.Manager) *UserService {
	return &UserService{repo: repo, tokens: tokens}
}

type AuthResult struct {
	Token string
	User  *repository.User
}

func (s *UserService) Signup(ctx context.Context, email, password, name, role string) (*AuthResult, error) {
	if !validRole(role) {
		return nil, ErrInvalidRole
	}
	// bcrypt automatically salts; cost 12 is a sensible default.
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return nil, err
	}
	u := &repository.User{
		ID:           uuid.NewString(),
		Email:        email,
		PasswordHash: string(hash),
		Name:         name,
		Role:         role,
	}
	if err := s.repo.Create(ctx, u); err != nil {
		return nil, err
	}
	return s.issue(u)
}

func (s *UserService) Login(ctx context.Context, email, password string) (*AuthResult, error) {
	u, err := s.repo.GetByEmail(ctx, email)
	if err != nil {
		// Same error whether the email is unknown or the password is wrong —
		// don't leak which accounts exist.
		return nil, ErrInvalidCredentials
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		return nil, ErrInvalidCredentials
	}
	return s.issue(u)
}

func (s *UserService) GetByID(ctx context.Context, id string) (*repository.User, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *UserService) issue(u *repository.User) (*AuthResult, error) {
	token, err := s.tokens.Generate(u.ID, auth.Role(u.Role))
	if err != nil {
		return nil, err
	}
	return &AuthResult{Token: token, User: u}, nil
}

func validRole(r string) bool {
	switch auth.Role(r) {
	case auth.RoleCustomer, auth.RoleRestaurant, auth.RoleDriver, auth.RoleSupport:
		// 'support' is self-assignable here only to keep the demo runnable; in
		// production you'd provision support agents out-of-band like admin.
		return true // admin is not self-assignable via signup
	}
	return false
}
