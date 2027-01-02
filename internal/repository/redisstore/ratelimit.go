package redisstore

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

// RateLimitResult describes the decision and response headers for a rate-limit check.
type RateLimitResult struct {
	Allowed    bool
	Limit      int
	Remaining  int
	RetryAfter time.Duration
}

// RateLimiter checks whether a request for key is permitted within limit/window.
type RateLimiter interface {
	Allow(ctx context.Context, key string, limit int, window time.Duration) (RateLimitResult, error)
}

// fixedWindowScript atomically increments a counter and sets its TTL on first hit.
var fixedWindowScript = redis.NewScript(`
local current = redis.call("INCR", KEYS[1])
if current == 1 then
    redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
local pttl = redis.call("PTTL", KEYS[1])
if pttl < 0 then
    pttl = tonumber(ARGV[1])
    redis.call("PEXPIRE", KEYS[1], pttl)
end
return {current, pttl}
`)

// FixedWindowLimiter implements INCR + EXPIRE fixed-window rate limiting.
type FixedWindowLimiter struct {
	rdb *redis.Client
}

func NewFixedWindowLimiter(client *Client) *FixedWindowLimiter {
	return &FixedWindowLimiter{rdb: client.Raw()}
}

func (l *FixedWindowLimiter) Allow(ctx context.Context, key string, limit int, window time.Duration) (RateLimitResult, error) {
	vals, err := fixedWindowScript.Run(ctx, l.rdb, []string{key}, window.Milliseconds()).Int64Slice()
	if err != nil {
		return RateLimitResult{}, fmt.Errorf("fixed window rate limit: %w", err)
	}
	count := int(vals[0])
	pttl := time.Duration(vals[1]) * time.Millisecond
	if count > limit {
		return RateLimitResult{
			Allowed:    false,
			Limit:      limit,
			Remaining:  0,
			RetryAfter: max(pttl, time.Second),
		}, nil
	}
	return RateLimitResult{
		Allowed:   true,
		Limit:     limit,
		Remaining: limit - count,
	}, nil
}

// slidingWindowScript implements an exact sliding-window log with a Redis ZSET:
// removes timestamps older than (now - window), checks cardinality, and records
// the request only when under the limit.
var slidingWindowScript = redis.NewScript(`
local key = KEYS[1]
local now = tonumber(ARGV[1])
local window_ms = tonumber(ARGV[2])
local limit = tonumber(ARGV[3])
local member = ARGV[4]

redis.call("ZREMRANGEBYSCORE", key, "-inf", now - window_ms)
local count = redis.call("ZCARD", key)

if count >= limit then
    local oldest = redis.call("ZRANGE", key, 0, 0, "WITHSCORES")
    local retry_ms = window_ms
    if #oldest >= 2 then
        retry_ms = math.max(1, (tonumber(oldest[2]) + window_ms) - now)
    end
    return {0, 0, retry_ms}
end

redis.call("ZADD", key, now, member)
redis.call("PEXPIRE", key, window_ms)
return {1, limit - count - 1, 0}
`)

// SlidingWindowLimiter implements ZSET-backed sliding-window rate limiting
// to eliminate boundary burst spikes present in fixed windows.
type SlidingWindowLimiter struct {
	rdb *redis.Client
	now func() time.Time
	seq atomic.Uint64
}

func NewSlidingWindowLimiter(client *Client) *SlidingWindowLimiter {
	return &SlidingWindowLimiter{
		rdb: client.Raw(),
		now: time.Now,
	}
}

func (l *SlidingWindowLimiter) WithClock(now func() time.Time) *SlidingWindowLimiter {
	l.now = now
	return l
}

func (l *SlidingWindowLimiter) Allow(ctx context.Context, key string, limit int, window time.Duration) (RateLimitResult, error) {
	nowMs := l.now().UTC().UnixMilli()
	member := fmt.Sprintf("%d:%d", nowMs, l.seq.Add(1))

	vals, err := slidingWindowScript.Run(ctx, l.rdb, []string{key}, nowMs, window.Milliseconds(), limit, member).Int64Slice()
	if err != nil {
		return RateLimitResult{}, fmt.Errorf("sliding window rate limit: %w", err)
	}
	allowed := vals[0] == 1
	remaining := int(vals[1])
	retryAfter := time.Duration(vals[2]) * time.Millisecond
	if !allowed && retryAfter < time.Second {
		retryAfter = time.Second
	}
	return RateLimitResult{
		Allowed:    allowed,
		Limit:      limit,
		Remaining:  remaining,
		RetryAfter: retryAfter,
	}, nil
}
