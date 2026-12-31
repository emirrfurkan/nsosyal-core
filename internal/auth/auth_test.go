package auth

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

func TestPasswordHashing(t *testing.T) {
	hash, err := HashPassword("supersecret123", bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if hash == "supersecret123" || !strings.HasPrefix(hash, "$2") {
		t.Fatalf("unexpected hash format: %q", hash)
	}
	if !VerifyPassword(hash, "supersecret123") {
		t.Fatal("expected password to verify")
	}
	if VerifyPassword(hash, "wrongpassword") {
		t.Fatal("wrong password should fail")
	}

	var ve *model.ValidationError
	if _, err := HashPassword("short", bcrypt.MinCost); !errors.As(err, &ve) {
		t.Fatalf("short password should return ValidationError, got %v", err)
	}
	if _, err := HashPassword(strings.Repeat("a", 73), bcrypt.MinCost); !errors.As(err, &ve) {
		t.Fatalf("over-72-byte password should return ValidationError, got %v", err)
	}
}

func TestTokenManager(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	mgr := NewTokenManager("0123456789abcdef0123456789abcdef", 15*time.Minute).WithClock(func() time.Time { return now })

	tok, jti, exp, err := mgr.GenerateAccessToken("user-123", model.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	if jti == "" || !exp.Equal(now.Add(15*time.Minute)) {
		t.Fatalf("unexpected jti=%q exp=%v", jti, exp)
	}

	claims, err := mgr.ParseAccessToken(tok)
	if err != nil {
		t.Fatal(err)
	}
	if claims.UserID != "user-123" || claims.Role != model.RoleUser || claims.JTI != jti {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	// Expired token
	now = now.Add(16 * time.Minute)
	if _, err := mgr.ParseAccessToken(tok); !errors.Is(err, model.ErrInvalidToken) {
		t.Fatalf("expired token should fail with ErrInvalidToken, got %v", err)
	}

	// Tampered signature
	now = time.Date(2026, 12, 31, 12, 5, 0, 0, time.UTC)
	parts := strings.Split(tok, ".")
	tampered := parts[0] + "." + parts[1] + ".invalidsignature"
	if _, err := mgr.ParseAccessToken(tampered); !errors.Is(err, model.ErrInvalidToken) {
		t.Fatalf("tampered token should fail, got %v", err)
	}

	// Wrong secret
	otherMgr := NewTokenManager("ffffffffffffffffffffffffffffffff", 15*time.Minute).WithClock(func() time.Time { return now })
	if _, err := otherMgr.ParseAccessToken(tok); !errors.Is(err, model.ErrInvalidToken) {
		t.Fatalf("wrong secret should fail, got %v", err)
	}

	// alg: none attack
	noneTok, err := jwt.NewWithClaims(jwt.SigningMethodNone, accessClaims{
		Role: model.RoleAdmin,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "user-123",
			ID:        "jti-1",
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
		},
	}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.ParseAccessToken(noneTok); !errors.Is(err, model.ErrInvalidToken) {
		t.Fatalf("alg:none token must be rejected, got %v", err)
	}
}

func TestRefreshTokenGeneration(t *testing.T) {
	raw1, hash1, err := GenerateRefreshToken()
	if err != nil {
		t.Fatal(err)
	}
	raw2, hash2, err := GenerateRefreshToken()
	if err != nil {
		t.Fatal(err)
	}
	if raw1 == raw2 || hash1 == hash2 {
		t.Fatal("generated tokens must be unique")
	}
	if len(hash1) != 64 || hash1 != HashRefreshToken(raw1) {
		t.Fatalf("unexpected hash: %q", hash1)
	}
}
