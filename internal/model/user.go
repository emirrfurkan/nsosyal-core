package model

import "time"

// User is the core user entity stored in PostgreSQL.
type User struct {
	ID        string    `json:"id"`
	Username  string    `json:"username"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}

// CreateUserInput carries the fields required to create a user.
type CreateUserInput struct {
	Username string
	Email    string
}

// UpdateUserInput carries optional fields for a partial update.
// A nil pointer means "leave unchanged".
type UpdateUserInput struct {
	Username *string
	Email    *string
}
