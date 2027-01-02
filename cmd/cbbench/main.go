// Couchbase secondary-index benchmark (Faz 4).
// Inserts sample posts and compares SQL++ latency with Primary Scan vs idx_posts_author_created.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/couchbase/gocb/v2"
	"github.com/google/uuid"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/repository"
)

func main() {
	numPosts := flag.Int("posts", 3000, "number of sample posts to seed")
	flag.Parse()

	ctx := context.Background()
	store, err := repository.NewCouchbaseStore(ctx, repository.CouchbaseConfig{
		ConnStr:  envOr("COUCHBASE_CONN_STR", "couchbase://localhost"),
		Username: envOr("COUCHBASE_USERNAME", "Administrator"),
		Password: envOr("COUCHBASE_PASSWORD", "password"),
		Bucket:   envOr("COUCHBASE_BUCKET", "nsosyal"),
		Scope:    envOr("COUCHBASE_SCOPE", "app"),
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer func() { _ = store.Close() }()

	repo := repository.NewCouchbasePostRepository(store)
	scope := store.Scope()
	targetAuthor := uuid.NewString()
	otherAuthors := make([]string, 50)
	for i := range otherAuthors {
		otherAuthors[i] = uuid.NewString()
	}

	fmt.Printf("Seeding %d posts into Couchbase...\n", *numPosts)
	base := time.Now().UTC().Add(-time.Hour)
	for i := range *numPosts {
		author := otherAuthors[i%len(otherAuthors)]
		if i%60 == 0 {
			author = targetAuthor
		}
		_, err := repo.Create(ctx, model.Post{
			ID:        uuid.NewString(),
			AuthorID:  author,
			Text:      fmt.Sprintf("Benchmark post #%d #go #couchbase", i),
			Hashtags:  []string{"go", "couchbase"},
			CreatedAt: base.Add(time.Duration(i) * time.Millisecond),
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "insert:", err)
			os.Exit(1)
		}
	}

	// Ensure primary index temporarily exists so we can run a fair unindexed (Primary Scan) comparison.
	execSQL(ctx, scope, "CREATE PRIMARY INDEX idx_posts_primary_bench IF NOT EXISTS ON posts")

	// 1. Measure WITH secondary index (idx_posts_author_created)
	withAvg, err := measureList(ctx, repo, targetAuthor, 20)
	if err != nil {
		fmt.Fprintln(os.Stderr, "indexed:", err)
		os.Exit(1)
	}

	// 2. Drop secondary index temporarily, measure Primary Scan, then recreate secondary index and drop primary index.
	execSQL(ctx, scope, "DROP INDEX idx_posts_author_created IF EXISTS ON posts")
	withoutAvg, err := measureList(ctx, repo, targetAuthor, 20)
	if err != nil {
		fmt.Fprintln(os.Stderr, "unindexed:", err)
		os.Exit(1)
	}

	execSQL(ctx, scope, "CREATE INDEX idx_posts_author_created IF NOT EXISTS ON posts(authorId, createdAt DESC, id DESC)")
	execSQL(ctx, scope, "DROP INDEX idx_posts_primary_bench IF EXISTS ON posts")

	fmt.Printf("\n=== Couchbase SQL++ ListByAuthor (%d docs, 20 runs avg) ===\n", *numPosts)
	fmt.Printf("Without secondary index (Primary Scan): %v\n", withoutAvg.Round(time.Microsecond))
	fmt.Printf("With idx_posts_author_created:          %v\n", withAvg.Round(time.Microsecond))
}

func measureList(ctx context.Context, repo *repository.CouchbasePostRepository, authorID string, runs int) (time.Duration, error) {
	// Warmup
	if _, _, err := repo.ListByAuthor(ctx, authorID, 20, nil); err != nil {
		return 0, err
	}
	start := time.Now()
	for range runs {
		if _, _, err := repo.ListByAuthor(ctx, authorID, 20, nil); err != nil {
			return 0, err
		}
	}
	return time.Since(start) / time.Duration(runs), nil
}

func execSQL(ctx context.Context, scope *gocb.Scope, stmt string) {
	res, err := scope.Query(stmt, &gocb.QueryOptions{Context: ctx})
	if err != nil {
		fmt.Fprintf(os.Stderr, "sql %q: %v\n", stmt, err)
		return
	}
	_ = res.Close()
}

func envOr(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
