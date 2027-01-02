package model

import (
	"regexp"
	"strings"
	"time"
)

const (
	MaxPostLength    = 280
	MaxCommentLength = 500
)

// Post is stored in Couchbase under key `post::<id>` in scope `app`, collection `posts`.
// LikeCount and LikedByMe are enriched at read time from Redis Sets.
type Post struct {
	ID        string    `json:"id"`
	AuthorID  string    `json:"authorId"`
	Text      string    `json:"text"`
	Hashtags  []string  `json:"hashtags"`
	LikeCount int64     `json:"likeCount"`
	LikedByMe bool      `json:"likedByMe"`
	CreatedAt time.Time `json:"createdAt"`
}

// Comment is stored in Couchbase under key `comment::<id>` in scope `app`, collection `comments`.
type Comment struct {
	ID        string    `json:"id"`
	PostID    string    `json:"postId"`
	AuthorID  string    `json:"authorId"`
	ParentID  *string   `json:"parentId"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"createdAt"`
}

// PostPage is a cursor-paginated slice of posts.
type PostPage struct {
	Items      []Post  `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

// CommentPage is a cursor-paginated slice of comments.
type CommentPage struct {
	Items      []Comment `json:"items"`
	NextCursor *string   `json:"next_cursor"`
}

// CreatePostInput holds validated input for creating a post.
type CreatePostInput struct {
	AuthorID string
	Text     string
}

// CreateCommentInput holds validated input for creating a comment.
type CreateCommentInput struct {
	PostID   string
	AuthorID string
	ParentID *string
	Text     string
}

// hashtagRe matches `#tag` at start of text or after whitespace/punctuation,
// supporting Unicode letters (including Turkish characters), digits, and underscore.
var hashtagRe = regexp.MustCompile(`(?:^|[\s.,!?;:()\[\]{}"'<>])#([\p{L}\p{N}_]{1,50})`)

// ExtractHashtags returns unique lowercase hashtags in order of first appearance.
func ExtractHashtags(text string) []string {
	matches := hashtagRe.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		tag := strings.ToLower(m[1])
		if _, dup := seen[tag]; dup {
			continue
		}
		seen[tag] = struct{}{}
		out = append(out, tag)
	}
	return out
}

// PostDocKey returns the Couchbase KV key for a post.
func PostDocKey(id string) string { return "post::" + id }

// CommentDocKey returns the Couchbase KV key for a comment.
func CommentDocKey(id string) string { return "comment::" + id }
