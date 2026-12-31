package model

import (
	"log/slog"
	"time"
)

const (
	RoleUser  = "user"
	RoleAdmin = "admin"
)

// User is the core user entity stored in PostgreSQL.
type User struct {
	ID             string    `json:"id"`
	Username       string    `json:"username"`
	Email          string    `json:"email"`
	PasswordHash   string    `json:"-"`
	Role           string    `json:"role"`
	FollowerCount  int       `json:"follower_count"`
	FollowingCount int       `json:"following_count"`
	CreatedAt      time.Time `json:"created_at"`
}

// LogValue ensures PasswordHash is never leaked into structured logs.
func (u User) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("id", u.ID),
		slog.String("username", u.Username),
		slog.String("role", u.Role),
	)
}

// CreateUserInput carries the fields required to create a user.
type CreateUserInput struct {
	Username     string
	Email        string
	Password     string
	PasswordHash string
	Role         string
}

// UpdateUserInput carries optional fields for a partial update.
// A nil pointer means "leave unchanged".
type UpdateUserInput struct {
	Username *string
	Email    *string
}
