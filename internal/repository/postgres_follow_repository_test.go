package repository

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// TestPostgresFollowRepository verifies transactions, counters, cursor pagination,
// and 50-goroutine concurrent follow safety against real PostgreSQL.
func TestPostgresFollowRepository(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := NewPostgresPool(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, "TRUNCATE follows, refresh_tokens, users CASCADE"); err != nil {
		t.Fatal(err)
	}

	userRepo := NewPostgresUserRepository(pool)
	followRepo := NewPostgresFollowRepository(pool)

	target, err := userRepo.Create(ctx, model.CreateUserInput{Username: "target", Email: "target@x.com", PasswordHash: "h"})
	if err != nil {
		t.Fatal(err)
	}
	u1, err := userRepo.Create(ctx, model.CreateUserInput{Username: "follower1", Email: "f1@x.com", PasswordHash: "h"})
	if err != nil {
		t.Fatal(err)
	}

	// Self-follow rejected by CHECK constraint
	if _, err := followRepo.Follow(ctx, target.ID, target.ID); !errors.Is(err, model.ErrSelfFollow) {
		t.Fatalf("want ErrSelfFollow, got %v", err)
	}

	// 50 concurrent goroutines performing the exact same follow:
	// exactly 1 succeeds, 49 get ErrAlreadyFollowing, 0 unexpected errors.
	const workers = 50
	var okCount, dupCount, otherCount atomic.Int32
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := followRepo.Follow(ctx, u1.ID, target.ID)
			switch {
			case err == nil:
				okCount.Add(1)
			case errors.Is(err, model.ErrAlreadyFollowing):
				dupCount.Add(1)
			default:
				otherCount.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if okCount.Load() != 1 || dupCount.Load() != workers-1 || otherCount.Load() != 0 {
		t.Fatalf("50-goroutine follow: ok=%d dup=%d other=%d", okCount.Load(), dupCount.Load(), otherCount.Load())
	}

	// Verify counters incremented exactly once
	gotTarget, _ := userRepo.GetByID(ctx, target.ID)
	gotU1, _ := userRepo.GetByID(ctx, u1.ID)
	if gotTarget.FollowerCount != 1 || gotU1.FollowingCount != 1 {
		t.Fatalf("counters after concurrent follow: target=%d u1=%d", gotTarget.FollowerCount, gotU1.FollowingCount)
	}

	// Add 4 more followers and verify cursor pagination returns all 5 without duplicates
	for i := 2; i <= 5; i++ {
		u, err := userRepo.Create(ctx, model.CreateUserInput{
			Username:     fmt.Sprintf("follower%d", i),
			Email:        fmt.Sprintf("f%d@x.com", i),
			PasswordHash: "h",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := followRepo.Follow(ctx, u.ID, target.ID); err != nil {
			t.Fatal(err)
		}
	}

	seen := map[string]bool{}
	var cursor *model.FollowCursor
	for {
		items, next, err := followRepo.ListFollowers(ctx, target.ID, 2, cursor)
		if err != nil {
			t.Fatal(err)
		}
		for _, u := range items {
			if seen[u.ID] {
				t.Fatalf("duplicate follower in cursor pagination: %s", u.ID)
			}
			seen[u.ID] = true
		}
		if next == nil {
			break
		}
		cursor = next
	}
	if len(seen) != 5 {
		t.Fatalf("expected 5 followers via cursor pagination, got %d", len(seen))
	}

	// Unfollow decrements counters atomically
	if err := followRepo.Unfollow(ctx, u1.ID, target.ID); err != nil {
		t.Fatal(err)
	}
	gotTarget, _ = userRepo.GetByID(ctx, target.ID)
	gotU1, _ = userRepo.GetByID(ctx, u1.ID)
	if gotTarget.FollowerCount != 4 || gotU1.FollowingCount != 0 {
		t.Fatalf("counters after unfollow: target=%d u1=%d", gotTarget.FollowerCount, gotU1.FollowingCount)
	}
}
