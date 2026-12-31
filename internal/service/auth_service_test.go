package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/emirrfurkan/nsosyal-core/internal/auth"
	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/repository"
)

func newAuthFixture(t *testing.T) (*AuthService, *auth.TokenManager, *time.Time) {
	t.Helper()
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	users := repository.NewMemoryUserRepository()
	tokens := repository.NewMemoryRefreshTokenRepository()
	mgr := auth.NewTokenManager("0123456789abcdef0123456789abcdef", 15*time.Minute).WithClock(clock)
	svc := NewAuthService(users, tokens, mgr, 7*24*time.Hour, bcrypt.MinCost).WithClock(clock)
	return svc, mgr, &now
}

func TestAuthRegisterAndLogin(t *testing.T) {
	svc, mgr, _ := newAuthFixture(t)
	ctx := context.Background()

	u, err := svc.Register(ctx, model.RegisterInput{
		Username: "Emir_1",
		Email:    "Emir@Example.com",
		Password: "strongpassword",
	})
	if err != nil {
		t.Fatal(err)
	}
	if u.Role != model.RoleUser || u.Username != "emir_1" || u.Email != "emir@example.com" {
		t.Fatalf("unexpected user: %+v", u)
	}
	if u.PasswordHash == "" || u.PasswordHash == "strongpassword" {
		t.Fatal("password must be stored hashed")
	}

	// Login by email
	toks, err := svc.Login(ctx, model.LoginInput{Email: "EMIR@example.com", Password: "strongpassword"})
	if err != nil {
		t.Fatal(err)
	}
	if toks.AccessToken == "" || toks.RefreshToken == "" || toks.TokenType != "Bearer" || toks.ExpiresIn != 900 {
		t.Fatalf("unexpected tokens: %+v", toks)
	}
	claims, err := mgr.ParseAccessToken(toks.AccessToken)
	if err != nil || claims.UserID != u.ID || claims.Role != model.RoleUser {
		t.Fatalf("claims mismatch: err=%v claims=%+v", err, claims)
	}

	// Login by username
	if _, err := svc.Login(ctx, model.LoginInput{Username: "emir_1", Password: "strongpassword"}); err != nil {
		t.Fatalf("login by username failed: %v", err)
	}

	// Wrong password vs unknown user return identical error
	_, errWrongPass := svc.Login(ctx, model.LoginInput{Email: "emir@example.com", Password: "wrongpassword"})
	_, errNoUser := svc.Login(ctx, model.LoginInput{Email: "nobody@example.com", Password: "wrongpassword"})
	if !errors.Is(errWrongPass, model.ErrInvalidCredentials) || !errors.Is(errNoUser, model.ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials for both, got %v / %v", errWrongPass, errNoUser)
	}
	if errWrongPass.Error() != errNoUser.Error() {
		t.Fatalf("error messages must match to prevent enumeration: %q vs %q", errWrongPass, errNoUser)
	}
}

func TestAuthRefreshRotationAndReuseDetection(t *testing.T) {
	svc, _, now := newAuthFixture(t)
	ctx := context.Background()

	_, err := svc.Register(ctx, model.RegisterInput{
		Username: "alice",
		Email:    "alice@example.com",
		Password: "password123",
	})
	if err != nil {
		t.Fatal(err)
	}

	tok1, err := svc.Login(ctx, model.LoginInput{Email: "alice@example.com", Password: "password123"})
	if err != nil {
		t.Fatal(err)
	}
	// Separate active session (e.g. another device)
	otherSession, err := svc.Login(ctx, model.LoginInput{Email: "alice@example.com", Password: "password123"})
	if err != nil {
		t.Fatal(err)
	}

	// Rotate tok1 -> tok2
	tok2, err := svc.Refresh(ctx, tok1.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if tok2.RefreshToken == tok1.RefreshToken {
		t.Fatal("refresh token must rotate")
	}

	// Reuse tok1 (stolen/replayed old token) -> must fail AND revoke ALL sessions (tok2 & otherSession)
	if _, err := svc.Refresh(ctx, tok1.RefreshToken); !errors.Is(err, model.ErrTokenReused) {
		t.Fatalf("want ErrTokenReused, got %v", err)
	}
	if _, err := svc.Refresh(ctx, tok2.RefreshToken); !errors.Is(err, model.ErrTokenReused) {
		t.Fatalf("rotated token should have been revoked on reuse detection, got %v", err)
	}
	if _, err := svc.Refresh(ctx, otherSession.RefreshToken); !errors.Is(err, model.ErrTokenReused) {
		t.Fatalf("other device session should also be revoked on reuse detection, got %v", err)
	}

	// New login + expired refresh token
	tok3, err := svc.Login(ctx, model.LoginInput{Email: "alice@example.com", Password: "password123"})
	if err != nil {
		t.Fatal(err)
	}
	*now = now.Add(8 * 24 * time.Hour)
	if _, err := svc.Refresh(ctx, tok3.RefreshToken); !errors.Is(err, model.ErrInvalidToken) {
		t.Fatalf("expired refresh token should return ErrInvalidToken, got %v", err)
	}
}

func TestAuthLogout(t *testing.T) {
	svc, _, _ := newAuthFixture(t)
	ctx := context.Background()

	_, _ = svc.Register(ctx, model.RegisterInput{Username: "bob", Email: "bob@example.com", Password: "password123"})
	tok, err := svc.Login(ctx, model.LoginInput{Email: "bob@example.com", Password: "password123"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Logout(ctx, tok.RefreshToken); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Refresh(ctx, tok.RefreshToken); !errors.Is(err, model.ErrTokenReused) {
		t.Fatalf("logged-out refresh token must be rejected, got %v", err)
	}
	// Idempotent logout for unknown token
	if err := svc.Logout(ctx, "unknown-token"); err != nil {
		t.Fatalf("unknown token logout should be idempotent, got %v", err)
	}
}
