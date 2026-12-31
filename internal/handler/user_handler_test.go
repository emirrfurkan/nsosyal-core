package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/repository"
	"github.com/emirrfurkan/nsosyal-core/internal/service"
)

type okPinger struct{ err error }

func (p okPinger) Ping(context.Context) error { return p.err }

func newTestRouter(svc UserService, db Pinger) *gin.Engine {
	gin.SetMode(gin.TestMode)
	return NewRouter(NewUserHandler(svc), NewHealthHandler(db))
}

func do(t *testing.T, r http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func errorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var b ErrorBody
	if err := json.Unmarshal(w.Body.Bytes(), &b); err != nil {
		t.Fatalf("body is not an error envelope: %s", w.Body.String())
	}
	return b.Error.Code
}

func TestHealth(t *testing.T) {
	r := newTestRouter(nil, okPinger{})
	if w := do(t, r, http.MethodGet, "/health", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"ok"`) {
		t.Fatalf("health: %d %s", w.Code, w.Body)
	}
	if w := do(t, r, http.MethodGet, "/ready", ""); w.Code != 200 {
		t.Fatalf("ready: %d", w.Code)
	}
	r = newTestRouter(nil, okPinger{err: errors.New("down")})
	if w := do(t, r, http.MethodGet, "/ready", ""); w.Code != 503 {
		t.Fatalf("ready with db down: %d", w.Code)
	}
}

func TestUserEndpoints(t *testing.T) {
	r := newTestRouter(service.NewUserService(repository.NewMemoryUserRepository()), okPinger{})

	w := do(t, r, http.MethodPost, "/api/v1/users", `{"username":"emir","email":"emir@example.com"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	var created model.User
	_ = json.Unmarshal(w.Body.Bytes(), &created)
	if created.ID == "" || w.Header().Get("Location") == "" {
		t.Fatalf("missing id/location: %s", w.Body)
	}

	tests := []struct {
		name, method, path, body string
		wantStatus               int
		wantCode                 string
	}{
		{"duplicate username", "POST", "/api/v1/users", `{"username":"emir","email":"x@example.com"}`, 409, "conflict"},
		{"duplicate email", "POST", "/api/v1/users", `{"username":"other","email":"emir@example.com"}`, 409, "conflict"},
		{"invalid json", "POST", "/api/v1/users", `{bad`, 400, "invalid_json"},
		{"validation", "POST", "/api/v1/users", `{"username":"x","email":"x@example.com"}`, 422, "validation_error"},
		{"get existing", "GET", "/api/v1/users/" + created.ID, "", 200, ""},
		{"get missing", "GET", "/api/v1/users/6f1c1a7e-3a59-4c3e-9a51-0d2b1f1e2a3b", "", 404, "not_found"},
		{"get malformed id", "GET", "/api/v1/users/abc", "", 404, "not_found"},
		{"list", "GET", "/api/v1/users?limit=10&offset=0", "", 200, ""},
		{"list bad limit", "GET", "/api/v1/users?limit=abc", "", 400, "invalid_query"},
		{"patch email", "PATCH", "/api/v1/users/" + created.ID, `{"email":"new@example.com"}`, 200, ""},
		{"patch empty", "PATCH", "/api/v1/users/" + created.ID, `{}`, 422, "validation_error"},
		{"unknown route", "GET", "/nope", "", 404, "not_found"},
		{"delete", "DELETE", "/api/v1/users/" + created.ID, "", 204, ""},
		{"delete again", "DELETE", "/api/v1/users/" + created.ID, "", 404, "not_found"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := do(t, r, tc.method, tc.path, tc.body)
			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (%s)", w.Code, tc.wantStatus, w.Body)
			}
			if tc.wantCode != "" {
				if got := errorCode(t, w); got != tc.wantCode {
					t.Fatalf("code = %q, want %q", got, tc.wantCode)
				}
			}
		})
	}
}

type failingService struct{ UserService }

func (failingService) Get(context.Context, string) (*model.User, error) {
	return nil, errors.New("connection refused: secret-host:5432")
}

func TestInternalErrorDoesNotLeakDetails(t *testing.T) {
	r := newTestRouter(failingService{}, okPinger{})
	w := do(t, r, http.MethodGet, "/api/v1/users/x", "")
	if w.Code != 500 || errorCode(t, w) != "internal_error" {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "secret-host") {
		t.Fatal("internal error details leaked to client")
	}
}
