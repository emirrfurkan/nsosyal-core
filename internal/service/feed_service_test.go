package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/repository"
	"github.com/emirrfurkan/nsosyal-core/internal/repository/redisstore"
)

func TestFeedFanOutPaginationDeletedFilterAndPullFallback(t *testing.T) {
	ctx := context.Background()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	rc := redisstore.NewFromClient(rdb)

	userRepo := repository.NewMemoryUserRepository()
	followRepo := repository.NewMemoryFollowRepository(userRepo)
	postRepo := repository.NewMemoryPostRepository()
	commentRepo := repository.NewMemoryCommentRepository()
	feedRepo := redisstore.NewFeedRepository(rc)
	likeRepo := redisstore.NewLikeRepository(rc)

	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	userSvc := NewUserService(userRepo, bcrypt.MinCost)
	followSvc := NewFollowService(followRepo, userRepo)
	feedSvc := NewFeedService(feedRepo, followRepo, postRepo, likeRepo)
	postSvc := NewPostService(postRepo, commentRepo, userRepo).
		WithLikes(likeRepo).
		WithPublisher(feedSvc).
		WithClock(func() time.Time {
			now = now.Add(time.Second)
			return now
		})

	author, _ := userSvc.Create(ctx, model.CreateUserInput{Username: "author", Email: "a@x.com", Password: "password123"})
	follower, _ := userSvc.Create(ctx, model.CreateUserInput{Username: "follower", Email: "f@x.com", Password: "password123"})
	if _, err := followSvc.Follow(ctx, follower.ID, author.ID); err != nil {
		t.Fatal(err)
	}

	// Create 5 posts -> fan-out populates both author's and follower's feeds
	var posts []*model.Post
	for range 5 {
		p, err := postSvc.CreatePost(ctx, model.CreatePostInput{AuthorID: author.ID, Text: "post #feed"})
		if err != nil {
			t.Fatal(err)
		}
		posts = append(posts, p)
	}
	_, _ = postSvc.LikePost(ctx, posts[4].ID, follower.ID)

	// Delete post[3] in DB (leaves stale ID in Redis ZSET -> must be filtered & pruned!)
	if err := postSvc.DeletePost(ctx, &model.AuthClaims{UserID: author.ID, Role: model.RoleUser}, posts[3].ID); err != nil {
		t.Fatal(err)
	}

	// Paginate follower's feed (limit=2) while a brand-new post arrives after page 1
	seen := map[string]bool{}
	cursor := ""
	pageIdx := 0
	for {
		page, err := feedSvc.GetFeed(ctx, follower.ID, 2, cursor)
		if err != nil {
			t.Fatal(err)
		}
		pageIdx++
		if pageIdx == 1 {
			if len(page.Items) != 2 || page.Items[0].ID != posts[4].ID || page.Items[0].LikeCount != 1 || !page.Items[0].LikedByMe {
				t.Fatalf("page1 unexpected: %+v", page.Items)
			}
			// New post arrives mid-pagination -> must NOT duplicate or skip older items!
			_, _ = postSvc.CreatePost(ctx, model.CreatePostInput{AuthorID: author.ID, Text: "breaking #new"})
		}
		for _, p := range page.Items {
			if p.ID == posts[3].ID {
				t.Fatal("deleted post must be filtered out of feed")
			}
			if seen[p.ID] {
				t.Fatalf("duplicate post %s across pages", p.ID)
			}
			seen[p.ID] = true
		}
		if page.NextCursor == nil {
			break
		}
		cursor = *page.NextCursor
	}
	if len(seen) != 4 {
		t.Fatalf("expected 4 surviving posts, got %d", len(seen))
	}

	// Simulate Redis data loss (FlushAll) -> pull fallback rebuilds feed from followed accounts!
	mr.FlushAll()
	rebuilt, err := feedSvc.GetFeed(ctx, follower.ID, 20, "")
	if err != nil {
		t.Fatal(err)
	}
	// 4 surviving + 1 breaking post = 5 posts
	if len(rebuilt.Items) != 5 || rebuilt.NextCursor != nil {
		t.Fatalf("expected 5 posts after pull fallback, got %d cursor=%v", len(rebuilt.Items), rebuilt.NextCursor)
	}

	// Invalid cursor -> ErrInvalidCursor
	if _, err := feedSvc.GetFeed(ctx, follower.ID, 10, "invalid!!!"); !errors.Is(err, model.ErrInvalidCursor) {
		t.Fatalf("want ErrInvalidCursor, got %v", err)
	}
}
