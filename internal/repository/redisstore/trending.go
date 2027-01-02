package redisstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

const (
	trendingHourlyTTL = 48 * time.Hour
	trendingCacheTTL  = 60 * time.Second
)

// TrendingRepository maintains hourly hashtag ZSETs (`trending:YYYYMMDDHH`, 48h TTL)
// and computes windowed leaderboards via ZUNIONSTORE cached for 60 seconds.
type TrendingRepository struct {
	rdb *redis.Client
	now func() time.Time
}

func NewTrendingRepository(client *Client) *TrendingRepository {
	return &TrendingRepository{
		rdb: client.Raw(),
		now: time.Now,
	}
}

func (r *TrendingRepository) WithClock(now func() time.Time) *TrendingRepository {
	r.now = now
	return r
}

func trendingHourKey(t time.Time) string {
	return "trending:" + t.UTC().Format("2006010215")
}

// RecordHashtags increments each hashtag's score in the current hourly ZSET (48h TTL).
func (r *TrendingRepository) RecordHashtags(ctx context.Context, hashtags []string, at time.Time) error {
	if len(hashtags) == 0 {
		return nil
	}
	if at.IsZero() {
		at = r.now()
	}
	k := trendingHourKey(at)
	pipe := r.rdb.Pipeline()
	for _, tag := range hashtags {
		if tag == "" {
			continue
		}
		pipe.ZIncrBy(ctx, k, 1, tag)
	}
	pipe.Expire(ctx, k, trendingHourlyTTL)
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("redis record trending hashtags: %w", err)
	}
	return nil
}

// TopHashtags merges the last `hours` hourly ZSETs with ZUNIONSTORE, returns the top `limit`
// hashtags, and caches the aggregated result for 60 seconds.
func (r *TrendingRepository) TopHashtags(ctx context.Context, hours, limit int) ([]model.TrendingTag, error) {
	if hours <= 0 {
		hours = 24
	}
	if limit <= 0 {
		limit = 10
	}

	cacheKey := fmt.Sprintf("cache:trending:%dh:%d", hours, limit)
	if raw, err := r.rdb.Get(ctx, cacheKey).Result(); err == nil {
		var cached []model.TrendingTag
		if json.Unmarshal([]byte(raw), &cached) == nil {
			return cached, nil
		}
	} else if !errors.Is(err, redis.Nil) {
		return nil, fmt.Errorf("redis get trending cache: %w", err)
	}

	now := r.now().UTC()
	keys := make([]string, hours)
	for i := range hours {
		keys[i] = trendingHourKey(now.Add(-time.Duration(i) * time.Hour))
	}

	tmpKey := "trending:tmp:" + uuid.NewString()
	defer func() { _ = r.rdb.Del(ctx, tmpKey).Err() }()

	if err := r.rdb.ZUnionStore(ctx, tmpKey, &redis.ZStore{
		Keys:      keys,
		Aggregate: "SUM",
	}).Err(); err != nil {
		return nil, fmt.Errorf("redis zunionstore trending: %w", err)
	}

	zs, err := r.rdb.ZRevRangeWithScores(ctx, tmpKey, 0, int64(limit-1)).Result()
	if err != nil {
		return nil, fmt.Errorf("redis zrevrange trending: %w", err)
	}

	tags := make([]model.TrendingTag, 0, len(zs))
	for _, z := range zs {
		if tag, ok := z.Member.(string); ok {
			tags = append(tags, model.TrendingTag{Tag: tag, Count: int64(z.Score)})
		}
	}

	if b, err := json.Marshal(tags); err == nil {
		_ = r.rdb.Set(ctx, cacheKey, b, trendingCacheTTL).Err()
	}
	return tags, nil
}
