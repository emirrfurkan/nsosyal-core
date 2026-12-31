package model

import (
	"errors"
	"fmt"
)

var (
	// ErrNotFound is returned when a requested resource does not exist.
	ErrNotFound = errors.New("resource not found")
	// ErrInvalidCredentials is used for both unknown users and wrong passwords
	// to prevent account enumeration.
	ErrInvalidCredentials = errors.New("invalid credentials")
	// ErrUnauthorized is returned when authentication is missing or invalid.
	ErrUnauthorized = errors.New("unauthorized")
	// ErrForbidden is returned when the caller lacks permission.
	ErrForbidden = errors.New("forbidden")
	// ErrInvalidToken is returned for expired, malformed, or unknown tokens.
	ErrInvalidToken = errors.New("invalid or expired token")
	// ErrTokenReused is returned when a previously revoked refresh token is presented again.
	ErrTokenReused = errors.New("refresh token has been revoked")
)

// ConflictError is returned when a unique field is already taken.
type ConflictError struct {
	Field string
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("%s is already taken", e.Field)
}

// ValidationError is returned when user input breaks a business rule.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}
