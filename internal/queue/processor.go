package queue

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// FeedFanOut is satisfied by *service.FeedService.
type FeedFanOut interface {
	FanOutPost(ctx context.Context, postID, authorID string, scoreMs int64) error
}

// TrendingRecorder is satisfied by *redisstore.TrendingRepository.
type TrendingRecorder interface {
	RecordHashtags(ctx context.Context, hashtags []string, at time.Time) error
}

// PostCreatedProcessor executes idempotent feed fan-out and SETNX-guarded trending updates.
type PostCreatedProcessor struct {
	rdb      *redis.Client
	feed     FeedFanOut
	trending TrendingRecorder
}

func NewPostCreatedProcessor(rdb *redis.Client, feed FeedFanOut, trending TrendingRecorder) *PostCreatedProcessor {
	return &PostCreatedProcessor{rdb: rdb, feed: feed, trending: trending}
}

func (p *PostCreatedProcessor) HandlePostCreated(ctx context.Context, msgID string, evt PostCreatedEvent) error {
	// 1. Feed fan-out: Redis ZADD is naturally idempotent if replayed.
	if err := p.feed.FanOutPost(ctx, evt.PostID, evt.AuthorID, evt.CreatedAtMs); err != nil {
		return fmt.Errorf("fanout post %s: %w", evt.PostID, err)
	}

	// 2. Trending hashtag counters: guarded with SETNX `processed:{msgID}` so a redelivered
	// message after a worker crash never double-counts hashtags.
	if len(evt.Hashtags) > 0 && p.trending != nil {
		firstTime, err := ClaimProcessed(ctx, p.rdb, msgID)
		if err != nil {
			return fmt.Errorf("claim idempotency key %s: %w", msgID, err)
		}
		if firstTime {
			at := time.UnixMilli(evt.CreatedAtMs).UTC()
			if err := p.trending.RecordHashtags(ctx, evt.Hashtags, at); err != nil {
				// Release idempotency lock so a retry can still record hashtags.
				_ = p.rdb.Del(ctx, "processed:"+msgID).Err()
				return fmt.Errorf("record trending for %s: %w", evt.PostID, err)
			}
		}
	}
	return nil
}
