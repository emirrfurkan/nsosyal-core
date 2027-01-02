package redisstore

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

func newTestClient(t *testing.T) (*Client, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return NewFromClient(rdb), mr
}

func TestCacheHitMissNegativeAndStampede(t *testing.T) {
	ctx := context.Background()
	client, mr := newTestClient(t)
	cache := NewCache(client, CacheOptions{
		Enabled:     true,
		TTL:         5 * time.Minute,
		JitterMax:   10 * time.Second,
		NegativeTTL: 30 * time.Second,
	})

	// 1. Cache miss -> hit -> invalidate -> miss
	var loads atomic.Int32
	loader := func(context.Context) (*model.User, error) {
		loads.Add(1)
		return &model.User{ID: "u1", Username: "emir"}, nil
	}

	u1, err := GetOrLoad(ctx, cache, UserCacheKey("u1"), loader)
	if err != nil || u1.Username != "emir" || loads.Load() != 1 {
		t.Fatalf("first load: err=%v u=%+v loads=%d", err, u1, loads.Load())
	}
	u2, err := GetOrLoad(ctx, cache, UserCacheKey("u1"), loader)
	if err != nil || u2.Username != "emir" || loads.Load() != 1 {
		t.Fatalf("expected cache hit with loads=1, got loads=%d err=%v", loads.Load(), err)
	}
	ttl := mr.TTL(UserCacheKey("u1"))
	if ttl < 5*time.Minute || ttl > 5*time.Minute+10*time.Second {
		t.Fatalf("unexpected TTL with jitter: %v", ttl)
	}

	cache.Delete(ctx, UserCacheKey("u1"))
	if _, err := GetOrLoad(ctx, cache, UserCacheKey("u1"), loader); err != nil || loads.Load() != 2 {
		t.Fatalf("expected reload after invalidate, loads=%d err=%v", loads.Load(), err)
	}

	// 2. Negative cache (cache penetration protection)
	var missLoads atomic.Int32
	missingLoader := func(context.Context) (*model.User, error) {
		missLoads.Add(1)
		return nil, model.ErrNotFound
	}
	if _, err := GetOrLoad(ctx, cache, UserCacheKey("ghost"), missingLoader); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if _, err := GetOrLoad(ctx, cache, UserCacheKey("ghost"), missingLoader); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("want cached ErrNotFound, got %v", err)
	}
	if missLoads.Load() != 1 {
		t.Fatalf("negative cache should prevent second DB hit, got %d loads", missLoads.Load())
	}

	// 3. Singleflight stampede protection: 25 concurrent misses -> exactly 1 DB call
	var stampedeLoads atomic.Int32
	slowLoader := func(context.Context) (*model.User, error) {
		stampedeLoads.Add(1)
		time.Sleep(40 * time.Millisecond)
		return &model.User{ID: "hot", Username: "celeb"}, nil
	}
	const callers = 25
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			u, err := GetOrLoad(ctx, cache, UserCacheKey("hot"), slowLoader)
			if err != nil || u.Username != "celeb" {
				t.Errorf("concurrent load failed: %v %+v", err, u)
			}
		}()
	}
	close(start)
	wg.Wait()
	if stampedeLoads.Load() != 1 {
		t.Fatalf("singleflight should coalesce 25 callers to 1 load, got %d", stampedeLoads.Load())
	}
}

func TestLikesIdempotentAndStats(t *testing.T) {
	ctx := context.Background()
	client, _ := newTestClient(t)
	likes := NewLikeRepository(client)

	// Idempotent SADD
	c1, err := likes.Like(ctx, "p1", "u1")
	if err != nil || c1 != 1 {
		t.Fatalf("first like: count=%d err=%v", c1, err)
	}
	c2, err := likes.Like(ctx, "p1", "u1")
	if err != nil || c2 != 1 {
		t.Fatalf("duplicate like must be idempotent: count=%d err=%v", c2, err)
	}
	_, _ = likes.Like(ctx, "p1", "u2")

	st, err := likes.Stats(ctx, "p1", "u1")
	if err != nil || st.Count != 2 || !st.LikedByMe {
		t.Fatalf("stats for u1: %+v err=%v", st, err)
	}
	stOther, _ := likes.Stats(ctx, "p1", "u3")
	if stOther.Count != 2 || stOther.LikedByMe {
		t.Fatalf("stats for u3: %+v", stOther)
	}

	if err := likes.Unlike(ctx, "p1", "u1"); err != nil {
		t.Fatal(err)
	}
	stAfter, _ := likes.Stats(ctx, "p1", "u1")
	if stAfter.Count != 1 || stAfter.LikedByMe {
		t.Fatalf("stats after unlike: %+v", stAfter)
	}
}

func TestFixedAndSlidingWindowRateLimiters(t *testing.T) {
	ctx := context.Background()
	client, _ := newTestClient(t)

	// Fixed window
	fw := NewFixedWindowLimiter(client)
	for i := range 3 {
		res, err := fw.Allow(ctx, "rl:u1:fixed", 3, time.Minute)
		if err != nil || !res.Allowed || res.Remaining != 2-i {
			t.Fatalf("fixed req %d: %+v err=%v", i, res, err)
		}
	}
	blocked, err := fw.Allow(ctx, "rl:u1:fixed", 3, time.Minute)
	if err != nil || blocked.Allowed || blocked.Remaining != 0 || blocked.RetryAfter <= 0 {
		t.Fatalf("fixed 4th req should be blocked: %+v err=%v", blocked, err)
	}

	// Sliding window with controllable clock
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	sw := NewSlidingWindowLimiter(client).WithClock(func() time.Time { return now })
	for i := range 3 {
		res, err := sw.Allow(ctx, "rl:u1:slide", 3, 10*time.Second)
		if err != nil || !res.Allowed || res.Remaining != 2-i {
			t.Fatalf("sliding req %d: %+v err=%v", i, res, err)
		}
		now = now.Add(time.Second)
	}
	blocked, err = sw.Allow(ctx, "rl:u1:slide", 3, 10*time.Second)
	if err != nil || blocked.Allowed || blocked.Remaining != 0 || blocked.RetryAfter <= 0 {
		t.Fatalf("sliding 4th req should be blocked: %+v err=%v", blocked, err)
	}
	// Advance past first request's window -> slot opens!
	now = now.Add(8 * time.Second)
	allowedAgain, err := sw.Allow(ctx, "rl:u1:slide", 3, 10*time.Second)
	if err != nil || !allowedAgain.Allowed {
		t.Fatalf("expected sliding window to allow after oldest expires: %+v err=%v", allowedAgain, err)
	}
}

func TestTokenBlacklist(t *testing.T) {
	ctx := context.Background()
	client, mr := newTestClient(t)
	bl := NewTokenBlacklist(client)

	revoked, err := bl.IsRevoked(ctx, "jti-1")
	if err != nil || revoked {
		t.Fatalf("fresh jti should not be revoked: %v %v", revoked, err)
	}
	if err := bl.Revoke(ctx, "jti-1", 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	revoked, err = bl.IsRevoked(ctx, "jti-1")
	if err != nil || !revoked {
		t.Fatalf("jti-1 should be revoked: %v %v", revoked, err)
	}

	// Fast-forward miniredis clock past TTL -> automatically evicted
	mr.FastForward(6 * time.Minute)
	revoked, err = bl.IsRevoked(ctx, "jti-1")
	if err != nil || revoked {
		t.Fatalf("expired blacklist entry should disappear: %v %v", revoked, err)
	}
}
