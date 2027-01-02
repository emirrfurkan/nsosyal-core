package service

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/repository"
	"github.com/emirrfurkan/nsosyal-core/internal/repository/redisstore"
)

// LikeStore abstracts Redis Set operations for post likes.
type LikeStore interface {
	Like(ctx context.Context, postID, userID string) (int64, error)
	Unlike(ctx context.Context, postID, userID string) error
	Stats(ctx context.Context, postID, viewerID string) (redisstore.LikeStats, error)
	StatsMany(ctx context.Context, postIDs []string, viewerID string) (map[string]redisstore.LikeStats, error)
	Delete(ctx context.Context, postID string) error
}

// PostPublisher notifies downstream consumers (synchronous fan-out in Faz 6,
// Redis Streams producer in Faz 7) whenever a post is created.
type PostPublisher interface {
	PublishPostCreated(ctx context.Context, post *model.Post) error
}

// PostService manages post and comment creation, ownership checks, caching, likes, and cursor listing.
type PostService struct {
	posts     repository.PostRepository
	comments  repository.CommentRepository
	users     repository.UserRepository
	cache     *redisstore.Cache
	likes     LikeStore
	publisher PostPublisher
	now       func() time.Time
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

func (s *PostService) WithCache(cache *redisstore.Cache) *PostService {
	s.cache = cache
	return s
}

func (s *PostService) WithLikes(likes LikeStore) *PostService {
	s.likes = likes
	return s
}

func (s *PostService) WithPublisher(pub PostPublisher) *PostService {
	s.publisher = pub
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
	created, err := s.posts.Create(ctx, p)
	if err != nil {
		return nil, err
	}
	if s.publisher != nil {
		if pubErr := s.publisher.PublishPostCreated(ctx, created); pubErr != nil {
			slog.WarnContext(ctx, "post created publish failed", "post_id", created.ID, "err", pubErr)
		}
	}
	return created, nil
}

func (s *PostService) getBasePost(ctx context.Context, id string) (*model.Post, error) {
	if !isUUID(id) {
		return nil, model.ErrNotFound
	}
	return redisstore.GetOrLoad(ctx, s.cache, redisstore.PostCacheKey(id), func(ctx context.Context) (*model.Post, error) {
		return s.posts.GetByID(ctx, id)
	})
}

func (s *PostService) GetPost(ctx context.Context, id string, viewerID ...string) (*model.Post, error) {
	p, err := s.getBasePost(ctx, id)
	if err != nil {
		return nil, err
	}
	if s.likes != nil {
		vid := ""
		if len(viewerID) > 0 {
			vid = viewerID[0]
		}
		st, lErr := s.likes.Stats(ctx, id, vid)
		if lErr != nil {
			slog.WarnContext(ctx, "like stats lookup failed", "post_id", id, "err", lErr)
		} else {
			p.LikeCount = st.Count
			p.LikedByMe = st.LikedByMe
		}
	}
	return p, nil
}

func (s *PostService) DeletePost(ctx context.Context, actor *model.AuthClaims, id string) error {
	if actor == nil {
		return model.ErrUnauthorized
	}
	p, err := s.getBasePost(ctx, id)
	if err != nil {
		return err
	}
	if actor.Role != model.RoleAdmin && actor.UserID != p.AuthorID {
		return model.ErrForbidden
	}
	if err := s.posts.Delete(ctx, id); err != nil {
		return err
	}
	s.cache.Delete(ctx, redisstore.PostCacheKey(id))
	if s.likes != nil {
		_ = s.likes.Delete(ctx, id)
	}
	return nil
}

func (s *PostService) LikePost(ctx context.Context, postID, userID string) (int64, error) {
	if _, err := s.getBasePost(ctx, postID); err != nil {
		return 0, err
	}
	if s.likes == nil {
		return 0, nil
	}
	return s.likes.Like(ctx, postID, userID)
}

func (s *PostService) UnlikePost(ctx context.Context, postID, userID string) error {
	if _, err := s.getBasePost(ctx, postID); err != nil {
		return err
	}
	if s.likes == nil {
		return nil
	}
	return s.likes.Unlike(ctx, postID, userID)
}

func (s *PostService) ListUserPosts(ctx context.Context, userID string, limit int, cursorStr string, viewerID ...string) (*model.PostPage, error) {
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
	if s.likes != nil && len(items) > 0 {
		vid := ""
		if len(viewerID) > 0 {
			vid = viewerID[0]
		}
		ids := make([]string, len(items))
		for i := range items {
			ids[i] = items[i].ID
		}
		if stats, lErr := s.likes.StatsMany(ctx, ids, vid); lErr == nil {
			for i := range items {
				if st, ok := stats[items[i].ID]; ok {
					items[i].LikeCount = st.Count
					items[i].LikedByMe = st.LikedByMe
				}
			}
		}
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

	if _, err := s.getBasePost(ctx, in.PostID); err != nil {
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

	if _, err := s.getBasePost(ctx, postID); err != nil {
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
