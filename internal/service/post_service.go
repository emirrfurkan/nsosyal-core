package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/repository"
)

// PostService manages post and comment creation, ownership checks, and cursor listing.
type PostService struct {
	posts    repository.PostRepository
	comments repository.CommentRepository
	users    repository.UserRepository
	now      func() time.Time
}

func NewPostService(
	posts repository.PostRepository,
	comments repository.CommentRepository,
	users repository.UserRepository,
) *PostService {
	return &PostService{
		posts:    posts,
		comments: comments,
		users:    users,
		now:      time.Now,
	}
}

func (s *PostService) WithClock(now func() time.Time) *PostService {
	s.now = now
	return s
}

func (s *PostService) CreatePost(ctx context.Context, in model.CreatePostInput) (*model.Post, error) {
	text := strings.TrimSpace(in.Text)
	if text == "" {
		return nil, &model.ValidationError{Field: "text", Message: "text is required"}
	}
	if utf8.RuneCountInString(text) > model.MaxPostLength {
		return nil, &model.ValidationError{Field: "text", Message: "must be at most 280 characters"}
	}
	p := model.Post{
		ID:        uuid.NewString(),
		AuthorID:  in.AuthorID,
		Text:      text,
		Hashtags:  model.ExtractHashtags(text),
		CreatedAt: s.now().UTC().Truncate(time.Microsecond),
	}
	return s.posts.Create(ctx, p)
}

func (s *PostService) GetPost(ctx context.Context, id string) (*model.Post, error) {
	if !isUUID(id) {
		return nil, model.ErrNotFound
	}
	return s.posts.GetByID(ctx, id)
}

func (s *PostService) DeletePost(ctx context.Context, actor *model.AuthClaims, id string) error {
	if actor == nil {
		return model.ErrUnauthorized
	}
	if !isUUID(id) {
		return model.ErrNotFound
	}
	p, err := s.posts.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if actor.Role != model.RoleAdmin && actor.UserID != p.AuthorID {
		return model.ErrForbidden
	}
	return s.posts.Delete(ctx, id)
}

func (s *PostService) ListUserPosts(ctx context.Context, userID string, limit int, cursorStr string) (*model.PostPage, error) {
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

	if _, err := s.users.GetByID(ctx, userID); err != nil {
		return nil, err
	}

	items, next, err := s.posts.ListByAuthor(ctx, userID, limit, cursor)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []model.Post{}
	}
	var nextStr *string
	if next != nil {
		enc := next.Encode()
		nextStr = &enc
	}
	return &model.PostPage{Items: items, NextCursor: nextStr}, nil
}

func (s *PostService) CreateComment(ctx context.Context, in model.CreateCommentInput) (*model.Comment, error) {
	if !isUUID(in.PostID) {
		return nil, model.ErrNotFound
	}
	text := strings.TrimSpace(in.Text)
	if text == "" {
		return nil, &model.ValidationError{Field: "text", Message: "text is required"}
	}
	if utf8.RuneCountInString(text) > model.MaxCommentLength {
		return nil, &model.ValidationError{Field: "text", Message: "must be at most 500 characters"}
	}

	// Verify target post exists before inserting comment.
	if _, err := s.posts.GetByID(ctx, in.PostID); err != nil {
		return nil, err
	}

	var parentID *string
	if in.ParentID != nil && strings.TrimSpace(*in.ParentID) != "" {
		pid := strings.TrimSpace(*in.ParentID)
		if !isUUID(pid) {
			return nil, &model.ValidationError{Field: "parentId", Message: "must be a valid UUID"}
		}
		parent, err := s.comments.GetByID(ctx, pid)
		if err != nil {
			return nil, err
		}
		if parent.PostID != in.PostID {
			return nil, &model.ValidationError{Field: "parentId", Message: "parent comment belongs to a different post"}
		}
		parentID = &pid
	}

	cm := model.Comment{
		ID:        uuid.NewString(),
		PostID:    in.PostID,
		AuthorID:  in.AuthorID,
		ParentID:  parentID,
		Text:      text,
		CreatedAt: s.now().UTC().Truncate(time.Microsecond),
	}
	return s.comments.Create(ctx, cm)
}

func (s *PostService) ListPostComments(ctx context.Context, postID string, limit int, cursorStr string) (*model.CommentPage, error) {
	if !isUUID(postID) {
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

	if _, err := s.posts.GetByID(ctx, postID); err != nil {
		return nil, err
	}

	items, next, err := s.comments.ListByPost(ctx, postID, limit, cursor)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []model.Comment{}
	}
	var nextStr *string
	if next != nil {
		enc := next.Encode()
		nextStr = &enc
	}
	return &model.CommentPage{Items: items, NextCursor: nextStr}, nil
}
