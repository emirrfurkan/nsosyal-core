package redisstore

import (
	"context"
	"fmt"
	"strconv"

	"github.com/redis/go-redis/v9"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// DefaultMaxFeedItems caps each user's precomputed feed ZSET at 800 posts.
const DefaultMaxFeedItems = 800

// FeedRepository manages per-user feed ZSETs (`feed:{userId}`).
type FeedRepository struct {
	rdb      *redis.Client
	maxItems int64
}

func NewFeedRepository(client *Client, maxItems ...int64) *FeedRepository {
	capItems := int64(DefaultMaxFeedItems)
	if len(maxItems) > 0 && maxItems[0] > 0 {
		capItems = maxItems[0]
	}
	return &FeedRepository{rdb: client.Raw(), maxItems: capItems}
}

func feedKey(userID string) string { return "feed:" + userID }

// AddToFeeds pipelines ZADD + ZREMRANGEBYRANK across a batch of user feeds.
func (r *FeedRepository) AddToFeeds(ctx context.Context, userIDs []string, postID string, scoreMs int64) error {
	if len(userIDs) == 0 {
		return nil
	}
	const batchSize = 500
	trimStop := -(r.maxItems + 1)
	member := redis.Z{Score: float64(scoreMs), Member: postID}

	for start := 0; start < len(userIDs); start += batchSize {
		end := min(start+batchSize, len(userIDs))
		pipe := r.rdb.Pipeline()
		for _, uid := range userIDs[start:end] {
			k := feedKey(uid)
			pipe.ZAdd(ctx, k, member)
			pipe.ZRemRangeByRank(ctx, k, 0, trimStop)
		}
		if _, err := pipe.Exec(ctx); err != nil {
			return fmt.Errorf("redis fanout add to feeds: %w", err)
		}
	}
	return nil
}

// AddManyToFeed populates a user's feed ZSET (used on pull-fallback rebuild) and trims to maxItems.
func (r *FeedRepository) AddManyToFeed(ctx context.Context, userID string, items []model.FeedItem) error {
	if len(items) == 0 {
		return nil
	}
	zs := make([]redis.Z, len(items))
	for i, it := range items {
		zs[i] = redis.Z{Score: float64(it.ScoreMs), Member: it.PostID}
	}
	k := feedKey(userID)
	pipe := r.rdb.Pipeline()
	pipe.ZAdd(ctx, k, zs...)
	pipe.ZRemRangeByRank(ctx, k, 0, -(r.maxItems + 1))
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("redis rebuild feed: %w", err)
	}
	return nil
}

// RemoveFromFeed removes stale/deleted post IDs from a user's feed ZSET.
func (r *FeedRepository) RemoveFromFeed(ctx context.Context, userID string, postIDs ...string) error {
	if len(postIDs) == 0 {
		return nil
	}
	members := make([]any, len(postIDs))
	for i, id := range postIDs {
		members[i] = id
	}
	return r.rdb.ZRem(ctx, feedKey(userID), members...).Err()
}

// Count returns the current number of entries in a user's feed ZSET.
func (r *FeedRepository) Count(ctx context.Context, userID string) (int64, error) {
	return r.rdb.ZCard(ctx, feedKey(userID)).Result()
}

// GetPage returns up to `limit` items in (score DESC, postID DESC) order using ZREVRANGEBYSCORE.
// When `cursor` is provided, equal-millisecond ties are resolved strictly by `postID < cursor.PostID`
// so concurrent posts at the same timestamp are never duplicated or skipped.
func (r *FeedRepository) GetPage(ctx context.Context, userID string, limit int, cursor *model.FeedCursor) ([]model.FeedItem, *model.FeedCursor, error) {
	k := feedKey(userID)
	want := limit + 1
	collected := make([]model.FeedItem, 0, want)

	if cursor == nil {
		zs, err := r.rdb.ZRevRangeByScoreWithScores(ctx, k, &redis.ZRangeBy{
			Max:    "+inf",
			Min:    "-inf",
			Offset: 0,
			Count:  int64(want),
		}).Result()
		if err != nil {
			return nil, nil, fmt.Errorf("redis feed get first page: %w", err)
		}
		for _, z := range zs {
			if id, ok := z.Member.(string); ok {
				collected = append(collected, model.FeedItem{PostID: id, ScoreMs: int64(z.Score)})
			}
		}
	} else {
		scoreStr := strconv.FormatInt(cursor.ScoreMs, 10)
		// 1. Collect remaining entries sharing the exact cursor millisecond with postID < cursor.PostID.
		sameScore, err := r.rdb.ZRevRangeByScoreWithScores(ctx, k, &redis.ZRangeBy{
			Max: scoreStr,
			Min: scoreStr,
		}).Result()
		if err != nil {
			return nil, nil, fmt.Errorf("redis feed get tied scores: %w", err)
		}
		for _, z := range sameScore {
			id, ok := z.Member.(string)
			if !ok || id >= cursor.PostID {
				continue
			}
			collected = append(collected, model.FeedItem{PostID: id, ScoreMs: int64(z.Score)})
			if len(collected) == want {
				break
			}
		}

		// 2. Fill the rest strictly below cursor.ScoreMs using exclusive max `(<score>`.
		if len(collected) < want {
			remaining := int64(want - len(collected))
			older, err := r.rdb.ZRevRangeByScoreWithScores(ctx, k, &redis.ZRangeBy{
				Max:    "(" + scoreStr,
				Min:    "-inf",
				Offset: 0,
				Count:  remaining,
			}).Result()
			if err != nil {
				return nil, nil, fmt.Errorf("redis feed get older page: %w", err)
			}
			for _, z := range older {
				if id, ok := z.Member.(string); ok {
					collected = append(collected, model.FeedItem{PostID: id, ScoreMs: int64(z.Score)})
				}
			}
		}
	}

	hasMore := len(collected) > limit
	if hasMore {
		collected = collected[:limit]
	}

	var next *model.FeedCursor
	if hasMore && len(collected) > 0 {
		last := collected[len(collected)-1]
		next = &model.FeedCursor{ScoreMs: last.ScoreMs, PostID: last.PostID}
	}
	return collected, next, nil
}
