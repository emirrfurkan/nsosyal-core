package model

import "time"

// RefreshToken represents a persisted refresh token hash.
type RefreshToken struct {
	ID        string
	UserID    string
	TokenHash string
	ExpiresAt time.Time
	RevokedAt *time.Time
	CreatedAt time.Time
}

// AuthTokens is returned after login or refresh.
type AuthTokens struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
}

// AuthClaims holds the verified identity extracted from an access JWT.
type AuthClaims struct {
	UserID    string
	Role      string
	JTI       string
	ExpiresAt time.Time
}

// RegisterInput carries fields for user self-registration.
type RegisterInput struct {
	Username string
	Email    string
	Password string
}

// LoginInput carries credentials for login (either email or username + password).
type LoginInput struct {
	Email    string
	Username string
	Password string
}
