package redisstore

import (
	"context"
	"fmt"

	"github.com/redis/go-redis/v9"
)

// LikeStats holds aggregated like metadata for a post relative to a viewer.
type LikeStats struct {
	Count     int64
	LikedByMe bool
}

// LikeRepository tracks idempotent post likes in Redis Sets (`post:{id}:likes`).
type LikeRepository struct {
	rdb *redis.Client
}

func NewLikeRepository(client *Client) *LikeRepository {
	return &LikeRepository{rdb: client.Raw()}
}

func likeKey(postID string) string { return "post:" + postID + ":likes" }

// Like adds userID to the post's like set (idempotent via SADD).
func (r *LikeRepository) Like(ctx context.Context, postID, userID string) (int64, error) {
	pipe := r.rdb.Pipeline()
	pipe.SAdd(ctx, likeKey(postID), userID)
	cardCmd := pipe.SCard(ctx, likeKey(postID))
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, fmt.Errorf("redis like post: %w", err)
	}
	return cardCmd.Val(), nil
}

// Unlike removes userID from the post's like set (idempotent via SREM).
func (r *LikeRepository) Unlike(ctx context.Context, postID, userID string) error {
	if err := r.rdb.SRem(ctx, likeKey(postID), userID).Err(); err != nil {
		return fmt.Errorf("redis unlike post: %w", err)
	}
	return nil
}

// Stats returns SCARD and SISMEMBER for a single post in one pipelined round-trip.
func (r *LikeRepository) Stats(ctx context.Context, postID, viewerID string) (LikeStats, error) {
	pipe := r.rdb.Pipeline()
	cardCmd := pipe.SCard(ctx, likeKey(postID))
	var memCmd *redis.BoolCmd
	if viewerID != "" {
		memCmd = pipe.SIsMember(ctx, likeKey(postID), viewerID)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return LikeStats{}, fmt.Errorf("redis like stats: %w", err)
	}
	st := LikeStats{Count: cardCmd.Val()}
	if memCmd != nil {
		st.LikedByMe = memCmd.Val()
	}
	return st, nil
}

// StatsMany fetches SCARD + SISMEMBER for multiple posts in one pipelined round-trip.
func (r *LikeRepository) StatsMany(ctx context.Context, postIDs []string, viewerID string) (map[string]LikeStats, error) {
	out := make(map[string]LikeStats, len(postIDs))
	if len(postIDs) == 0 {
		return out, nil
	}
	pipe := r.rdb.Pipeline()
	cardCmds := make([]*redis.IntCmd, len(postIDs))
	memCmds := make([]*redis.BoolCmd, len(postIDs))
	for i, pid := range postIDs {
		k := likeKey(pid)
		cardCmds[i] = pipe.SCard(ctx, k)
		if viewerID != "" {
			memCmds[i] = pipe.SIsMember(ctx, k, viewerID)
		}
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return nil, fmt.Errorf("redis like stats many: %w", err)
	}
	for i, pid := range postIDs {
		st := LikeStats{Count: cardCmds[i].Val()}
		if memCmds[i] != nil {
			st.LikedByMe = memCmds[i].Val()
		}
		out[pid] = st
	}
	return out, nil
}

// Delete removes the like set when a post is deleted.
func (r *LikeRepository) Delete(ctx context.Context, postID string) error {
	return r.rdb.Del(ctx, likeKey(postID)).Err()
}
