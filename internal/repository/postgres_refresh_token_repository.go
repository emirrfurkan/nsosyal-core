package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// PostgresRefreshTokenRepository is the pgx-backed RefreshTokenRepository.
type PostgresRefreshTokenRepository struct {
	db *pgxpool.Pool
}

func NewPostgresRefreshTokenRepository(db *pgxpool.Pool) *PostgresRefreshTokenRepository {
	return &PostgresRefreshTokenRepository{db: db}
}

const refreshTokenColumns = "id, user_id, token_hash, expires_at, revoked_at, created_at"

func scanRefreshToken(row pgx.Row) (*model.RefreshToken, error) {
	var rt model.RefreshToken
	if err := row.Scan(&rt.ID, &rt.UserID, &rt.TokenHash, &rt.ExpiresAt, &rt.RevokedAt, &rt.CreatedAt); err != nil {
		return nil, mapError(err)
	}
	return &rt, nil
}

func (r *PostgresRefreshTokenRepository) Create(ctx context.Context, rt model.RefreshToken) (*model.RefreshToken, error) {
	row := r.db.QueryRow(ctx,
		`INSERT INTO refresh_tokens (user_id, token_hash, expires_at)
		 VALUES ($1, $2, $3)
		 RETURNING `+refreshTokenColumns,
		rt.UserID, rt.TokenHash, rt.ExpiresAt)
	return scanRefreshToken(row)
}

func (r *PostgresRefreshTokenRepository) GetByHash(ctx context.Context, tokenHash string) (*model.RefreshToken, error) {
	row := r.db.QueryRow(ctx,
		`SELECT `+refreshTokenColumns+` FROM refresh_tokens WHERE token_hash = $1`,
		tokenHash)
	return scanRefreshToken(row)
}

func (r *PostgresRefreshTokenRepository) Rotate(ctx context.Context, oldID string, next model.RefreshToken, at time.Time) (*model.RefreshToken, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin rotate tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Guard against concurrent refresh of the same token.
	tag, err := tx.Exec(ctx,
		`UPDATE refresh_tokens SET revoked_at = $2 WHERE id = $1 AND revoked_at IS NULL`,
		oldID, at)
	if err != nil {
		return nil, mapError(err)
	}
	if tag.RowsAffected() == 0 {
		return nil, model.ErrTokenReused
	}

	row := tx.QueryRow(ctx,
		`INSERT INTO refresh_tokens (user_id, token_hash, expires_at)
		 VALUES ($1, $2, $3)
		 RETURNING `+refreshTokenColumns,
		next.UserID, next.TokenHash, next.ExpiresAt)
	created, err := scanRefreshToken(row)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit rotate tx: %w", err)
	}
	return created, nil
}

func (r *PostgresRefreshTokenRepository) Revoke(ctx context.Context, id string, at time.Time) error {
	_, err := r.db.Exec(ctx,
		`UPDATE refresh_tokens SET revoked_at = COALESCE(revoked_at, $2) WHERE id = $1`,
		id, at)
	return mapError(err)
}

func (r *PostgresRefreshTokenRepository) RevokeAllForUser(ctx context.Context, userID string, at time.Time) error {
	_, err := r.db.Exec(ctx,
		`UPDATE refresh_tokens SET revoked_at = $2 WHERE user_id = $1 AND revoked_at IS NULL`,
		userID, at)
	return mapError(err)
}
