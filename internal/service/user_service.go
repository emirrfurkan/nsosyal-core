package service

import (
	"context"
	"net/mail"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/emirrfurkan/nsosyal-core/internal/auth"
	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/repository"
	"github.com/emirrfurkan/nsosyal-core/internal/repository/redisstore"
)

const (
	DefaultListLimit = 20
	MaxListLimit     = 100
	maxEmailLength   = 254
)

var usernamePattern = regexp.MustCompile(`^[a-z0-9_]{3,30}$`)

// UserService holds the business rules for users.
type UserService struct {
	repo       repository.UserRepository
	cache      *redisstore.Cache
	bcryptCost int
}

func NewUserService(repo repository.UserRepository, bcryptCost ...int) *UserService {
	cost := bcrypt.DefaultCost
	if len(bcryptCost) > 0 && bcryptCost[0] >= bcrypt.MinCost {
		cost = bcryptCost[0]
	}
	return &UserService{repo: repo, bcryptCost: cost}
}

// WithCache attaches a Redis cache-aside layer for user lookups.
func (s *UserService) WithCache(cache *redisstore.Cache) *UserService {
	s.cache = cache
	return s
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
	role := in.Role
	if role == "" {
		role = model.RoleUser
	}
	if role != model.RoleUser && role != model.RoleAdmin {
		return nil, &model.ValidationError{Field: "role", Message: "must be user or admin"}
	}

	hash := in.PasswordHash
	if hash == "" {
		hash, err = auth.HashPassword(in.Password, s.bcryptCost)
		if err != nil {
			return nil, err
		}
	}

	return s.repo.Create(ctx, model.CreateUserInput{
		Username:     username,
		Email:        email,
		PasswordHash: hash,
		Role:         role,
	})
}

func (s *UserService) Get(ctx context.Context, id string) (*model.User, error) {
	if !isUUID(id) {
		return nil, model.ErrNotFound
	}
	return redisstore.GetOrLoad(ctx, s.cache, redisstore.UserCacheKey(id), func(ctx context.Context) (*model.User, error) {
		return s.repo.GetByID(ctx, id)
	})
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

func (s *UserService) Update(ctx context.Context, actor *model.AuthClaims, id string, in model.UpdateUserInput) (*model.User, error) {
	if !canManageUser(actor, id) {
		return nil, model.ErrForbidden
	}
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
	u, err := s.repo.Update(ctx, id, out)
	if err != nil {
		return nil, err
	}
	s.cache.Delete(ctx, redisstore.UserCacheKey(id))
	return u, nil
}

func (s *UserService) Delete(ctx context.Context, actor *model.AuthClaims, id string) error {
	if !canManageUser(actor, id) {
		return model.ErrForbidden
	}
	if !isUUID(id) {
		return model.ErrNotFound
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	s.cache.Delete(ctx, redisstore.UserCacheKey(id))
	return nil
}

func canManageUser(actor *model.AuthClaims, targetID string) bool {
	return actor != nil && (actor.Role == model.RoleAdmin || actor.UserID == targetID)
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
