package handler

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"

	"github.com/emirrfurkan/nsosyal-core/internal/auth"
	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/repository"
	"github.com/emirrfurkan/nsosyal-core/internal/repository/redisstore"
	"github.com/emirrfurkan/nsosyal-core/internal/service"
)

func TestRedisCacheLikesRateLimitAndLogoutBlacklist(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	rc := redisstore.NewFromClient(rdb)

	cache := redisstore.NewCache(rc, redisstore.CacheOptions{
		Enabled:     true,
		TTL:         5 * time.Minute,
		JitterMax:   10 * time.Second,
		NegativeTTL: 30 * time.Second,
	})
	likes := redisstore.NewLikeRepository(rc)
	bl := redisstore.NewTokenBlacklist(rc)
	limiter := redisstore.NewSlidingWindowLimiter(rc)

	userRepo := repository.NewMemoryUserRepository()
	refreshRepo := repository.NewMemoryRefreshTokenRepository()
	followRepo := repository.NewMemoryFollowRepository(userRepo)
	postRepo := repository.NewMemoryPostRepository()
	commentRepo := repository.NewMemoryCommentRepository()
	mgr := auth.NewTokenManager("0123456789abcdef0123456789abcdef", 15*time.Minute)

	userSvc := service.NewUserService(userRepo, bcrypt.MinCost).WithCache(cache)
	authSvc := service.NewAuthService(userRepo, refreshRepo, mgr, 7*24*time.Hour, bcrypt.MinCost).WithBlacklist(bl)
	followSvc := service.NewFollowService(followRepo, userRepo).WithCache(cache)
	postSvc := service.NewPostService(postRepo, commentRepo, userRepo).WithCache(cache).WithLikes(likes)

	r := NewRouter(
		NewUserHandler(userSvc),
		NewAuthHandler(authSvc, userSvc),
		NewFollowHandler(followSvc),
		NewPostHandler(postSvc),
		NewHealthHandler(okPinger{}, rc),
		mgr,
		RouterOptions{
			Blacklist:        bl,
			Limiter:          limiter,
			RateLimitGeneral: 50,
			RateLimitLogin:   3,
			RateLimitWindow:  time.Minute,
		},
	)

	// 1. Register + login
	wReg := doReq(t, r, http.MethodPost, "/api/v1/auth/register",
		`{"username":"emir","email":"emir@x.com","password":"password123"}`, "")
	var user model.User
	_ = json.Unmarshal(wReg.Body.Bytes(), &user)

	wLog := doReq(t, r, http.MethodPost, "/api/v1/auth/login",
		`{"email":"emir@x.com","password":"password123"}`, "")
	var toks model.AuthTokens
	_ = json.Unmarshal(wLog.Body.Bytes(), &toks)

	// 2. Cache-aside on GET /users/{id} and invalidation on PATCH
	if w := doReq(t, r, http.MethodGet, "/api/v1/users/"+user.ID, "", toks.AccessToken); w.Code != 200 {
		t.Fatalf("get user: %d", w.Code)
	}
	if !mr.Exists(redisstore.UserCacheKey(user.ID)) {
		t.Fatal("expected user to be cached in Redis")
	}
	if w := doReq(t, r, http.MethodPatch, "/api/v1/users/"+user.ID, `{"email":"emir2@x.com"}`, toks.AccessToken); w.Code != 200 {
		t.Fatalf("patch user: %d", w.Code)
	}
	if mr.Exists(redisstore.UserCacheKey(user.ID)) {
		t.Fatal("expected user cache key to be invalidated on PATCH")
	}

	// 3. Post likes (idempotent SADD, SCARD/SISMEMBER on GET, SREM on DELETE)
	wPost := doReq(t, r, http.MethodPost, "/api/v1/posts", `{"text":"Redis #cache"}`, toks.AccessToken)
	var post model.Post
	_ = json.Unmarshal(wPost.Body.Bytes(), &post)

	if w := doReq(t, r, http.MethodPost, "/api/v1/posts/"+post.ID+"/like", "", toks.AccessToken); w.Code != 200 {
		t.Fatalf("like 1: %d %s", w.Code, w.Body)
	}
	if w := doReq(t, r, http.MethodPost, "/api/v1/posts/"+post.ID+"/like", "", toks.AccessToken); w.Code != 200 {
		t.Fatalf("like 2 (idempotent): %d %s", w.Code, w.Body)
	}
	wGet := doReq(t, r, http.MethodGet, "/api/v1/posts/"+post.ID, "", toks.AccessToken)
	var gotPost model.Post
	_ = json.Unmarshal(wGet.Body.Bytes(), &gotPost)
	if gotPost.LikeCount != 1 || !gotPost.LikedByMe {
		t.Fatalf("expected likeCount=1 likedByMe=true, got %+v", gotPost)
	}
	if w := doReq(t, r, http.MethodDelete, "/api/v1/posts/"+post.ID+"/like", "", toks.AccessToken); w.Code != 204 {
		t.Fatalf("unlike: %d", w.Code)
	}
	wGet2 := doReq(t, r, http.MethodGet, "/api/v1/posts/"+post.ID, "", toks.AccessToken)
	_ = json.Unmarshal(wGet2.Body.Bytes(), &gotPost)
	if gotPost.LikeCount != 0 || gotPost.LikedByMe {
		t.Fatalf("after unlike expected 0/false, got %+v", gotPost)
	}

	// 4. Logout blacklists the access token immediately
	if w := doReq(t, r, http.MethodPost, "/api/v1/auth/logout",
		`{"refresh_token":"`+toks.RefreshToken+`"}`, toks.AccessToken); w.Code != 204 {
		t.Fatalf("logout: %d %s", w.Code, w.Body)
	}
	if w := doReq(t, r, http.MethodGet, "/api/v1/auth/me", "", toks.AccessToken); w.Code != 401 || errorCode(t, w) != "token_revoked" {
		t.Fatalf("access token after logout must be 401 token_revoked, got %d %s", w.Code, w.Body)
	}

	// 5. Login rate limit (limit=3; 1 already used above -> 2 more allowed, 4th -> 429)
	_ = doReq(t, r, http.MethodPost, "/api/v1/auth/login", `{"email":"emir2@x.com","password":"wrong"}`, "")
	_ = doReq(t, r, http.MethodPost, "/api/v1/auth/login", `{"email":"emir2@x.com","password":"wrong"}`, "")
	w429 := doReq(t, r, http.MethodPost, "/api/v1/auth/login", `{"email":"emir2@x.com","password":"wrong"}`, "")
	if w429.Code != http.StatusTooManyRequests || w429.Header().Get("Retry-After") == "" {
		t.Fatalf("expected 429 with Retry-After on login flood, got %d %s", w429.Code, w429.Body)
	}
}
