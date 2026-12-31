package auth

import (
	"fmt"

	"golang.org/x/crypto/bcrypt"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

const (
	MinPasswordLen = 8
	MaxPasswordLen = 72 // bcrypt truncates silently beyond 72 bytes
)

// ValidatePassword checks basic password length constraints.
func ValidatePassword(plain string) error {
	if len(plain) < MinPasswordLen {
		return &model.ValidationError{
			Field:   "password",
			Message: "must be at least 8 characters",
		}
	}
	if len(plain) > MaxPasswordLen {
		return &model.ValidationError{
			Field:   "password",
			Message: "must be at most 72 bytes",
		}
	}
	return nil
}

// HashPassword hashes a plaintext password with bcrypt at the given cost.
func HashPassword(plain string, cost int) (string, error) {
	if err := ValidatePassword(plain); err != nil {
		return "", err
	}
	b, err := bcrypt.GenerateFromPassword([]byte(plain), cost)
	if err != nil {
		return "", fmt.Errorf("bcrypt hash: %w", err)
	}
	return string(b), nil
}

// VerifyPassword compares a bcrypt hash against a plaintext password in constant time.
func VerifyPassword(hash, plain string) bool {
	if hash == "" || plain == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}
