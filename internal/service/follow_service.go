package service

import (
	"context"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/repository"
	"github.com/emirrfurkan/nsosyal-core/internal/repository/redisstore"
)

// FollowService enforces follow business rules and cursor pagination bounds.
type FollowService struct {
	follows repository.FollowRepository
	users   repository.UserRepository
	cache   *redisstore.Cache
}

func NewFollowService(follows repository.FollowRepository, users repository.UserRepository) *FollowService {
	return &FollowService{follows: follows, users: users}
}

// WithCache attaches a Redis cache so follower/following counter changes invalidate profiles.
func (s *FollowService) WithCache(cache *redisstore.Cache) *FollowService {
	s.cache = cache
	return s
}

func (s *FollowService) Follow(ctx context.Context, followerID, followeeID string) (*model.Follow, error) {
	if !isUUID(followeeID) {
		return nil, model.ErrNotFound
	}
	if followerID == followeeID {
		return nil, model.ErrSelfFollow
	}
	f, err := s.follows.Follow(ctx, followerID, followeeID)
	if err != nil {
		return nil, err
	}
	s.cache.Delete(ctx, redisstore.UserCacheKey(followerID), redisstore.UserCacheKey(followeeID))
	return f, nil
}

func (s *FollowService) Unfollow(ctx context.Context, followerID, followeeID string) error {
	if !isUUID(followeeID) {
		return model.ErrNotFound
	}
	if followerID == followeeID {
		return model.ErrSelfFollow
	}
	if err := s.follows.Unfollow(ctx, followerID, followeeID); err != nil {
		return err
	}
	s.cache.Delete(ctx, redisstore.UserCacheKey(followerID), redisstore.UserCacheKey(followeeID))
	return nil
}

func (s *FollowService) ListFollowers(ctx context.Context, userID string, limit int, cursorStr string) (*model.FollowPage, error) {
	return s.list(ctx, true, userID, limit, cursorStr)
}

func (s *FollowService) ListFollowing(ctx context.Context, userID string, limit int, cursorStr string) (*model.FollowPage, error) {
	return s.list(ctx, false, userID, limit, cursorStr)
}

func (s *FollowService) list(ctx context.Context, followers bool, userID string, limit int, cursorStr string) (*model.FollowPage, error) {
	if !isUUID(userID) {
		return nil, model.ErrNotFound
	}
	var cursor *model.FollowCursor
	if cursorStr != "" {
		c, err := model.DecodeFollowCursor(cursorStr)
		if err != nil {
			return nil, err
		}
		cursor = c
	}
	if limit <= 0 {
		limit = DefaultListLimit
	}
	limit = min(limit, MaxListLimit)

	// Ensure the target user exists so unknown users return 404 instead of an empty list.
	if _, err := s.users.GetByID(ctx, userID); err != nil {
		return nil, err
	}

	var (
		items []model.User
		next  *model.FollowCursor
		err   error
	)
	if followers {
		items, next, err = s.follows.ListFollowers(ctx, userID, limit, cursor)
	} else {
		items, next, err = s.follows.ListFollowing(ctx, userID, limit, cursor)
	}
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []model.User{}
	}
	var nextStr *string
	if next != nil {
		enc := next.Encode()
		nextStr = &enc
	}
	return &model.FollowPage{Items: items, NextCursor: nextStr}, nil
}
