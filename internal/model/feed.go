package model

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// FeedItem is a single entry stored in Redis ZSET `feed:{userId}`.
type FeedItem struct {
	PostID  string
	ScoreMs int64
}

// FeedCursor encodes `scoreMs:postId` as URL-safe base64 for deterministic
// cursor pagination even when multiple posts share the exact same millisecond.
type FeedCursor struct {
	ScoreMs int64
	PostID  string
}

func (c FeedCursor) Encode() string {
	raw := fmt.Sprintf("%d:%s", c.ScoreMs, c.PostID)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func DecodeFeedCursor(encoded string) (*FeedCursor, error) {
	b, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return nil, ErrInvalidCursor
	}
	scoreStr, postID, ok := strings.Cut(string(b), ":")
	if !ok {
		return nil, ErrInvalidCursor
	}
	score, err := strconv.ParseInt(scoreStr, 10, 64)
	if err != nil {
		return nil, ErrInvalidCursor
	}
	if _, err := uuid.Parse(postID); err != nil {
		return nil, ErrInvalidCursor
	}
	return &FeedCursor{ScoreMs: score, PostID: postID}, nil
}
