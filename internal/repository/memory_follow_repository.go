package repository

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

type followKey struct{ followerID, followeeID string }

// MemoryFollowRepository is a thread-safe in-memory fake for FollowRepository.
// It updates the paired MemoryUserRepository's counters atomically.
type MemoryFollowRepository struct {
	mu      sync.RWMutex
	users   *MemoryUserRepository
	follows map[followKey]model.Follow
	now     func() time.Time
}

func NewMemoryFollowRepository(users *MemoryUserRepository) *MemoryFollowRepository {
	return &MemoryFollowRepository{
		users:   users,
		follows: make(map[followKey]model.Follow),
		now:     time.Now,
	}
}

func (r *MemoryFollowRepository) Follow(_ context.Context, followerID, followeeID string) (*model.Follow, error) {
	if followerID == followeeID {
		return nil, model.ErrSelfFollow
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.users.mu.Lock()
	defer r.users.mu.Unlock()

	follower, ok1 := r.users.users[followerID]
	followee, ok2 := r.users.users[followeeID]
	if !ok1 || !ok2 {
		return nil, model.ErrNotFound
	}
	key := followKey{followerID, followeeID}
	if _, exists := r.follows[key]; exists {
		return nil, model.ErrAlreadyFollowing
	}

	f := model.Follow{FollowerID: followerID, FolloweeID: followeeID, CreatedAt: r.now().UTC()}
	r.follows[key] = f
	follower.FollowingCount++
	followee.FollowerCount++
	r.users.users[followerID] = follower
	r.users.users[followeeID] = followee
	return &f, nil
}

func (r *MemoryFollowRepository) Unfollow(_ context.Context, followerID, followeeID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.users.mu.Lock()
	defer r.users.mu.Unlock()

	key := followKey{followerID, followeeID}
	if _, exists := r.follows[key]; !exists {
		return model.ErrNotFound
	}
	delete(r.follows, key)
	if follower, ok := r.users.users[followerID]; ok && follower.FollowingCount > 0 {
		follower.FollowingCount--
		r.users.users[followerID] = follower
	}
	if followee, ok := r.users.users[followeeID]; ok && followee.FollowerCount > 0 {
		followee.FollowerCount--
		r.users.users[followeeID] = followee
	}
	return nil
}

func (r *MemoryFollowRepository) ListFollowers(_ context.Context, userID string, limit int, cursor *model.FollowCursor) ([]model.User, *model.FollowCursor, error) {
	return r.listUsers(true, userID, limit, cursor)
}

func (r *MemoryFollowRepository) ListFollowing(_ context.Context, userID string, limit int, cursor *model.FollowCursor) ([]model.User, *model.FollowCursor, error) {
	return r.listUsers(false, userID, limit, cursor)
}

func (r *MemoryFollowRepository) ListFollowerIDs(_ context.Context, userID string, limit int, cursor *model.FollowCursor) ([]string, *model.FollowCursor, error) {
	users, next, err := r.listUsers(true, userID, limit, cursor)
	if err != nil {
		return nil, nil, err
	}
	ids := make([]string, len(users))
	for i, u := range users {
		ids[i] = u.ID
	}
	return ids, next, nil
}

func (r *MemoryFollowRepository) ListFollowingIDs(_ context.Context, userID string, limit int, cursor *model.FollowCursor) ([]string, *model.FollowCursor, error) {
	users, next, err := r.listUsers(false, userID, limit, cursor)
	if err != nil {
		return nil, nil, err
	}
	ids := make([]string, len(users))
	for i, u := range users {
		ids[i] = u.ID
	}
	return ids, next, nil
}

func (r *MemoryFollowRepository) listUsers(followers bool, userID string, limit int, cursor *model.FollowCursor) ([]model.User, *model.FollowCursor, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	r.users.mu.RLock()
	defer r.users.mu.RUnlock()

	type entry struct {
		u         model.User
		createdAt time.Time
	}
	var entries []entry
	for _, f := range r.follows {
		var otherID string
		if followers {
			if f.FolloweeID != userID {
				continue
			}
			otherID = f.FollowerID
		} else {
			if f.FollowerID != userID {
				continue
			}
			otherID = f.FolloweeID
		}
		u, ok := r.users.users[otherID]
		if !ok {
			continue
		}
		if cursor != nil {
			// Keep rows strictly before (cursor.CreatedAt, cursor.UserID) in DESC order.
			if f.CreatedAt.After(cursor.CreatedAt) {
				continue
			}
			if f.CreatedAt.Equal(cursor.CreatedAt) && u.ID >= cursor.UserID {
				continue
			}
		}
		entries = append(entries, entry{u: u, createdAt: f.CreatedAt})
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].createdAt.Equal(entries[j].createdAt) {
			return entries[i].u.ID > entries[j].u.ID
		}
		return entries[i].createdAt.After(entries[j].createdAt)
	})

	hasMore := len(entries) > limit
	if hasMore {
		entries = entries[:limit]
	}
	out := make([]model.User, len(entries))
	for i, e := range entries {
		out[i] = e.u
	}
	var next *model.FollowCursor
	if hasMore && len(entries) > 0 {
		last := entries[len(entries)-1]
		next = &model.FollowCursor{CreatedAt: last.createdAt, UserID: last.u.ID}
	}
	return out, next, nil
}
