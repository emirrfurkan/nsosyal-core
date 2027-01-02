package redisstore

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

func TestFeedZSETTrimAndTieBreakCursor(t *testing.T) {
	ctx := context.Background()
	client, _ := newTestClient(t)
	feed := NewFeedRepository(client, 10) // small cap to test ZREMRANGEBYRANK trim

	// 1. Insert 15 items -> only newest 10 remain
	for i := 1; i <= 15; i++ {
		if err := feed.AddToFeeds(ctx, []string{"u1"}, uuid.NewString(), int64(1000+i)); err != nil {
			t.Fatal(err)
		}
	}
	cnt, err := feed.Count(ctx, "u1")
	if err != nil || cnt != 10 {
		t.Fatalf("expected feed trimmed to 10, got %d err=%v", cnt, err)
	}

	// 2. Exact same-millisecond tie-breaking: 5 posts with identical score=5000 + 2 older posts
	u2 := "u2"
	sameScoreIDs := make([]string, 5)
	for i := range 5 {
		sameScoreIDs[i] = fmt.Sprintf("00000000-0000-4000-8000-00000000000%d", i+1)
		if err := feed.AddToFeeds(ctx, []string{u2}, sameScoreIDs[i], 5000); err != nil {
			t.Fatal(err)
		}
	}
	older1 := "00000000-0000-4000-8000-000000000010"
	older2 := "00000000-0000-4000-8000-000000000011"
	_ = feed.AddToFeeds(ctx, []string{u2}, older1, 4000)
	_ = feed.AddToFeeds(ctx, []string{u2}, older2, 3000)

	// Paginate with limit=2 across all 7 items; mid-pagination insert a brand-new post at score=9000!
	seen := map[string]bool{}
	var cursor *model.FeedCursor
	pageNum := 0
	for {
		items, next, err := feed.GetPage(ctx, u2, 2, cursor)
		if err != nil {
			t.Fatal(err)
		}
		pageNum++
		for _, it := range items {
			if seen[it.PostID] {
				t.Fatalf("duplicate post %s on page %d", it.PostID, pageNum)
			}
			seen[it.PostID] = true
		}
		if pageNum == 1 {
			// Insert newer post while user is paginating: must NOT cause duplicates or skips!
			_ = feed.AddToFeeds(ctx, []string{u2}, uuid.NewString(), 9000)
		}
		if next == nil {
			break
		}
		cursor = next
	}
	if len(seen) != 7 {
		t.Fatalf("expected all 7 original posts without duplicates/skips, got %d", len(seen))
	}
}
