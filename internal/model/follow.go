package model

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Follow represents a directed follower -> followee relationship.
type Follow struct {
	FollowerID string    `json:"follower_id"`
	FolloweeID string    `json:"followee_id"`
	CreatedAt  time.Time `json:"created_at"`
}

// FollowCursor encodes the (created_at, user_id) tuple for keyset pagination.
type FollowCursor struct {
	CreatedAt time.Time
	UserID    string
}

// FollowPage is the cursor-paginated response for followers/following endpoints.
type FollowPage struct {
	Items      []User  `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

// Encode serializes the cursor to an opaque base64url string.
func (c FollowCursor) Encode() string {
	raw := fmt.Sprintf("%d:%s", c.CreatedAt.UTC().UnixNano(), c.UserID)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// DecodeFollowCursor parses an opaque base64url cursor produced by Encode.
func DecodeFollowCursor(encoded string) (*FollowCursor, error) {
	b, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return nil, ErrInvalidCursor
	}
	tsStr, id, ok := strings.Cut(string(b), ":")
	if !ok {
		return nil, ErrInvalidCursor
	}
	nanos, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		return nil, ErrInvalidCursor
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrInvalidCursor
	}
	return &FollowCursor{
		CreatedAt: time.Unix(0, nanos).UTC(),
		UserID:    id,
	}, nil
}
