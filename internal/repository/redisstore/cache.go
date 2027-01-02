package redisstore

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"math/big"
	"time"

	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

const notFoundSentinel = "__NOT_FOUND__"

// Cache implements cache-aside with:
//   - randomized TTL jitter (avoids synchronized expiry storms),
//   - negative caching for ErrNotFound (penetration protection),
//   - singleflight deduplication (stampede protection).
type Cache struct {
	rdb         *redis.Client
	enabled     bool
	ttl         time.Duration
	jitterMax   time.Duration
	negativeTTL time.Duration
	sf          singleflight.Group
}

// CacheOptions configures Cache behavior.
type CacheOptions struct {
	Enabled     bool
	TTL         time.Duration // default 5m
	JitterMax   time.Duration // default 30s
	NegativeTTL time.Duration // default 30s
}

func NewCache(client *Client, opts CacheOptions) *Cache {
	if opts.TTL <= 0 {
		opts.TTL = 5 * time.Minute
	}
	if opts.JitterMax < 0 {
		opts.JitterMax = 0
	}
	if opts.NegativeTTL <= 0 {
		opts.NegativeTTL = 30 * time.Second
	}
	var rdb *redis.Client
	if client != nil {
		rdb = client.Raw()
	}
	return &Cache{
		rdb:         rdb,
		enabled:     opts.Enabled && rdb != nil,
		ttl:         opts.TTL,
		jitterMax:   opts.JitterMax,
		negativeTTL: opts.NegativeTTL,
	}
}

// GetOrLoad checks Redis first; on miss, deduplicates concurrent DB loads via singleflight
// and caches both hits (TTL + jitter) and ErrNotFound (short negative TTL).
func GetOrLoad[T any](ctx context.Context, c *Cache, key string, loader func(context.Context) (*T, error)) (*T, error) {
	if c == nil || !c.enabled {
		return loader(ctx)
	}

	raw, err := c.rdb.Get(ctx, key).Result()
	if err == nil {
		if raw == notFoundSentinel {
			return nil, model.ErrNotFound
		}
		var v T
		if uErr := json.Unmarshal([]byte(raw), &v); uErr == nil {
			return &v, nil
		}
		// Corrupted entry: treat as miss and refresh below.
	} else if !errors.Is(err, redis.Nil) {
		slog.WarnContext(ctx, "redis cache get failed; falling back to loader", "key", key, "err", err)
		return loader(ctx)
	}

	// Cache miss: collapse concurrent callers for the same key into a single loader call.
	res, err, _ := c.sf.Do(key, func() (any, error) {
		// Re-check cache in case another caller just populated it.
		if again, gErr := c.rdb.Get(ctx, key).Result(); gErr == nil {
			if again == notFoundSentinel {
				return nil, model.ErrNotFound
			}
			var v T
			if uErr := json.Unmarshal([]byte(again), &v); uErr == nil {
				return &v, nil
			}
		}

		loaded, lErr := loader(ctx)
		if errors.Is(lErr, model.ErrNotFound) {
			if sErr := c.rdb.Set(ctx, key, notFoundSentinel, c.negativeTTL).Err(); sErr != nil {
				slog.WarnContext(ctx, "redis negative cache set failed", "key", key, "err", sErr)
			}
			return nil, model.ErrNotFound
		}
		if lErr != nil {
			return nil, lErr
		}
		if b, mErr := json.Marshal(loaded); mErr == nil {
			if sErr := c.rdb.Set(ctx, key, b, c.ttlWithJitter()).Err(); sErr != nil {
				slog.WarnContext(ctx, "redis cache set failed", "key", key, "err", sErr)
			}
		}
		return loaded, nil
	})
	if err != nil {
		return nil, err
	}
	typed, ok := res.(*T)
	if !ok {
		return nil, errors.New("unexpected cached value type")
	}
	// Return a shallow copy so callers cannot mutate a shared pointer from singleflight.
	cp := *typed
	return &cp, nil
}

// Delete invalidates one or more cache keys.
func (c *Cache) Delete(ctx context.Context, keys ...string) {
	if c == nil || !c.enabled || len(keys) == 0 {
		return
	}
	if err := c.rdb.Del(ctx, keys...).Err(); err != nil {
		slog.WarnContext(ctx, "redis cache invalidate failed", "keys", keys, "err", err)
	}
}

func (c *Cache) ttlWithJitter() time.Duration {
	if c.jitterMax <= 0 {
		return c.ttl
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(c.jitterMax)))
	if err != nil {
		return c.ttl
	}
	return c.ttl + time.Duration(n.Int64())
}

// UserCacheKey returns the Redis key for a cached user profile (`user:{id}`).
func UserCacheKey(id string) string { return "user:" + id }

// PostCacheKey returns the Redis key for a cached post document (`post:{id}`).
func PostCacheKey(id string) string { return "post:" + id }
