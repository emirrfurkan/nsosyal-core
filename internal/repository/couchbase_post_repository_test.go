package repository

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// TestCouchbasePostAndCommentRepositories runs against a live Couchbase cluster
// when TEST_COUCHBASE_CONN_STR is set.
func TestCouchbasePostAndCommentRepositories(t *testing.T) {
	connStr := os.Getenv("TEST_COUCHBASE_CONN_STR")
	if connStr == "" {
		t.Skip("TEST_COUCHBASE_CONN_STR not set")
	}
	ctx := context.Background()
	store, err := NewCouchbaseStore(ctx, CouchbaseConfig{
		ConnStr:  connStr,
		Username: envOr("COUCHBASE_USERNAME", "Administrator"),
		Password: envOr("COUCHBASE_PASSWORD", "password"),
		Bucket:   envOr("COUCHBASE_BUCKET", "nsosyal"),
		Scope:    envOr("COUCHBASE_SCOPE", "app"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()

	postRepo := NewCouchbasePostRepository(store)
	commentRepo := NewCouchbaseCommentRepository(store)
	authorID := uuid.NewString()
	baseTime := time.Now().UTC().Truncate(time.Microsecond)

	p1, err := postRepo.Create(ctx, model.Post{
		ID: uuid.NewString(), AuthorID: authorID, Text: "first #go", Hashtags: []string{"go"}, CreatedAt: baseTime,
	})
	if err != nil {
		t.Fatal(err)
	}
	p2, err := postRepo.Create(ctx, model.Post{
		ID: uuid.NewString(), AuthorID: authorID, Text: "second #couchbase", Hashtags: []string{"couchbase"}, CreatedAt: baseTime.Add(time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = postRepo.Delete(ctx, p1.ID)
		_ = postRepo.Delete(ctx, p2.ID)
	}()

	// KV Get & Bulk GetByIDs
	got, err := postRepo.GetByID(ctx, p1.ID)
	if err != nil || got.Text != p1.Text {
		t.Fatalf("kv get: %v %+v", err, got)
	}
	bulk, err := postRepo.GetByIDs(ctx, []string{p2.ID, uuid.NewString(), p1.ID})
	if err != nil || len(bulk) != 2 || bulk[0].ID != p2.ID || bulk[1].ID != p1.ID {
		t.Fatalf("bulk get: %v %+v", err, bulk)
	}

	// SQL++ cursor pagination
	page1, cursor, err := postRepo.ListByAuthor(ctx, authorID, 1, nil)
	if err != nil || len(page1) != 1 || page1[0].ID != p2.ID || cursor == nil {
		t.Fatalf("list page1: err=%v items=%+v cursor=%v", err, page1, cursor)
	}
	page2, cursor2, err := postRepo.ListByAuthor(ctx, authorID, 1, cursor)
	if err != nil || len(page2) != 1 || page2[0].ID != p1.ID || cursor2 != nil {
		t.Fatalf("list page2: err=%v items=%+v cursor=%v", err, page2, cursor2)
	}

	// Comments KV + SQL++
	cm, err := commentRepo.Create(ctx, model.Comment{
		ID: uuid.NewString(), PostID: p1.ID, AuthorID: authorID, Text: "nice post", CreatedAt: baseTime,
	})
	if err != nil {
		t.Fatal(err)
	}
	comments, _, err := commentRepo.ListByPost(ctx, p1.ID, 10, nil)
	if err != nil || len(comments) != 1 || comments[0].ID != cm.ID {
		t.Fatalf("list comments: %v %+v", err, comments)
	}

	if err := postRepo.Delete(ctx, p1.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := postRepo.GetByID(ctx, p1.ID); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("deleted post should be ErrNotFound, got %v", err)
	}
}

func envOr(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
