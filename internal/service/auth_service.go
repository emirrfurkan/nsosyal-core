package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/emirrfurkan/nsosyal-core/internal/auth"
	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/repository"
)

// TokenBlacklist revokes JWT IDs until their original expiry.
type TokenBlacklist interface {
	Revoke(ctx context.Context, jti string, ttl time.Duration) error
}

// AuthService orchestrates registration, login, token refresh rotation, and logout.
type AuthService struct {
	users      repository.UserRepository
	tokens     repository.RefreshTokenRepository
	jwt        *auth.TokenManager
	blacklist  TokenBlacklist
	refreshTTL time.Duration
	bcryptCost int
	dummyHash  string
	now        func() time.Time
}

func NewAuthService(
	users repository.UserRepository,
	tokens repository.RefreshTokenRepository,
	jwt *auth.TokenManager,
	refreshTTL time.Duration,
	bcryptCost int,
) *AuthService {
	// Precompute a dummy hash with the exact configured cost so unknown-user
	// logins spend the same bcrypt work as wrong-password logins.
	dummy, _ := auth.HashPassword("dummy-timing-guard", bcryptCost)
	return &AuthService{
		users:      users,
		tokens:     tokens,
		jwt:        jwt,
		refreshTTL: refreshTTL,
		bcryptCost: bcryptCost,
		dummyHash:  dummy,
		now:        time.Now,
	}
}

// WithClock overrides the clock used for expiry checks (intended for tests).
func (s *AuthService) WithClock(now func() time.Time) *AuthService {
	s.now = now
	return s
}

// WithBlacklist attaches a Redis JWT blacklist invoked on Logout.
func (s *AuthService) WithBlacklist(bl TokenBlacklist) *AuthService {
	s.blacklist = bl
	return s
}

func (s *AuthService) Register(ctx context.Context, in model.RegisterInput) (*model.User, error) {
	username, err := normalizeUsername(in.Username)
	if err != nil {
		return nil, err
	}
	email, err := normalizeEmail(in.Email)
	if err != nil {
		return nil, err
	}
	hash, err := auth.HashPassword(in.Password, s.bcryptCost)
	if err != nil {
		return nil, err
	}
	// Self-registration always assigns the standard user role.
	return s.users.Create(ctx, model.CreateUserInput{
		Username:     username,
		Email:        email,
		PasswordHash: hash,
		Role:         model.RoleUser,
	})
}

func (s *AuthService) Login(ctx context.Context, in model.LoginInput) (*model.AuthTokens, error) {
	email := strings.ToLower(strings.TrimSpace(in.Email))
	username := strings.ToLower(strings.TrimSpace(in.Username))
	if email == "" && username == "" {
		return nil, &model.ValidationError{Field: "credentials", Message: "email or username is required"}
	}
	if in.Password == "" {
		return nil, &model.ValidationError{Field: "password", Message: "password is required"}
	}

	var (
		u   *model.User
		err error
	)
	if email != "" {
		u, err = s.users.GetByEmail(ctx, email)
	} else {
		u, err = s.users.GetByUsername(ctx, username)
	}

	if errors.Is(err, model.ErrNotFound) {
		// Spend equal bcrypt time to mitigate user-enumeration timing attacks.
		auth.VerifyPassword(s.dummyHash, in.Password)
		return nil, model.ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}

	if !auth.VerifyPassword(u.PasswordHash, in.Password) {
		return nil, model.ErrInvalidCredentials
	}

	return s.issueTokenPair(ctx, u, "")
}

func (s *AuthService) Refresh(ctx context.Context, rawRefreshToken string) (*model.AuthTokens, error) {
	rawRefreshToken = strings.TrimSpace(rawRefreshToken)
	if rawRefreshToken == "" {
		return nil, &model.ValidationError{Field: "refresh_token", Message: "refresh_token is required"}
	}

	now := s.now().UTC()
	hash := auth.HashRefreshToken(rawRefreshToken)
	rt, err := s.tokens.GetByHash(ctx, hash)
	if errors.Is(err, model.ErrNotFound) {
		return nil, model.ErrInvalidToken
	}
	if err != nil {
		return nil, err
	}

	// Token reuse detection: a previously revoked token was presented again.
	// Revoke every active refresh token for this user to stop stolen-token abuse.
	if rt.RevokedAt != nil {
		slog.WarnContext(ctx, "refresh token reuse detected; revoking all user sessions", "user_id", rt.UserID)
		if revErr := s.tokens.RevokeAllForUser(ctx, rt.UserID, now); revErr != nil {
			return nil, fmt.Errorf("revoke all tokens on reuse: %w", revErr)
		}
		return nil, model.ErrTokenReused
	}

	if !now.Before(rt.ExpiresAt) {
		_ = s.tokens.Revoke(ctx, rt.ID, now)
		return nil, model.ErrInvalidToken
	}

	u, err := s.users.GetByID(ctx, rt.UserID)
	if errors.Is(err, model.ErrNotFound) {
		return nil, model.ErrInvalidToken
	}
	if err != nil {
		return nil, err
	}

	return s.issueTokenPair(ctx, u, rt.ID)
}

func (s *AuthService) Logout(ctx context.Context, rawRefreshToken string, accessToken ...string) error {
	rawRefreshToken = strings.TrimSpace(rawRefreshToken)
	if rawRefreshToken == "" {
		return &model.ValidationError{Field: "refresh_token", Message: "refresh_token is required"}
	}

	// If an access token was also supplied, blacklist its jti for its remaining lifetime.
	if s.blacklist != nil && len(accessToken) > 0 && accessToken[0] != "" {
		if claims, err := s.jwt.ParseAccessToken(accessToken[0]); err == nil {
			if rem := claims.ExpiresAt.Sub(s.now().UTC()); rem > 0 {
				if blErr := s.blacklist.Revoke(ctx, claims.JTI, rem); blErr != nil {
					slog.WarnContext(ctx, "failed to blacklist access token on logout", "jti", claims.JTI, "err", blErr)
				}
			}
		}
	}

	hash := auth.HashRefreshToken(rawRefreshToken)
	rt, err := s.tokens.GetByHash(ctx, hash)
	if errors.Is(err, model.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.tokens.Revoke(ctx, rt.ID, s.now().UTC())
}

func (s *AuthService) issueTokenPair(ctx context.Context, u *model.User, rotateFromID string) (*model.AuthTokens, error) {
	accessToken, _, _, err := s.jwt.GenerateAccessToken(u.ID, u.Role)
	if err != nil {
		return nil, err
	}
	rawRefresh, refreshHash, err := auth.GenerateRefreshToken()
	if err != nil {
		return nil, err
	}

	now := s.now().UTC()
	nextRT := model.RefreshToken{
		UserID:    u.ID,
		TokenHash: refreshHash,
		ExpiresAt: now.Add(s.refreshTTL),
	}

	if rotateFromID != "" {
		_, err = s.tokens.Rotate(ctx, rotateFromID, nextRT, now)
		if errors.Is(err, model.ErrTokenReused) {
			slog.WarnContext(ctx, "concurrent refresh token reuse detected; revoking all user sessions", "user_id", u.ID)
			_ = s.tokens.RevokeAllForUser(ctx, u.ID, now)
			return nil, model.ErrTokenReused
		}
	} else {
		_, err = s.tokens.Create(ctx, nextRT)
	}
	if err != nil {
		return nil, err
	}

	return &model.AuthTokens{
		AccessToken:  accessToken,
		TokenType:    "Bearer",
		ExpiresIn:    int64(s.jwt.AccessTTL().Seconds()),
		RefreshToken: rawRefresh,
	}, nil
}
