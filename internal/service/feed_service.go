package service

import (
	"context"
	"log/slog"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/repository"
)

const (
	fanOutFollowerBatch = 500
	pullMaxAuthors      = 100
	pullPostsPerAuthor  = 20
	maxFeedRefillPasses = 5
)

// FeedStore abstracts per-user Redis ZSET feed operations.
type FeedStore interface {
	AddToFeeds(ctx context.Context, userIDs []string, postID string, scoreMs int64) error
	AddManyToFeed(ctx context.Context, userID string, items []model.FeedItem) error
	RemoveFromFeed(ctx context.Context, userID string, postIDs ...string) error
	Count(ctx context.Context, userID string) (int64, error)
	GetPage(ctx context.Context, userID string, limit int, cursor *model.FeedCursor) ([]model.FeedItem, *model.FeedCursor, error)
}

// FeedService coordinates fan-out on write, bulk post hydration, deleted-post filtering,
// and pull-on-read fallback when a user's Redis feed is empty.
type FeedService struct {
	feed    FeedStore
	follows repository.FollowRepository
	posts   repository.PostRepository
	likes   LikeStore
}

func NewFeedService(
	feed FeedStore,
	follows repository.FollowRepository,
	posts repository.PostRepository,
	likes LikeStore,
) *FeedService {
	return &FeedService{
		feed:    feed,
		follows: follows,
		posts:   posts,
		likes:   likes,
	}
}

// PublishPostCreated satisfies PostPublisher for synchronous fan-out in Faz 6.
func (s *FeedService) PublishPostCreated(ctx context.Context, post *model.Post) error {
	return s.FanOutPost(ctx, post.ID, post.AuthorID, post.CreatedAt.UTC().UnixMilli())
}

// FanOutPost pushes a post into the author's feed and all followers' feeds in paged batches.
func (s *FeedService) FanOutPost(ctx context.Context, postID, authorID string, scoreMs int64) error {
	if s.feed == nil {
		return nil
	}
	if err := s.feed.AddToFeeds(ctx, []string{authorID}, postID, scoreMs); err != nil {
		return err
	}

	var cursor *model.FollowCursor
	for {
		followerIDs, next, err := s.follows.ListFollowerIDs(ctx, authorID, fanOutFollowerBatch, cursor)
		if err != nil {
			return err
		}
		if len(followerIDs) > 0 {
			if err := s.feed.AddToFeeds(ctx, followerIDs, postID, scoreMs); err != nil {
				return err
			}
		}
		if next == nil {
			break
		}
		cursor = next
	}
	return nil
}

// GetFeed reads a cursor-paginated feed page from Redis ZSET, bulk-hydrates posts
// from Couchbase (filtering deleted posts), and falls back to pull-based rebuild if empty.
func (s *FeedService) GetFeed(ctx context.Context, userID string, limit int, cursorStr string) (*model.PostPage, error) {
	var cursor *model.FeedCursor
	if cursorStr != "" {
		c, err := model.DecodeFeedCursor(cursorStr)
		if err != nil {
			return nil, err
		}
		cursor = c
	}
	if limit <= 0 {
		limit = DefaultListLimit
	}
	limit = min(limit, MaxListLimit)

	// Pull fallback: if the user's feed is empty on the first page (new user or Redis flush),
	// rebuild from recent posts of followed accounts + self.
	if cursor == nil {
		cnt, err := s.feed.Count(ctx, userID)
		if err != nil {
			return nil, err
		}
		if cnt == 0 {
			if err := s.rebuildFeedPull(ctx, userID); err != nil {
				slog.WarnContext(ctx, "pull fallback feed rebuild failed", "user_id", userID, "err", err)
			}
		}
	}

	collected := make([]model.Post, 0, limit)
	var lastCursor *model.FeedCursor
	hasMore := false
	cur := cursor

	// Loop up to maxFeedRefillPasses so deleted posts in Redis don't produce under-filled pages.
	for pass := 0; pass < maxFeedRefillPasses && len(collected) < limit; pass++ {
		need := limit - len(collected)
		entries, nextCur, err := s.feed.GetPage(ctx, userID, need, cur)
		if err != nil {
			return nil, err
		}
		if len(entries) == 0 {
			hasMore = false
			break
		}

		ids := make([]string, len(entries))
		for i, e := range entries {
			ids[i] = e.PostID
		}

		// Bulk fetch from Couchbase (KV multi-get, zero N+1).
		docs, err := s.posts.GetByIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
		byID := make(map[string]model.Post, len(docs))
		for _, p := range docs {
			byID[p.ID] = p
		}

		var staleIDs []string
		for _, e := range entries {
			if p, ok := byID[e.PostID]; ok {
				collected = append(collected, p)
				lastCursor = &model.FeedCursor{ScoreMs: e.ScoreMs, PostID: e.PostID}
			} else {
				staleIDs = append(staleIDs, e.PostID)
			}
		}
		if len(staleIDs) > 0 {
			_ = s.feed.RemoveFromFeed(ctx, userID, staleIDs...)
		}

		if nextCur == nil {
			hasMore = false
			break
		}
		hasMore = true
		cur = nextCur
	}

	// Enrich likeCount and likedByMe in one pipelined Redis call.
	if s.likes != nil && len(collected) > 0 {
		ids := make([]string, len(collected))
		for i := range collected {
			ids[i] = collected[i].ID
		}
		if stats, err := s.likes.StatsMany(ctx, ids, userID); err == nil {
			for i := range collected {
				if st, ok := stats[collected[i].ID]; ok {
					collected[i].LikeCount = st.Count
					collected[i].LikedByMe = st.LikedByMe
				}
			}
		}
	}

	var nextStr *string
	if hasMore && lastCursor != nil {
		enc := lastCursor.Encode()
		nextStr = &enc
	}
	return &model.PostPage{Items: collected, NextCursor: nextStr}, nil
}

func (s *FeedService) rebuildFeedPull(ctx context.Context, userID string) error {
	authors := []string{userID}
	following, _, err := s.follows.ListFollowingIDs(ctx, userID, pullMaxAuthors, nil)
	if err != nil {
		return err
	}
	authors = append(authors, following...)

	var items []model.FeedItem
	for _, authorID := range authors {
		posts, _, err := s.posts.ListByAuthor(ctx, authorID, pullPostsPerAuthor, nil)
		if err != nil {
			slog.WarnContext(ctx, "pull rebuild: list author posts failed", "author_id", authorID, "err", err)
			continue
		}
		for _, p := range posts {
			items = append(items, model.FeedItem{
				PostID:  p.ID,
				ScoreMs: p.CreatedAt.UTC().UnixMilli(),
			})
		}
	}
	if len(items) == 0 {
		return nil
	}
	return s.feed.AddManyToFeed(ctx, userID, items)
}
