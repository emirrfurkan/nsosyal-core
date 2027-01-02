package repository

import (
	"context"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// FollowRepository manages follow edges and denormalized user counters atomically.
type FollowRepository interface {
	Follow(ctx context.Context, followerID, followeeID string) (*model.Follow, error)
	Unfollow(ctx context.Context, followerID, followeeID string) error
	ListFollowers(ctx context.Context, userID string, limit int, cursor *model.FollowCursor) ([]model.User, *model.FollowCursor, error)
	ListFollowing(ctx context.Context, userID string, limit int, cursor *model.FollowCursor) ([]model.User, *model.FollowCursor, error)
	ListFollowerIDs(ctx context.Context, userID string, limit int, cursor *model.FollowCursor) ([]string, *model.FollowCursor, error)
	ListFollowingIDs(ctx context.Context, userID string, limit int, cursor *model.FollowCursor) ([]string, *model.FollowCursor, error)
}
