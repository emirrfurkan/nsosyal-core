package repository

import (
	"context"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// PostRepository abstracts NoSQL persistence for posts.
// Single-document ops use KV; list queries use SQL++ with named parameters.
type PostRepository interface {
	Create(ctx context.Context, post model.Post) (*model.Post, error)
	GetByID(ctx context.Context, id string) (*model.Post, error)
	GetByIDs(ctx context.Context, ids []string) ([]model.Post, error)
	Delete(ctx context.Context, id string) error
	ListByAuthor(ctx context.Context, authorID string, limit int, cursor *model.FollowCursor) ([]model.Post, *model.FollowCursor, error)
}

// CommentRepository abstracts NoSQL persistence for comments.
type CommentRepository interface {
	Create(ctx context.Context, comment model.Comment) (*model.Comment, error)
	GetByID(ctx context.Context, id string) (*model.Comment, error)
	ListByPost(ctx context.Context, postID string, limit int, cursor *model.FollowCursor) ([]model.Comment, *model.FollowCursor, error)
}
