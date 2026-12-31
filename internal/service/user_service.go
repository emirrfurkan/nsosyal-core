package service

import (
	"context"
	"net/mail"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/repository"
)

const (
	DefaultListLimit = 20
	MaxListLimit     = 100
	maxEmailLength   = 254
)

var usernamePattern = regexp.MustCompile(`^[a-z0-9_]{3,30}$`)

// UserService holds the business rules for users.
type UserService struct {
	repo repository.UserRepository
}

func NewUserService(repo repository.UserRepository) *UserService {
	return &UserService{repo: repo}
}

func (s *UserService) Create(ctx context.Context, in model.CreateUserInput) (*model.User, error) {
	username, err := normalizeUsername(in.Username)
	if err != nil {
		return nil, err
	}
	email, err := normalizeEmail(in.Email)
	if err != nil {
		return nil, err
	}
	return s.repo.Create(ctx, model.CreateUserInput{Username: username, Email: email})
}

func (s *UserService) Get(ctx context.Context, id string) (*model.User, error) {
	if !isUUID(id) {
		return nil, model.ErrNotFound
	}
	return s.repo.GetByID(ctx, id)
}

// List clamps pagination parameters to safe bounds.
func (s *UserService) List(ctx context.Context, limit, offset int) ([]model.User, error) {
	if limit <= 0 {
		limit = DefaultListLimit
	}
	limit = min(limit, MaxListLimit)
	offset = max(offset, 0)
	return s.repo.List(ctx, limit, offset)
}

func (s *UserService) Update(ctx context.Context, id string, in model.UpdateUserInput) (*model.User, error) {
	if in.Username == nil && in.Email == nil {
		return nil, &model.ValidationError{Field: "body", Message: "at least one of username or email is required"}
	}
	if !isUUID(id) {
		return nil, model.ErrNotFound
	}
	var out model.UpdateUserInput
	if in.Username != nil {
		u, err := normalizeUsername(*in.Username)
		if err != nil {
			return nil, err
		}
		out.Username = &u
	}
	if in.Email != nil {
		e, err := normalizeEmail(*in.Email)
		if err != nil {
			return nil, err
		}
		out.Email = &e
	}
	return s.repo.Update(ctx, id, out)
}

func (s *UserService) Delete(ctx context.Context, id string) error {
	if !isUUID(id) {
		return model.ErrNotFound
	}
	return s.repo.Delete(ctx, id)
}

func normalizeUsername(v string) (string, error) {
	v = strings.ToLower(strings.TrimSpace(v))
	if !usernamePattern.MatchString(v) {
		return "", &model.ValidationError{
			Field:   "username",
			Message: "must be 3-30 characters: lowercase letters, digits or underscore",
		}
	}
	return v, nil
}

func normalizeEmail(v string) (string, error) {
	v = strings.ToLower(strings.TrimSpace(v))
	addr, err := mail.ParseAddress(v)
	if err != nil || addr.Address != v || len(v) > maxEmailLength {
		return "", &model.ValidationError{Field: "email", Message: "must be a valid email address"}
	}
	return v, nil
}

func isUUID(id string) bool {
	_, err := uuid.Parse(id)
	return err == nil
}
