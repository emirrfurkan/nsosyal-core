package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/repository"
)

func TestPostAndCommentLifecycle(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

	userRepo := repository.NewMemoryUserRepository()
	postRepo := repository.NewMemoryPostRepository()
	commentRepo := repository.NewMemoryCommentRepository()
	userSvc := NewUserService(userRepo, bcrypt.MinCost)
	postSvc := NewPostService(postRepo, commentRepo, userRepo).WithClock(func() time.Time {
		now = now.Add(time.Second)
		return now
	})

	alice, _ := userSvc.Create(ctx, model.CreateUserInput{Username: "alice", Email: "a@x.com", Password: "password123"})
	bob, _ := userSvc.Create(ctx, model.CreateUserInput{Username: "bob", Email: "b@x.com", Password: "password123"})

	// Post over 280 runes rejected
	var ve *model.ValidationError
	if _, err := postSvc.CreatePost(ctx, model.CreatePostInput{AuthorID: alice.ID, Text: strings.Repeat("ğ", 281)}); !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError for >280 runes, got %v", err)
	}

	// Create 3 posts for cursor pagination
	var created []*model.Post
	for _, txt := range []string{"First #Go #Backend", "Second #Go #GO", "Third #Couchbase"} {
		p, err := postSvc.CreatePost(ctx, model.CreatePostInput{AuthorID: alice.ID, Text: txt})
		if err != nil {
			t.Fatal(err)
		}
		created = append(created, p)
	}
	if !slices.Equal(created[1].Hashtags, []string{"go"}) {
		t.Fatalf("expected deduplicated lowercase hashtag [go], got %v", created[1].Hashtags)
	}

	// Cursor pagination over alice's posts (limit=2 -> 2 pages, newest first)
	p1, err := postSvc.ListUserPosts(ctx, alice.ID, 2, "")
	if err != nil || len(p1.Items) != 2 || p1.NextCursor == nil {
		t.Fatalf("page1: err=%v len=%d cursor=%v", err, len(p1.Items), p1.NextCursor)
	}
	p2, err := postSvc.ListUserPosts(ctx, alice.ID, 2, *p1.NextCursor)
	if err != nil || len(p2.Items) != 1 || p2.NextCursor != nil {
		t.Fatalf("page2: err=%v len=%d cursor=%v", err, len(p2.Items), p2.NextCursor)
	}

	// Comments + threaded reply (parentId)
	c1, err := postSvc.CreateComment(ctx, model.CreateCommentInput{PostID: created[0].ID, AuthorID: bob.ID, Text: "Harika!"})
	if err != nil || c1.ParentID != nil {
		t.Fatalf("comment1: %v %+v", err, c1)
	}
	c2, err := postSvc.CreateComment(ctx, model.CreateCommentInput{PostID: created[0].ID, AuthorID: alice.ID, ParentID: &c1.ID, Text: "Teşekkürler!"})
	if err != nil || c2.ParentID == nil || *c2.ParentID != c1.ID {
		t.Fatalf("reply: %v %+v", err, c2)
	}
	// Parent comment from different post rejected
	if _, err := postSvc.CreateComment(ctx, model.CreateCommentInput{PostID: created[1].ID, AuthorID: bob.ID, ParentID: &c1.ID, Text: "Cross-post"}); !errors.As(err, &ve) {
		t.Fatalf("cross-post parentId must fail validation, got %v", err)
	}

	// List comments with cursor pagination (limit=1 -> 2 pages)
	cp1, err := postSvc.ListPostComments(ctx, created[0].ID, 1, "")
	if err != nil || len(cp1.Items) != 1 || cp1.NextCursor == nil || cp1.Items[0].ID != c1.ID {
		t.Fatalf("comments page1: %v %+v", err, cp1)
	}
	cp2, err := postSvc.ListPostComments(ctx, created[0].ID, 1, *cp1.NextCursor)
	if err != nil || len(cp2.Items) != 1 || cp2.NextCursor != nil || cp2.Items[0].ID != c2.ID {
		t.Fatalf("comments page2: %v %+v", err, cp2)
	}

	// Ownership check on delete: bob -> 403, alice -> nil, admin -> nil
	bobActor := &model.AuthClaims{UserID: bob.ID, Role: model.RoleUser}
	aliceActor := &model.AuthClaims{UserID: alice.ID, Role: model.RoleUser}
	adminActor := &model.AuthClaims{UserID: "admin-id", Role: model.RoleAdmin}

	if err := postSvc.DeletePost(ctx, bobActor, created[0].ID); !errors.Is(err, model.ErrForbidden) {
		t.Fatalf("non-owner delete must return ErrForbidden, got %v", err)
	}
	if err := postSvc.DeletePost(ctx, aliceActor, created[0].ID); err != nil {
		t.Fatalf("owner delete failed: %v", err)
	}
	if err := postSvc.DeletePost(ctx, adminActor, created[1].ID); err != nil {
		t.Fatalf("admin delete failed: %v", err)
	}
	if _, err := postSvc.GetPost(ctx, created[0].ID); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("deleted post should return ErrNotFound, got %v", err)
	}
}
