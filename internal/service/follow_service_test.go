package service

import (
	"context"
	"errors"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/repository"
)

func TestFollowLifecycleAndCursorPagination(t *testing.T) {
	ctx := context.Background()
	userRepo := repository.NewMemoryUserRepository()
	followRepo := repository.NewMemoryFollowRepository(userRepo)
	userSvc := NewUserService(userRepo, bcrypt.MinCost)
	followSvc := NewFollowService(followRepo, userRepo)

	target, _ := userSvc.Create(ctx, model.CreateUserInput{Username: "target", Email: "t@x.com", Password: "password123"})
	var followers []*model.User
	for _, name := range []string{"u_1", "u_2", "u_3", "u_4", "u_5"} {
		u, err := userSvc.Create(ctx, model.CreateUserInput{Username: name, Email: name + "@x.com", Password: "password123"})
		if err != nil {
			t.Fatal(err)
		}
		followers = append(followers, u)
	}

	// Self-follow -> ErrSelfFollow (400)
	if _, err := followSvc.Follow(ctx, target.ID, target.ID); !errors.Is(err, model.ErrSelfFollow) {
		t.Fatalf("want ErrSelfFollow, got %v", err)
	}

	// Follow target from 5 users
	for _, u := range followers {
		if _, err := followSvc.Follow(ctx, u.ID, target.ID); err != nil {
			t.Fatalf("follow %s: %v", u.Username, err)
		}
	}

	// Duplicate follow -> ErrAlreadyFollowing (409)
	if _, err := followSvc.Follow(ctx, followers[0].ID, target.ID); !errors.Is(err, model.ErrAlreadyFollowing) {
		t.Fatalf("want ErrAlreadyFollowing, got %v", err)
	}

	// Counters updated atomically
	gotTarget, _ := userSvc.Get(ctx, target.ID)
	gotF0, _ := userSvc.Get(ctx, followers[0].ID)
	if gotTarget.FollowerCount != 5 || gotF0.FollowingCount != 1 {
		t.Fatalf("counters mismatch: target.followers=%d f0.following=%d", gotTarget.FollowerCount, gotF0.FollowingCount)
	}

	// Paginate followers with limit=2 across all pages: no duplicates, all 5 seen
	seen := map[string]bool{}
	cursor := ""
	pages := 0
	for {
		page, err := followSvc.ListFollowers(ctx, target.ID, 2, cursor)
		if err != nil {
			t.Fatal(err)
		}
		pages++
		for _, u := range page.Items {
			if seen[u.ID] {
				t.Fatalf("duplicate user in cursor pagination: %s", u.ID)
			}
			seen[u.ID] = true
		}
		if page.NextCursor == nil {
			break
		}
		cursor = *page.NextCursor
	}
	if len(seen) != 5 || pages != 3 {
		t.Fatalf("expected 5 unique followers over 3 pages, got %d over %d", len(seen), pages)
	}

	// Invalid cursor -> ErrInvalidCursor
	if _, err := followSvc.ListFollowers(ctx, target.ID, 10, "not-valid-base64!!!"); !errors.Is(err, model.ErrInvalidCursor) {
		t.Fatalf("want ErrInvalidCursor, got %v", err)
	}

	// Unfollow decrements counters; second unfollow -> ErrNotFound
	if err := followSvc.Unfollow(ctx, followers[0].ID, target.ID); err != nil {
		t.Fatal(err)
	}
	if err := followSvc.Unfollow(ctx, followers[0].ID, target.ID); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("want ErrNotFound on second unfollow, got %v", err)
	}
	gotTarget, _ = userSvc.Get(ctx, target.ID)
	gotF0, _ = userSvc.Get(ctx, followers[0].ID)
	if gotTarget.FollowerCount != 4 || gotF0.FollowingCount != 0 {
		t.Fatalf("counters after unfollow: target.followers=%d f0.following=%d", gotTarget.FollowerCount, gotF0.FollowingCount)
	}
}
