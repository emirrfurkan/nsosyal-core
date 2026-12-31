package repository

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// MemoryRefreshTokenRepository is a thread-safe in-memory fake for RefreshTokenRepository.
type MemoryRefreshTokenRepository struct {
	mu     sync.RWMutex
	byID   map[string]model.RefreshToken
	byHash map[string]string
	now    func() time.Time
}

func NewMemoryRefreshTokenRepository() *MemoryRefreshTokenRepository {
	return &MemoryRefreshTokenRepository{
		byID:   make(map[string]model.RefreshToken),
		byHash: make(map[string]string),
		now:    time.Now,
	}
}

func (r *MemoryRefreshTokenRepository) Create(_ context.Context, rt model.RefreshToken) (*model.RefreshToken, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.byHash[rt.TokenHash]; exists {
		return nil, &model.ConflictError{Field: "token_hash"}
	}
	rt.ID = uuid.NewString()
	rt.CreatedAt = r.now().UTC()
	r.byID[rt.ID] = rt
	r.byHash[rt.TokenHash] = rt.ID
	cp := rt
	return &cp, nil
}

func (r *MemoryRefreshTokenRepository) GetByHash(_ context.Context, tokenHash string) (*model.RefreshToken, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	id, ok := r.byHash[tokenHash]
	if !ok {
		return nil, model.ErrNotFound
	}
	rt := r.byID[id]
	return &rt, nil
}

func (r *MemoryRefreshTokenRepository) Rotate(_ context.Context, oldID string, next model.RefreshToken, at time.Time) (*model.RefreshToken, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	old, ok := r.byID[oldID]
	if !ok || old.RevokedAt != nil {
		return nil, model.ErrTokenReused
	}
	ts := at.UTC()
	old.RevokedAt = &ts
	r.byID[oldID] = old

	next.ID = uuid.NewString()
	next.CreatedAt = r.now().UTC()
	r.byID[next.ID] = next
	r.byHash[next.TokenHash] = next.ID
	cp := next
	return &cp, nil
}

func (r *MemoryRefreshTokenRepository) Revoke(_ context.Context, id string, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	rt, ok := r.byID[id]
	if !ok {
		return nil
	}
	if rt.RevokedAt == nil {
		ts := at.UTC()
		rt.RevokedAt = &ts
		r.byID[id] = rt
	}
	return nil
}

func (r *MemoryRefreshTokenRepository) RevokeAllForUser(_ context.Context, userID string, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	ts := at.UTC()
	for id, rt := range r.byID {
		if rt.UserID == userID && rt.RevokedAt == nil {
			rt.RevokedAt = &ts
			r.byID[id] = rt
		}
	}
	return nil
}
