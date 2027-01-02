package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"github.com/emirrfurkan/nsosyal-core/internal/auth"
	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/repository"
	"github.com/emirrfurkan/nsosyal-core/internal/service"
)

type okPinger struct{ err error }

func (p okPinger) Ping(context.Context) error { return p.err }

type testEnv struct {
	router  *gin.Engine
	users   *repository.MemoryUserRepository
	mgr     *auth.TokenManager
	clockAt *time.Time
}

func newTestEnv() *testEnv {
	gin.SetMode(gin.TestMode)
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	userRepo := repository.NewMemoryUserRepository()
	refreshRepo := repository.NewMemoryRefreshTokenRepository()
	followRepo := repository.NewMemoryFollowRepository(userRepo)
	postRepo := repository.NewMemoryPostRepository()
	commentRepo := repository.NewMemoryCommentRepository()
	mgr := auth.NewTokenManager("0123456789abcdef0123456789abcdef", 15*time.Minute).WithClock(clock)
	userSvc := service.NewUserService(userRepo, bcrypt.MinCost)
	authSvc := service.NewAuthService(userRepo, refreshRepo, mgr, 7*24*time.Hour, bcrypt.MinCost).WithClock(clock)
	followSvc := service.NewFollowService(followRepo, userRepo)
	postSvc := service.NewPostService(postRepo, commentRepo, userRepo)

	r := NewRouter(
		NewUserHandler(userSvc),
		NewAuthHandler(authSvc, userSvc),
		NewFollowHandler(followSvc),
		NewPostHandler(postSvc),
		NewHealthHandler(okPinger{}),
		mgr,
	)
	return &testEnv{router: r, users: userRepo, mgr: mgr, clockAt: &now}
}

func doReq(t *testing.T, r http.Handler, method, path, body, bearer string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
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
	gin.SetMode(gin.TestMode)
	mgr := auth.NewTokenManager("0123456789abcdef0123456789abcdef", 15*time.Minute)
	r := NewRouter(NewUserHandler(nil), NewAuthHandler(nil, nil), nil, nil, NewHealthHandler(okPinger{}), mgr)
	if w := doReq(t, r, http.MethodGet, "/health", "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"ok"`) {
		t.Fatalf("health: %d %s", w.Code, w.Body)
	}
	if w := doReq(t, r, http.MethodGet, "/ready", "", ""); w.Code != 200 {
		t.Fatalf("ready: %d", w.Code)
	}
	r = NewRouter(NewUserHandler(nil), NewAuthHandler(nil, nil), nil, nil, NewHealthHandler(okPinger{err: errors.New("down")}), mgr)
	if w := doReq(t, r, http.MethodGet, "/ready", "", ""); w.Code != 503 {
		t.Fatalf("ready with db down: %d", w.Code)
	}
}

