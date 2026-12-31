package repository

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/emirrfurkan/nsosyal-core/internal/auth"
	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// Integration test against a real PostgreSQL. Runs only when
// TEST_DATABASE_URL is set (CI sets it; locally: `make up` then export it).
func TestPostgresUserAndRefreshRepositories(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := NewPostgresPool(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, "TRUNCATE refresh_tokens, users CASCADE"); err != nil {
		t.Fatal(err)
	}

	userRepo := NewPostgresUserRepository(pool)
	tokenRepo := NewPostgresRefreshTokenRepository(pool)

	u, err := userRepo.Create(ctx, model.CreateUserInput{
		Username:     "emir",
		Email:        "emir@example.com",
		PasswordHash: "hashed-secret",
		Role:         model.RoleUser,
	})
	if err != nil {
		t.Fatal(err)
	}
	if u.Role != model.RoleUser || u.PasswordHash != "hashed-secret" {
		t.Fatalf("unexpected user: %+v", u)
	}

	var ce *model.ConflictError
	if _, err := userRepo.Create(ctx, model.CreateUserInput{Username: "emir", Email: "x@example.com", PasswordHash: "h"}); !errors.As(err, &ce) || ce.Field != "username" {
		t.Fatalf("want username conflict, got %v", err)
	}
	if _, err := userRepo.Create(ctx, model.CreateUserInput{Username: "x", Email: "emir@example.com", PasswordHash: "h"}); !errors.As(err, &ce) || ce.Field != "email" {
		t.Fatalf("want email conflict, got %v", err)
	}

	if got, err := userRepo.GetByEmail(ctx, "emir@example.com"); err != nil || got.ID != u.ID {
		t.Fatalf("get by email: %v %+v", err, got)
	}
	if got, err := userRepo.GetByUsername(ctx, "emir"); err != nil || got.ID != u.ID {
		t.Fatalf("get by username: %v %+v", err, got)
	}

	newEmail := "new@example.com"
	upd, err := userRepo.Update(ctx, u.ID, model.UpdateUserInput{Email: &newEmail})
	if err != nil || upd.Email != newEmail || upd.Username != "emir" {
		t.Fatalf("partial update: %v %+v", err, upd)
	}

	// Refresh token lifecycle: create -> get -> rotate -> reuse detection -> revoke all
	_, hash1, _ := auth.GenerateRefreshToken()
	_, hash2, _ := auth.GenerateRefreshToken()
	_, hash3, _ := auth.GenerateRefreshToken()
	now := time.Now().UTC()

	rt1, err := tokenRepo.Create(ctx, model.RefreshToken{UserID: u.ID, TokenHash: hash1, ExpiresAt: now.Add(24 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	fetched, err := tokenRepo.GetByHash(ctx, hash1)
	if err != nil || fetched.ID != rt1.ID || fetched.RevokedAt != nil {
		t.Fatalf("get by hash: %v %+v", err, fetched)
	}

	rt2, err := tokenRepo.Rotate(ctx, rt1.ID, model.RefreshToken{UserID: u.ID, TokenHash: hash2, ExpiresAt: now.Add(24 * time.Hour)}, now)
	if err != nil || rt2.TokenHash != hash2 {
		t.Fatalf("rotate: %v %+v", err, rt2)
	}
	// Rotating the already-revoked rt1 must fail with ErrTokenReused
	if _, err := tokenRepo.Rotate(ctx, rt1.ID, model.RefreshToken{UserID: u.ID, TokenHash: hash3, ExpiresAt: now.Add(24 * time.Hour)}, now); !errors.Is(err, model.ErrTokenReused) {
		t.Fatalf("second rotate should return ErrTokenReused, got %v", err)
	}

	if err := tokenRepo.RevokeAllForUser(ctx, u.ID, now); err != nil {
		t.Fatal(err)
	}
	fetched2, err := tokenRepo.GetByHash(ctx, hash2)
	if err != nil || fetched2.RevokedAt == nil {
		t.Fatalf("rt2 should be revoked after RevokeAllForUser: %v %+v", err, fetched2)
	}

	if err := userRepo.Delete(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := userRepo.GetByID(ctx, u.ID); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("want ErrNotFound after delete, got %v", err)
	}
	// ON DELETE CASCADE must remove user's refresh tokens as well
	if _, err := tokenRepo.GetByHash(ctx, hash2); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("refresh tokens should cascade delete with user, got %v", err)
	}
}
