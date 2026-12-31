package service

import (
	"context"
	"errors"
	"testing"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/repository"
)

func ptr[T any](v T) *T { return &v }

func newService(t *testing.T) (*UserService, *model.User) {
	t.Helper()
	svc := NewUserService(repository.NewMemoryUserRepository())
	u, err := svc.Create(context.Background(), model.CreateUserInput{Username: "emir", Email: "emir@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	return svc, u
}

func assertErr(t *testing.T, err error, want string) {
	t.Helper()
	var ve *model.ValidationError
	var ce *model.ConflictError
	switch want {
	case "":
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	case "validation":
		if !errors.As(err, &ve) {
			t.Fatalf("want ValidationError, got %v", err)
		}
	case "not_found":
		if !errors.Is(err, model.ErrNotFound) {
			t.Fatalf("want ErrNotFound, got %v", err)
		}
	default: // conflict:<field>
		if !errors.As(err, &ce) || "conflict:"+ce.Field != want {
			t.Fatalf("want %s, got %v", want, err)
		}
	}
}

func TestCreate(t *testing.T) {
	tests := []struct {
		name     string
		in       model.CreateUserInput
		want     string
		wantUser string
	}{
		{"success normalizes", model.CreateUserInput{Username: "  Furkan_1 ", Email: " F@Example.com"}, "", "furkan_1"},
		{"duplicate username", model.CreateUserInput{Username: "EMIR", Email: "other@example.com"}, "conflict:username", ""},
		{"duplicate email", model.CreateUserInput{Username: "other", Email: "Emir@Example.com"}, "conflict:email", ""},
		{"short username", model.CreateUserInput{Username: "ab", Email: "a@b.co"}, "validation", ""},
		{"bad chars", model.CreateUserInput{Username: "bad-name", Email: "a@b.co"}, "validation", ""},
		{"bad email", model.CreateUserInput{Username: "valid", Email: "not-an-email"}, "validation", ""},
		{"display-name email rejected", model.CreateUserInput{Username: "valid", Email: "Bob <bob@x.com>"}, "validation", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, _ := newService(t)
			u, err := svc.Create(context.Background(), tc.in)
			assertErr(t, err, tc.want)
			if tc.wantUser != "" && u.Username != tc.wantUser {
				t.Fatalf("username = %q, want %q", u.Username, tc.wantUser)
			}
		})
	}
}

func TestGet(t *testing.T) {
	svc, existing := newService(t)
	tests := []struct {
		name string
		id   string
		want string
	}{
		{"found", existing.ID, ""},
		{"unknown uuid", "6f1c1a7e-3a59-4c3e-9a51-0d2b1f1e2a3b", "not_found"},
		{"malformed id", "123", "not_found"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.Get(context.Background(), tc.id)
			assertErr(t, err, tc.want)
		})
	}
}

func TestUpdate(t *testing.T) {
	tests := []struct {
		name string
		in   model.UpdateUserInput
		want string
	}{
		{"change email", model.UpdateUserInput{Email: ptr("new@example.com")}, ""},
		{"same username is fine", model.UpdateUserInput{Username: ptr("emir")}, ""},
		{"empty body", model.UpdateUserInput{}, "validation"},
		{"invalid username", model.UpdateUserInput{Username: ptr("x")}, "validation"},
		{"taken username", model.UpdateUserInput{Username: ptr("taken")}, "conflict:username"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, u := newService(t)
			if _, err := svc.Create(context.Background(), model.CreateUserInput{Username: "taken", Email: "t@example.com"}); err != nil {
				t.Fatal(err)
			}
			_, err := svc.Update(context.Background(), u.ID, tc.in)
			assertErr(t, err, tc.want)
		})
	}

	t.Run("not found", func(t *testing.T) {
		svc, _ := newService(t)
		_, err := svc.Update(context.Background(), "6f1c1a7e-3a59-4c3e-9a51-0d2b1f1e2a3b", model.UpdateUserInput{Email: ptr("a@b.co")})
		assertErr(t, err, "not_found")
	})
}

func TestDelete(t *testing.T) {
	svc, u := newService(t)
	assertErr(t, svc.Delete(context.Background(), u.ID), "")
	assertErr(t, svc.Delete(context.Background(), u.ID), "not_found")
	assertErr(t, svc.Delete(context.Background(), "nope"), "not_found")
}

type spyRepo struct {
	repository.UserRepository
	limit, offset int
}

func (s *spyRepo) List(_ context.Context, limit, offset int) ([]model.User, error) {
	s.limit, s.offset = limit, offset
	return nil, nil
}

func TestListClampsPagination(t *testing.T) {
	tests := []struct {
		name                  string
		limit, offset         int
		wantLimit, wantOffset int
	}{
		{"defaults", 0, 0, DefaultListLimit, 0},
		{"negative", -5, -10, DefaultListLimit, 0},
		{"too large", 1000, 3, MaxListLimit, 3},
		{"normal", 10, 20, 10, 20},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			spy := &spyRepo{}
			_, _ = NewUserService(spy).List(context.Background(), tc.limit, tc.offset)
			if spy.limit != tc.wantLimit || spy.offset != tc.wantOffset {
				t.Fatalf("got limit=%d offset=%d, want %d/%d", spy.limit, spy.offset, tc.wantLimit, tc.wantOffset)
			}
		})
	}
}
