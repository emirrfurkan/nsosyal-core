package repository

import (
	"context"
	"time"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// RefreshTokenRepository manages hashed refresh tokens and supports atomic rotation.
type RefreshTokenRepository interface {
	Create(ctx context.Context, rt model.RefreshToken) (*model.RefreshToken, error)
	GetByHash(ctx context.Context, tokenHash string) (*model.RefreshToken, error)
	// Rotate atomically revokes oldID (only if still active) and inserts next.
	// If oldID was already revoked, Rotate returns model.ErrTokenReused without inserting next.
	Rotate(ctx context.Context, oldID string, next model.RefreshToken, at time.Time) (*model.RefreshToken, error)
	Revoke(ctx context.Context, id string, at time.Time) error
	RevokeAllForUser(ctx context.Context, userID string, at time.Time) error
}
