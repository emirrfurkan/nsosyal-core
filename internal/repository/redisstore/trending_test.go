package redisstore

import (
	"context"
	"testing"
	"time"
)

func TestTrendingHourlyUnionAndCache(t *testing.T) {
	ctx := context.Background()
	client, mr := newTestClient(t)
	now := time.Date(2027, 1, 2, 15, 30, 0, 0, time.UTC)
	tr := NewTrendingRepository(client).WithClock(func() time.Time { return now })

	// Current hour: go (2), redis (1)
	_ = tr.RecordHashtags(ctx, []string{"go", "redis"}, now)
	_ = tr.RecordHashtags(ctx, []string{"go"}, now)
	// 5 hours ago: go (1), couchbase (2) -> inside 24h window
	_ = tr.RecordHashtags(ctx, []string{"go", "couchbase"}, now.Add(-5*time.Hour))
	_ = tr.RecordHashtags(ctx, []string{"couchbase"}, now.Add(-5*time.Hour))
	// 30 hours ago: oldtag (5) -> outside 24h window!
	for range 5 {
		_ = tr.RecordHashtags(ctx, []string{"oldtag"}, now.Add(-30*time.Hour))
	}

	tags, err := tr.TopHashtags(ctx, 24, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 3 {
		t.Fatalf("expected 3 tags inside 24h window, got %+v", tags)
	}
	if tags[0].Tag != "go" || tags[0].Count != 3 || tags[1].Tag != "couchbase" || tags[1].Count != 2 || tags[2].Tag != "redis" || tags[2].Count != 1 {
		t.Fatalf("unexpected ranking: %+v", tags)
	}

	// Result is cached for 60s: adding a new tag doesn't change response until TTL expires
	_ = tr.RecordHashtags(ctx, []string{"brandnew"}, now)
	cached, _ := tr.TopHashtags(ctx, 24, 10)
	if len(cached) != 3 {
		t.Fatalf("expected 60s cached trending list, got %+v", cached)
	}

	mr.FastForward(61 * time.Second)
	fresh, _ := tr.TopHashtags(ctx, 24, 10)
	if len(fresh) != 4 {
		t.Fatalf("expected refreshed trending list after 60s cache TTL, got %+v", fresh)
	}
}
