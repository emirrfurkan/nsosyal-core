package service

import (
	"context"
	"errors"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/repository"
)

func ptr[T any](v T) *T { return &v }

func newService(t *testing.T) (*UserService, *model.User) {
	t.Helper()
	svc := NewUserService(repository.NewMemoryUserRepository(), bcrypt.MinCost)
	u, err := svc.Create(context.Background(), model.CreateUserInput{
		Username: "emir",
		Email:    "emir@example.com",
		Password: "password123",
	})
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
	case "forbidden":
		if !errors.Is(err, model.ErrForbidden) {
			t.Fatalf("want ErrForbidden, got %v", err)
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
		{"success normalizes", model.CreateUserInput{Username: "  Furkan_1 ", Email: " F@Example.com", Password: "password123"}, "", "furkan_1"},
		{"duplicate username", model.CreateUserInput{Username: "EMIR", Email: "other@example.com", Password: "password123"}, "conflict:username", ""},
		{"duplicate email", model.CreateUserInput{Username: "other", Email: "Emir@Example.com", Password: "password123"}, "conflict:email", ""},
		{"short username", model.CreateUserInput{Username: "ab", Email: "a@b.co", Password: "password123"}, "validation", ""},
		{"bad chars", model.CreateUserInput{Username: "bad-name", Email: "a@b.co", Password: "password123"}, "validation", ""},
		{"bad email", model.CreateUserInput{Username: "valid", Email: "not-an-email", Password: "password123"}, "validation", ""},
		{"display-name email rejected", model.CreateUserInput{Username: "valid", Email: "Bob <bob@x.com>", Password: "password123"}, "validation", ""},
		{"short password", model.CreateUserInput{Username: "valid", Email: "a@b.co", Password: "123"}, "validation", ""},
		{"invalid role", model.CreateUserInput{Username: "valid", Email: "a@b.co", Password: "password123", Role: "superadmin"}, "validation", ""},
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
			if _, err := svc.Create(context.Background(), model.CreateUserInput{Username: "taken", Email: "t@example.com", Password: "password123"}); err != nil {
				t.Fatal(err)
			}
			selfActor := &model.AuthClaims{UserID: u.ID, Role: model.RoleUser}
			_, err := svc.Update(context.Background(), selfActor, u.ID, tc.in)
			assertErr(t, err, tc.want)
		})
	}

	t.Run("other user forbidden", func(t *testing.T) {
		svc, u := newService(t)
		otherActor := &model.AuthClaims{UserID: "other-id", Role: model.RoleUser}
		_, err := svc.Update(context.Background(), otherActor, u.ID, model.UpdateUserInput{Email: ptr("a@b.co")})
		assertErr(t, err, "forbidden")
	})

	t.Run("admin can update any user", func(t *testing.T) {
		svc, u := newService(t)
		admin := &model.AuthClaims{UserID: "admin-id", Role: model.RoleAdmin}
		_, err := svc.Update(context.Background(), admin, u.ID, model.UpdateUserInput{Email: ptr("admin@b.co")})
		assertErr(t, err, "")
	})

	t.Run("not found", func(t *testing.T) {
		svc, _ := newService(t)
		admin := &model.AuthClaims{UserID: "admin-id", Role: model.RoleAdmin}
		_, err := svc.Update(context.Background(), admin, "6f1c1a7e-3a59-4c3e-9a51-0d2b1f1e2a3b", model.UpdateUserInput{Email: ptr("a@b.co")})
		assertErr(t, err, "not_found")
	})
}

func TestDelete(t *testing.T) {
	svc, u := newService(t)
	other := &model.AuthClaims{UserID: "other-id", Role: model.RoleUser}
	self := &model.AuthClaims{UserID: u.ID, Role: model.RoleUser}
	admin := &model.AuthClaims{UserID: "admin-id", Role: model.RoleAdmin}

	assertErr(t, svc.Delete(context.Background(), other, u.ID), "forbidden")
	assertErr(t, svc.Delete(context.Background(), self, u.ID), "")
	assertErr(t, svc.Delete(context.Background(), self, u.ID), "not_found")
	assertErr(t, svc.Delete(context.Background(), admin, "nope"), "not_found")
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
