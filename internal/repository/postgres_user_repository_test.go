package repository

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// Integration test against a real PostgreSQL. Runs only when
// TEST_DATABASE_URL is set (CI sets it; locally: `make up` then export it).
func TestPostgresUserRepository(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := NewPostgresPool(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, "TRUNCATE users"); err != nil {
		t.Fatal(err)
	}
	repo := NewPostgresUserRepository(pool)

	u, err := repo.Create(ctx, model.CreateUserInput{Username: "emir", Email: "emir@example.com"})
	if err != nil {
		t.Fatal(err)
	}

	var ce *model.ConflictError
	if _, err := repo.Create(ctx, model.CreateUserInput{Username: "emir", Email: "x@example.com"}); !errors.As(err, &ce) || ce.Field != "username" {
		t.Fatalf("want username conflict, got %v", err)
	}
	if _, err := repo.Create(ctx, model.CreateUserInput{Username: "x", Email: "emir@example.com"}); !errors.As(err, &ce) || ce.Field != "email" {
		t.Fatalf("want email conflict, got %v", err)
	}

	got, err := repo.GetByID(ctx, u.ID)
	if err != nil || got.Username != "emir" {
		t.Fatalf("get: %v %+v", err, got)
	}

	newEmail := "new@example.com"
	upd, err := repo.Update(ctx, u.ID, model.UpdateUserInput{Email: &newEmail})
	if err != nil || upd.Email != newEmail || upd.Username != "emir" {
		t.Fatalf("partial update: %v %+v", err, upd)
	}

	list, err := repo.List(ctx, 10, 0)
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v %d", err, len(list))
	}

	if err := repo.Delete(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetByID(ctx, u.ID); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("want ErrNotFound after delete, got %v", err)
	}
	if err := repo.Delete(ctx, u.ID); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("want ErrNotFound on second delete, got %v", err)
	}
}
