package repository

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// MemoryUserRepository is a thread-safe in-memory UserRepository.
// It is used as a fake in unit tests and mirrors the Postgres semantics
// (unique username/email, ErrNotFound, newest-first listing).
type MemoryUserRepository struct {
	mu    sync.RWMutex
	users map[string]model.User
	now   func() time.Time
}

func NewMemoryUserRepository() *MemoryUserRepository {
	return &MemoryUserRepository{users: make(map[string]model.User), now: time.Now}
}

func (r *MemoryUserRepository) conflict(id, username, email string) error {
	for _, u := range r.users {
		if u.ID == id {
			continue
		}
		if u.Username == username {
			return &model.ConflictError{Field: "username"}
		}
		if u.Email == email {
			return &model.ConflictError{Field: "email"}
		}
	}
	return nil
}

func (r *MemoryUserRepository) Create(_ context.Context, in model.CreateUserInput) (*model.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.conflict("", in.Username, in.Email); err != nil {
		return nil, err
	}
	role := in.Role
	if role == "" {
		role = model.RoleUser
	}
	u := model.User{
		ID:           uuid.NewString(),
		Username:     in.Username,
		Email:        in.Email,
		PasswordHash: in.PasswordHash,
		Role:         role,
		CreatedAt:    r.now().UTC(),
	}
	r.users[u.ID] = u
	return &u, nil
}

func (r *MemoryUserRepository) GetByID(_ context.Context, id string) (*model.User, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	u, ok := r.users[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return &u, nil
}

func (r *MemoryUserRepository) GetByEmail(_ context.Context, email string) (*model.User, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, u := range r.users {
		if u.Email == email {
			cp := u
			return &cp, nil
		}
	}
	return nil, model.ErrNotFound
}

func (r *MemoryUserRepository) GetByUsername(_ context.Context, username string) (*model.User, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, u := range r.users {
		if u.Username == username {
			cp := u
			return &cp, nil
		}
	}
	return nil, model.ErrNotFound
}

func (r *MemoryUserRepository) List(_ context.Context, limit, offset int) ([]model.User, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	all := make([]model.User, 0, len(r.users))
	for _, u := range r.users {
		all = append(all, u)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].CreatedAt.Equal(all[j].CreatedAt) {
			return all[i].ID > all[j].ID
		}
		return all[i].CreatedAt.After(all[j].CreatedAt)
	})
	if offset >= len(all) {
		return []model.User{}, nil
	}
	end := min(offset+limit, len(all))
	return all[offset:end], nil
}

func (r *MemoryUserRepository) Update(_ context.Context, id string, in model.UpdateUserInput) (*model.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u, ok := r.users[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	if in.Username != nil {
		u.Username = *in.Username
	}
	if in.Email != nil {
		u.Email = *in.Email
	}
	if err := r.conflict(id, u.Username, u.Email); err != nil {
		return nil, err
	}
	r.users[id] = u
	return &u, nil
}

func (r *MemoryUserRepository) Delete(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.users[id]; !ok {
		return model.ErrNotFound
	}
	delete(r.users, id)
	return nil
}
