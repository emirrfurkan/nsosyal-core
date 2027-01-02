package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"github.com/emirrfurkan/nsosyal-core/internal/auth"
	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/queue"
	"github.com/emirrfurkan/nsosyal-core/internal/repository"
	"github.com/emirrfurkan/nsosyal-core/internal/repository/redisstore"
	"github.com/emirrfurkan/nsosyal-core/internal/service"
)

func TestSwaggerEndpoints(t *testing.T) {
	env := newTestEnv()
	wHTML := doReq(t, env.router, http.MethodGet, "/swagger/index.html", "", "")
	if wHTML.Code != 200 || !strings.Contains(wHTML.Body.String(), "SwaggerUIBundle") {
		t.Fatalf("swagger index: %d", wHTML.Code)
	}
	wSpec := doReq(t, env.router, http.MethodGet, "/swagger/openapi.yaml", "", "")
	if wSpec.Code != 200 || !strings.Contains(wSpec.Body.String(), "BearerAuth") {
		t.Fatalf("swagger openapi spec: %d", wSpec.Code)
	}
	if wHTML.Header().Get("X-Request-ID") == "" {
		t.Fatal("expected X-Request-ID header on response")
	}
}

// TestFullAuthPostStreamWorkerFeedIntegration runs an end-to-end integration test
// against real PostgreSQL + real Redis (enabled in CI via TEST_DATABASE_URL & TEST_REDIS_ADDR).
func TestFullAuthPostStreamWorkerFeedIntegration(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	redisAddr := os.Getenv("TEST_REDIS_ADDR")
	if dbURL == "" || redisAddr == "" {
		t.Skip("TEST_DATABASE_URL or TEST_REDIS_ADDR not set")
	}

	gin.SetMode(gin.TestMode)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	pool, err := repository.NewPostgresPool(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	rdbClient, err := redisstore.New(ctx, redisstore.Config{Addr: redisAddr})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rdbClient.Close() }()

	if _, err := pool.Exec(ctx, "TRUNCATE follows, refresh_tokens, users CASCADE"); err != nil {
		t.Fatal(err)
	}
	if err := rdbClient.Raw().FlushDB(ctx).Err(); err != nil {
		t.Fatal(err)
	}

	userRepo := repository.NewPostgresUserRepository(pool)
	refreshRepo := repository.NewPostgresRefreshTokenRepository(pool)
	followRepo := repository.NewPostgresFollowRepository(pool)
	postRepo := repository.NewMemoryPostRepository()
	commentRepo := repository.NewMemoryCommentRepository()

	cache := redisstore.NewCache(rdbClient, redisstore.CacheOptions{Enabled: true, TTL: time.Minute})
	likeRepo := redisstore.NewLikeRepository(rdbClient)
	feedRepo := redisstore.NewFeedRepository(rdbClient)
	trendingRepo := redisstore.NewTrendingRepository(rdbClient)
	blacklist := redisstore.NewTokenBlacklist(rdbClient)
	limiter := redisstore.NewSlidingWindowLimiter(rdbClient)
	producer := queue.NewProducer(rdbClient.Raw())
	mgr := auth.NewTokenManager("0123456789abcdef0123456789abcdef", 15*time.Minute)

	userSvc := service.NewUserService(userRepo, bcrypt.MinCost).WithCache(cache)
	authSvc := service.NewAuthService(userRepo, refreshRepo, mgr, 7*24*time.Hour, bcrypt.MinCost).WithBlacklist(blacklist)
	followSvc := service.NewFollowService(followRepo, userRepo).WithCache(cache)
	feedSvc := service.NewFeedService(feedRepo, followRepo, postRepo, likeRepo)
	postSvc := service.NewPostService(postRepo, commentRepo, userRepo).
		WithCache(cache).
		WithLikes(likeRepo).
		WithPublisher(producer)

	// Start real Redis Streams consumer group worker in background
	processor := queue.NewPostCreatedProcessor(rdbClient.Raw(), feedSvc, trendingRepo)
	consumer := queue.NewConsumer(rdbClient.Raw(), processor, queue.ConsumerOptions{
		Concurrency:   2,
		BlockTimeout:  100 * time.Millisecond,
		ClaimIdle:     time.Second,
		ClaimInterval: 500 * time.Millisecond,
	})
	if err := consumer.EnsureGroup(ctx); err != nil {
		t.Fatal(err)
	}
	workerDone := make(chan error, 1)
	go func() { workerDone <- consumer.Run(ctx) }()

	r := NewRouter(
		NewUserHandler(userSvc),
		NewAuthHandler(authSvc, userSvc),
		NewFollowHandler(followSvc),
		NewPostHandler(postSvc),
		NewHealthHandler(pool, rdbClient),
		mgr,
		RouterOptions{
			Feed:             NewFeedHandler(feedSvc),
			Trending:         NewTrendingHandler(trendingRepo),
			Blacklist:        blacklist,
			Limiter:          limiter,
			RateLimitGeneral: 200,
			RateLimitLogin:   20,
			RateLimitWindow:  time.Minute,
		},
	)

	// 1. Register + Login author and follower
	wA := doReq(t, r, http.MethodPost, "/api/v1/auth/register", `{"username":"e2e_author","email":"a@e2e.com","password":"password123"}`, "")
	wB := doReq(t, r, http.MethodPost, "/api/v1/auth/register", `{"username":"e2e_follower","email":"b@e2e.com","password":"password123"}`, "")
	if wA.Code != 201 || wB.Code != 201 {
		t.Fatalf("register failed: %d / %d", wA.Code, wB.Code)
	}
	var author model.User
	_ = json.Unmarshal(wA.Body.Bytes(), &author)

	var tokA, tokB model.AuthTokens
	_ = json.Unmarshal(doReq(t, r, http.MethodPost, "/api/v1/auth/login", `{"email":"a@e2e.com","password":"password123"}`, "").Body.Bytes(), &tokA)
	_ = json.Unmarshal(doReq(t, r, http.MethodPost, "/api/v1/auth/login", `{"email":"b@e2e.com","password":"password123"}`, "").Body.Bytes(), &tokB)

	// 2. Follower follows Author
	if w := doReq(t, r, http.MethodPost, "/api/v1/users/"+author.ID+"/follow", "", tokB.AccessToken); w.Code != 201 {
		t.Fatalf("follow failed: %d %s", w.Code, w.Body)
	}

	// 3. Author posts -> XADD stream:post_created -> Worker fans out + updates trending
	wPost := doReq(t, r, http.MethodPost, "/api/v1/posts", `{"text":"Integration #e2e #streams"}`, tokA.AccessToken)
	if wPost.Code != 201 {
		t.Fatalf("create post: %d %s", wPost.Code, wPost.Body)
	}

	// Poll briefly for async worker completion
	var feedPage model.PostPage
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		wF := doReq(t, r, http.MethodGet, "/api/v1/feed?limit=10", "", tokB.AccessToken)
		_ = json.Unmarshal(wF.Body.Bytes(), &feedPage)
		if len(feedPage.Items) == 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(feedPage.Items) != 1 || feedPage.Items[0].Text != "Integration #e2e #streams" {
		t.Fatalf("worker did not fan out post to follower feed: %+v", feedPage)
	}

	// 4. Trending reflects #e2e and #streams
	wTrend := doReq(t, r, http.MethodGet, "/api/v1/trending?window=24h", "", tokB.AccessToken)
	var trend model.TrendingResponse
	_ = json.Unmarshal(wTrend.Body.Bytes(), &trend)
	if wTrend.Code != 200 || len(trend.Items) != 2 {
		t.Fatalf("trending: %d %+v", wTrend.Code, trend)
	}

	// 5. Logout blacklists access token in real Redis
	if w := doReq(t, r, http.MethodPost, "/api/v1/auth/logout", `{"refresh_token":"`+tokB.RefreshToken+`"}`, tokB.AccessToken); w.Code != 204 {
		t.Fatalf("logout: %d", w.Code)
	}
	if w := doReq(t, r, http.MethodGet, "/api/v1/auth/me", "", tokB.AccessToken); w.Code != 401 {
		t.Fatalf("revoked access token should be 401, got %d", w.Code)
	}

	cancel()
	if err := <-workerDone; err != nil {
		t.Fatalf("worker shutdown error: %v", err)
	}
}