func TestAuthFlowAndRBAC(t *testing.T) {
	env := newTestEnv()

	// 1. Register user1 & user2
	w := doReq(t, env.router, http.MethodPost, "/api/v1/auth/register",
		`{"username":"emir","email":"emir@example.com","password":"password123"}`, "")
	if w.Code != http.StatusCreated {
		t.Fatalf("register: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "password") {
		t.Fatalf("password must never be returned: %s", w.Body)
	}
	var user1 model.User
	_ = json.Unmarshal(w.Body.Bytes(), &user1)

	w = doReq(t, env.router, http.MethodPost, "/api/v1/auth/register",
		`{"username":"ayse","email":"ayse@example.com","password":"password123"}`, "")
	if w.Code != http.StatusCreated {
		t.Fatalf("register user2: %d %s", w.Code, w.Body)
	}
	var user2 model.User
	_ = json.Unmarshal(w.Body.Bytes(), &user2)

	// 2. Wrong password vs wrong user produce identical 401 response
	wWrongPass := doReq(t, env.router, http.MethodPost, "/api/v1/auth/login",
		`{"email":"emir@example.com","password":"wrongpassword"}`, "")
	wWrongUser := doReq(t, env.router, http.MethodPost, "/api/v1/auth/login",
		`{"email":"nobody@example.com","password":"wrongpassword"}`, "")
	if wWrongPass.Code != 401 || wWrongUser.Code != 401 || wWrongPass.Body.String() != wWrongUser.Body.String() {
		t.Fatalf("expected identical 401 responses: %d %s vs %d %s",
			wWrongPass.Code, wWrongPass.Body, wWrongUser.Code, wWrongUser.Body)
	}

	// 3. Login user1
	w = doReq(t, env.router, http.MethodPost, "/api/v1/auth/login",
		`{"email":"emir@example.com","password":"password123"}`, "")
	if w.Code != 200 {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	var toks1 model.AuthTokens
	_ = json.Unmarshal(w.Body.Bytes(), &toks1)

	// 4. Protected endpoints: no token (401), tampered sig (401), valid token (200)
	if w := doReq(t, env.router, http.MethodGet, "/api/v1/auth/me", "", ""); w.Code != 401 {
		t.Fatalf("me without token: %d", w.Code)
	}
	parts := strings.Split(toks1.AccessToken, ".")
	if w := doReq(t, env.router, http.MethodGet, "/api/v1/auth/me", "", parts[0]+"."+parts[1]+".bad"); w.Code != 401 {
		t.Fatalf("me tampered token: %d", w.Code)
	}
	if w := doReq(t, env.router, http.MethodGet, "/api/v1/auth/me", "", toks1.AccessToken); w.Code != 200 {
		t.Fatalf("me valid token: %d %s", w.Code, w.Body)
	}

	// 5. Ownership & RBAC
	// user1 can PATCH own profile
	if w := doReq(t, env.router, http.MethodPatch, "/api/v1/users/"+user1.ID, `{"email":"emir2@example.com"}`, toks1.AccessToken); w.Code != 200 {
		t.Fatalf("self patch: %d %s", w.Code, w.Body)
	}
	// user1 CANNOT PATCH or DELETE user2 -> 403
	if w := doReq(t, env.router, http.MethodPatch, "/api/v1/users/"+user2.ID, `{"email":"hacked@example.com"}`, toks1.AccessToken); w.Code != 403 || errorCode(t, w) != "forbidden" {
		t.Fatalf("other patch: %d %s", w.Code, w.Body)
	}
	if w := doReq(t, env.router, http.MethodDelete, "/api/v1/users/"+user2.ID, "", toks1.AccessToken); w.Code != 403 {
		t.Fatalf("other delete: %d", w.Code)
	}
	// user1 CANNOT call admin-only POST /api/v1/users -> 403
	if w := doReq(t, env.router, http.MethodPost, "/api/v1/users",
		`{"username":"newu","email":"newu@example.com","password":"password123"}`, toks1.AccessToken); w.Code != 403 {
		t.Fatalf("non-admin create user: %d %s", w.Code, w.Body)
	}

	// Admin CAN create, patch, and delete any user
	adminTok, _, _, _ := env.mgr.GenerateAccessToken("admin-id", model.RoleAdmin)
	w = doReq(t, env.router, http.MethodPost, "/api/v1/users",
		`{"username":"created_by_admin","email":"cba@example.com","password":"password123","role":"user"}`, adminTok)
	if w.Code != 201 {
		t.Fatalf("admin create user: %d %s", w.Code, w.Body)
	}
	if w := doReq(t, env.router, http.MethodPatch, "/api/v1/users/"+user2.ID, `{"email":"ayse2@example.com"}`, adminTok); w.Code != 200 {
		t.Fatalf("admin patch user2: %d %s", w.Code, w.Body)
	}
	if w := doReq(t, env.router, http.MethodDelete, "/api/v1/users/"+user2.ID, "", adminTok); w.Code != 204 {
		t.Fatalf("admin delete user2: %d", w.Code)
	}

	// 6. Refresh rotation & reuse detection
	w = doReq(t, env.router, http.MethodPost, "/api/v1/auth/refresh",
		`{"refresh_token":"`+toks1.RefreshToken+`"}`, "")
	if w.Code != 200 {
		t.Fatalf("refresh: %d %s", w.Code, w.Body)
	}
	var toks2 model.AuthTokens
	_ = json.Unmarshal(w.Body.Bytes(), &toks2)

	// Reusing toks1 must return 401 AND revoke toks2
	if w := doReq(t, env.router, http.MethodPost, "/api/v1/auth/refresh",
		`{"refresh_token":"`+toks1.RefreshToken+`"}`, ""); w.Code != 401 {
		t.Fatalf("reuse old refresh: %d %s", w.Code, w.Body)
	}
	if w := doReq(t, env.router, http.MethodPost, "/api/v1/auth/refresh",
		`{"refresh_token":"`+toks2.RefreshToken+`"}`, ""); w.Code != 401 {
		t.Fatalf("toks2 should be revoked after reuse: %d %s", w.Code, w.Body)
	}

	// 7. Logout revokes refresh token
	w = doReq(t, env.router, http.MethodPost, "/api/v1/auth/login",
		`{"username":"emir","password":"password123"}`, "")
	var toks3 model.AuthTokens
	_ = json.Unmarshal(w.Body.Bytes(), &toks3)

	if w := doReq(t, env.router, http.MethodPost, "/api/v1/auth/logout",
		`{"refresh_token":"`+toks3.RefreshToken+`"}`, ""); w.Code != 204 {
		t.Fatalf("logout: %d %s", w.Code, w.Body)
	}
	if w := doReq(t, env.router, http.MethodPost, "/api/v1/auth/refresh",
		`{"refresh_token":"`+toks3.RefreshToken+`"}`, ""); w.Code != 401 {
		t.Fatalf("refresh after logout: %d", w.Code)
	}

	// 8. Expired access token -> 401
	*env.clockAt = env.clockAt.Add(20 * time.Minute)
	if w := doReq(t, env.router, http.MethodGet, "/api/v1/auth/me", "", toks3.AccessToken); w.Code != 401 {
		t.Fatalf("expired access token: %d", w.Code)
	}
}

func TestValidationAndUserEdgeCases(t *testing.T) {
	env := newTestEnv()
	adminTok, _, _, _ := env.mgr.GenerateAccessToken("admin-id", model.RoleAdmin)

	tests := []struct {
		name, method, path, body, token string
		wantStatus                      int
		wantCode                        string
	}{
		{"register short password", "POST", "/api/v1/auth/register", `{"username":"emir","email":"e@x.com","password":"123"}`, "", 422, "validation_error"},
		{"register bad email", "POST", "/api/v1/auth/register", `{"username":"emir","email":"bad","password":"password123"}`, "", 422, "validation_error"},
		{"register invalid json", "POST", "/api/v1/auth/register", `{bad`, "", 400, "invalid_json"},
		{"get missing", "GET", "/api/v1/users/6f1c1a7e-3a59-4c3e-9a51-0d2b1f1e2a3b", "", adminTok, 404, "not_found"},
		{"list bad limit", "GET", "/api/v1/users?limit=abc", "", adminTok, 400, "invalid_query"},
		{"unknown route", "GET", "/nope", "", "", 404, "not_found"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := doReq(t, env.router, tc.method, tc.path, tc.body, tc.token)
			if w.Code != tc.wantStatus || errorCode(t, w) != tc.wantCode {
				t.Fatalf("got %d (%s), want %d (%s)", w.Code, w.Body.String(), tc.wantStatus, tc.wantCode)
			}
		})
	}
}

type failingService struct{ UserService }

func (failingService) Get(context.Context, string) (*model.User, error) {
	return nil, errors.New("connection refused: secret-host:5432")
}

func TestInternalErrorDoesNotLeakDetails(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mgr := auth.NewTokenManager("0123456789abcdef0123456789abcdef", 15*time.Minute)
	tok, _, _, _ := mgr.GenerateAccessToken("u1", model.RoleUser)
	r := NewRouter(NewUserHandler(failingService{}), NewAuthHandler(nil, failingService{}), nil, nil, NewHealthHandler(okPinger{}), mgr)

	w := doReq(t, r, http.MethodGet, "/api/v1/users/x", "", tok)
	if w.Code != 500 || errorCode(t, w) != "internal_error" {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "secret-host") {
		t.Fatal("internal error details leaked to client")
	}
}
