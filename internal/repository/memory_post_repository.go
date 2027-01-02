package repository

import (
	"context"
	"sort"
	"sync"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// MemoryPostRepository is a thread-safe in-memory fake for PostRepository.
type MemoryPostRepository struct {
	mu    sync.RWMutex
	posts map[string]model.Post
}

func NewMemoryPostRepository() *MemoryPostRepository {
	return &MemoryPostRepository{posts: make(map[string]model.Post)}
}

func (r *MemoryPostRepository) Create(_ context.Context, post model.Post) (*model.Post, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.posts[post.ID]; exists {
		return nil, &model.ConflictError{Field: "post"}
	}
	cp := post
	r.posts[post.ID] = cp
	return &cp, nil
}

func (r *MemoryPostRepository) GetByID(_ context.Context, id string) (*model.Post, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.posts[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	cp := p
	return &cp, nil
}

func (r *MemoryPostRepository) GetByIDs(_ context.Context, ids []string) ([]model.Post, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]model.Post, 0, len(ids))
	for _, id := range ids {
		if p, ok := r.posts[id]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}

func (r *MemoryPostRepository) Delete(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.posts[id]; !ok {
		return model.ErrNotFound
	}
	delete(r.posts, id)
	return nil
}

func (r *MemoryPostRepository) ListByAuthor(_ context.Context, authorID string, limit int, cursor *model.FollowCursor) ([]model.Post, *model.FollowCursor, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var list []model.Post
	for _, p := range r.posts {
		if p.AuthorID != authorID {
			continue
		}
		if cursor != nil {
			if p.CreatedAt.After(cursor.CreatedAt) {
				continue
			}
			if p.CreatedAt.Equal(cursor.CreatedAt) && p.ID >= cursor.UserID {
				continue
			}
		}
		list = append(list, p)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].ID > list[j].ID
		}
		return list[i].CreatedAt.After(list[j].CreatedAt)
	})
	hasMore := len(list) > limit
	if hasMore {
		list = list[:limit]
	}
	if list == nil {
		list = []model.Post{}
	}
	var next *model.FollowCursor
	if hasMore && len(list) > 0 {
		last := list[len(list)-1]
		next = &model.FollowCursor{CreatedAt: last.CreatedAt, UserID: last.ID}
	}
	return list, next, nil
}

// MemoryCommentRepository is a thread-safe in-memory fake for CommentRepository.
type MemoryCommentRepository struct {
	mu       sync.RWMutex
	comments map[string]model.Comment
}

func NewMemoryCommentRepository() *MemoryCommentRepository {
	return &MemoryCommentRepository{comments: make(map[string]model.Comment)}
}

func (r *MemoryCommentRepository) Create(_ context.Context, comment model.Comment) (*model.Comment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.comments[comment.ID]; exists {
		return nil, &model.ConflictError{Field: "comment"}
	}
	cp := comment
	r.comments[comment.ID] = cp
	return &cp, nil
}

func (r *MemoryCommentRepository) GetByID(_ context.Context, id string) (*model.Comment, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.comments[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	cp := c
	return &cp, nil
}

func (r *MemoryCommentRepository) ListByPost(_ context.Context, postID string, limit int, cursor *model.FollowCursor) ([]model.Comment, *model.FollowCursor, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var list []model.Comment
	for _, c := range r.comments {
		if c.PostID != postID {
			continue
		}
		if cursor != nil {
			if c.CreatedAt.Before(cursor.CreatedAt) {
				continue
			}
			if c.CreatedAt.Equal(cursor.CreatedAt) && c.ID <= cursor.UserID {
				continue
			}
		}
		list = append(list, c)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].ID < list[j].ID
		}
		return list[i].CreatedAt.Before(list[j].CreatedAt)
	})
	hasMore := len(list) > limit
	if hasMore {
		list = list[:limit]
	}
	if list == nil {
		list = []model.Comment{}
	}
	var next *model.FollowCursor
	if hasMore && len(list) > 0 {
		last := list[len(list)-1]
		next = &model.FollowCursor{CreatedAt: last.CreatedAt, UserID: last.ID}
	}
	return list, next, nil
}
