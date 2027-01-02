package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// PostgresFollowRepository implements FollowRepository with transactional counter updates
// and single-query JOINs for cursor-paginated lists.
type PostgresFollowRepository struct {
	db *pgxpool.Pool
}

func NewPostgresFollowRepository(db *pgxpool.Pool) *PostgresFollowRepository {
	return &PostgresFollowRepository{db: db}
}

func (r *PostgresFollowRepository) Follow(ctx context.Context, followerID, followeeID string) (*model.Follow, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin follow tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var createdAt time.Time
	err = tx.QueryRow(ctx,
		`INSERT INTO follows (follower_id, followee_id) VALUES ($1, $2) RETURNING created_at`,
		followerID, followeeID).Scan(&createdAt)
	if err != nil {
		return nil, mapFollowError(err)
	}

	// Lock both user rows in deterministic UUID order to prevent deadlocks
	// when A follows B and B follows A concurrently.
	if err := lockUsersOrdered(ctx, tx, followerID, followeeID); err != nil {
		return nil, err
	}

	if _, err := tx.Exec(ctx,
		`UPDATE users SET following_count = following_count + 1 WHERE id = $1`,
		followerID); err != nil {
		return nil, mapError(err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE users SET follower_count = follower_count + 1 WHERE id = $1`,
		followeeID); err != nil {
		return nil, mapError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit follow tx: %w", err)
	}
	return &model.Follow{
		FollowerID: followerID,
		FolloweeID: followeeID,
		CreatedAt:  createdAt,
	}, nil
}

func (r *PostgresFollowRepository) Unfollow(ctx context.Context, followerID, followeeID string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin unfollow tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx,
		`DELETE FROM follows WHERE follower_id = $1 AND followee_id = $2`,
		followerID, followeeID)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() == 0 {
		return model.ErrNotFound
	}

	if err := lockUsersOrdered(ctx, tx, followerID, followeeID); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx,
		`UPDATE users SET following_count = GREATEST(following_count - 1, 0) WHERE id = $1`,
		followerID); err != nil {
		return mapError(err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE users SET follower_count = GREATEST(follower_count - 1, 0) WHERE id = $1`,
		followeeID); err != nil {
		return mapError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit unfollow tx: %w", err)
	}
	return nil
}

// ListFollowers returns a cursor-paginated page of followers using a single JOIN query (no N+1).
func (r *PostgresFollowRepository) ListFollowers(ctx context.Context, userID string, limit int, cursor *model.FollowCursor) ([]model.User, *model.FollowCursor, error) {
	const firstPage = `
		SELECT u.id, u.username, u.email, u.password_hash, u.role,
		       u.follower_count, u.following_count, u.created_at, f.created_at
		  FROM follows f
		  JOIN users u ON u.id = f.follower_id
		 WHERE f.followee_id = $1
		 ORDER BY f.created_at DESC, f.follower_id DESC
		 LIMIT $2`
	const nextPage = `
		SELECT u.id, u.username, u.email, u.password_hash, u.role,
		       u.follower_count, u.following_count, u.created_at, f.created_at
		  FROM follows f
		  JOIN users u ON u.id = f.follower_id
		 WHERE f.followee_id = $1
		   AND (f.created_at, f.follower_id) < ($2, $3)
		 ORDER BY f.created_at DESC, f.follower_id DESC
		 LIMIT $4`
	return r.queryUserPage(ctx, firstPage, nextPage, userID, limit, cursor)
}

// ListFollowing returns a cursor-paginated page of followed users using a single JOIN query (no N+1).
func (r *PostgresFollowRepository) ListFollowing(ctx context.Context, userID string, limit int, cursor *model.FollowCursor) ([]model.User, *model.FollowCursor, error) {
	const firstPage = `
		SELECT u.id, u.username, u.email, u.password_hash, u.role,
		       u.follower_count, u.following_count, u.created_at, f.created_at
		  FROM follows f
		  JOIN users u ON u.id = f.followee_id
		 WHERE f.follower_id = $1
		 ORDER BY f.created_at DESC, f.followee_id DESC
		 LIMIT $2`
	const nextPage = `
		SELECT u.id, u.username, u.email, u.password_hash, u.role,
		       u.follower_count, u.following_count, u.created_at, f.created_at
		  FROM follows f
		  JOIN users u ON u.id = f.followee_id
		 WHERE f.follower_id = $1
		   AND (f.created_at, f.followee_id) < ($2, $3)
		 ORDER BY f.created_at DESC, f.followee_id DESC
		 LIMIT $4`
	return r.queryUserPage(ctx, firstPage, nextPage, userID, limit, cursor)
}

func (r *PostgresFollowRepository) queryUserPage(
	ctx context.Context,
	firstPageSQL, nextPageSQL string,
	userID string,
	limit int,
	cursor *model.FollowCursor,
) ([]model.User, *model.FollowCursor, error) {
	var (
		rows pgx.Rows
		err  error
	)
	fetch := limit + 1
	if cursor == nil {
		rows, err = r.db.Query(ctx, firstPageSQL, userID, fetch)
	} else {
		rows, err = r.db.Query(ctx, nextPageSQL, userID, cursor.CreatedAt, cursor.UserID, fetch)
	}
	if err != nil {
		return nil, nil, mapError(err)
	}
	defer rows.Close()

	users := make([]model.User, 0, limit)
	var lastCreatedAt time.Time
	hasMore := false

	for rows.Next() {
		var (
			u           model.User
			followAdded time.Time
		)
		if err := rows.Scan(
			&u.ID, &u.Username, &u.Email, &u.PasswordHash, &u.Role,
			&u.FollowerCount, &u.FollowingCount, &u.CreatedAt, &followAdded,
		); err != nil {
			return nil, nil, mapError(err)
		}
		if len(users) == limit {
			hasMore = true
			break
		}
		users = append(users, u)
		lastCreatedAt = followAdded
	}
	if err := rows.Err(); err != nil {
		return nil, nil, mapError(err)
	}

	var next *model.FollowCursor
	if hasMore && len(users) > 0 {
		next = &model.FollowCursor{
			CreatedAt: lastCreatedAt,
			UserID:    users[len(users)-1].ID,
		}
	}
	return users, next, nil
}

// ListFollowerIDs returns a cursor-paginated batch of follower IDs (used for fan-out).
func (r *PostgresFollowRepository) ListFollowerIDs(ctx context.Context, userID string, limit int, cursor *model.FollowCursor) ([]string, *model.FollowCursor, error) {
	var (
		rows pgx.Rows
		err  error
	)
	fetch := limit + 1
	if cursor == nil {
		rows, err = r.db.Query(ctx, `
			SELECT follower_id, created_at
			  FROM follows
			 WHERE followee_id = $1
			 ORDER BY created_at DESC, follower_id DESC
			 LIMIT $2`, userID, fetch)
	} else {
		rows, err = r.db.Query(ctx, `
			SELECT follower_id, created_at
			  FROM follows
			 WHERE followee_id = $1
			   AND (created_at, follower_id) < ($2, $3)
			 ORDER BY created_at DESC, follower_id DESC
			 LIMIT $4`, userID, cursor.CreatedAt, cursor.UserID, fetch)
	}
	if err != nil {
		return nil, nil, mapError(err)
	}
	defer rows.Close()

	ids := make([]string, 0, limit)
	var lastCreatedAt time.Time
	hasMore := false

	for rows.Next() {
		var (
			id          string
			followAdded time.Time
		)
		if err := rows.Scan(&id, &followAdded); err != nil {
			return nil, nil, mapError(err)
		}
		if len(ids) == limit {
			hasMore = true
			break
		}
		ids = append(ids, id)
		lastCreatedAt = followAdded
	}
	if err := rows.Err(); err != nil {
		return nil, nil, mapError(err)
	}

	var next *model.FollowCursor
	if hasMore && len(ids) > 0 {
		next = &model.FollowCursor{
			CreatedAt: lastCreatedAt,
			UserID:    ids[len(ids)-1],
		}
	}
	return ids, next, nil
}

// ListFollowingIDs returns a cursor-paginated batch of followed user IDs (used for pull-fallback feed rebuild).
func (r *PostgresFollowRepository) ListFollowingIDs(ctx context.Context, userID string, limit int, cursor *model.FollowCursor) ([]string, *model.FollowCursor, error) {
	var (
		rows pgx.Rows
		err  error
	)
	fetch := limit + 1
	if cursor == nil {
		rows, err = r.db.Query(ctx, `
			SELECT followee_id, created_at
			  FROM follows
			 WHERE follower_id = $1
			 ORDER BY created_at DESC, followee_id DESC
			 LIMIT $2`, userID, fetch)
	} else {
		rows, err = r.db.Query(ctx, `
			SELECT followee_id, created_at
			  FROM follows
			 WHERE follower_id = $1
			   AND (created_at, followee_id) < ($2, $3)
			 ORDER BY created_at DESC, followee_id DESC
			 LIMIT $4`, userID, cursor.CreatedAt, cursor.UserID, fetch)
	}
	if err != nil {
		return nil, nil, mapError(err)
	}
	defer rows.Close()

	ids := make([]string, 0, limit)
	var lastCreatedAt time.Time
	hasMore := false

	for rows.Next() {
		var (
			id          string
			followAdded time.Time
		)
		if err := rows.Scan(&id, &followAdded); err != nil {
			return nil, nil, mapError(err)
		}
		if len(ids) == limit {
			hasMore = true
			break
		}
		ids = append(ids, id)
		lastCreatedAt = followAdded
	}
	if err := rows.Err(); err != nil {
		return nil, nil, mapError(err)
	}

	var next *model.FollowCursor
	if hasMore && len(ids) > 0 {
		next = &model.FollowCursor{
			CreatedAt: lastCreatedAt,
			UserID:    ids[len(ids)-1],
		}
	}
	return ids, next, nil
}

func lockUsersOrdered(ctx context.Context, tx pgx.Tx, a, b string) error {
	rows, err := tx.Query(ctx, `SELECT id FROM users WHERE id IN ($1, $2) ORDER BY id FOR UPDATE`, a, b)
	if err != nil {
		return mapError(err)
	}
	rows.Close()
	return rows.Err()
}

func mapFollowError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505": // unique_violation (follows_pkey)
			return model.ErrAlreadyFollowing
		case "23503": // foreign_key_violation (target user missing)
			return model.ErrNotFound
		case "23514": // check_violation (follows_no_self_follow)
			return model.ErrSelfFollow
		}
	}
	return mapError(err)
}
