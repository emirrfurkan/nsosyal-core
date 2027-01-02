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

func TestFeedEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	rc := redisstore.NewFromClient(rdb)

	userRepo := repository.NewMemoryUserRepository()
	refreshRepo := repository.NewMemoryRefreshTokenRepository()
	followRepo := repository.NewMemoryFollowRepository(userRepo)
	postRepo := repository.NewMemoryPostRepository()
	commentRepo := repository.NewMemoryCommentRepository()
	feedRepo := redisstore.NewFeedRepository(rc)
	likeRepo := redisstore.NewLikeRepository(rc)
	mgr := auth.NewTokenManager("0123456789abcdef0123456789abcdef", 15*time.Minute)

	userSvc := service.NewUserService(userRepo, bcrypt.MinCost)
	authSvc := service.NewAuthService(userRepo, refreshRepo, mgr, 7*24*time.Hour, bcrypt.MinCost)
	followSvc := service.NewFollowService(followRepo, userRepo)
	feedSvc := service.NewFeedService(feedRepo, followRepo, postRepo, likeRepo)
	postSvc := service.NewPostService(postRepo, commentRepo, userRepo).WithLikes(likeRepo).WithPublisher(feedSvc)

	r := NewRouter(
		NewUserHandler(userSvc),
		NewAuthHandler(authSvc, userSvc),
		NewFollowHandler(followSvc),
		NewPostHandler(postSvc),
		NewHealthHandler(okPinger{}, rc),
		mgr,
		RouterOptions{Feed: NewFeedHandler(feedSvc)},
	)

	w1 := doReq(t, r, http.MethodPost, "/api/v1/auth/register", `{"username":"alice","email":"a@x.com","password":"password123"}`, "")
	w2 := doReq(t, r, http.MethodPost, "/api/v1/auth/register", `{"username":"bob","email":"b@x.com","password":"password123"}`, "")
	var alice, bob model.User
	_ = json.Unmarshal(w1.Body.Bytes(), &alice)
	_ = json.Unmarshal(w2.Body.Bytes(), &bob)

	aliceTok, _, _, _ := mgr.GenerateAccessToken(alice.ID, model.RoleUser)
	bobTok, _, _, _ := mgr.GenerateAccessToken(bob.ID, model.RoleUser)

	// bob follows alice, alice posts
	_ = doReq(t, r, http.MethodPost, "/api/v1/users/"+alice.ID+"/follow", "", bobTok)
	_ = doReq(t, r, http.MethodPost, "/api/v1/posts", `{"text":"Hello feed #go"}`, aliceTok)

	// GET /api/v1/feed for bob returns alice's post with next_cursor=null
	wFeed := doReq(t, r, http.MethodGet, "/api/v1/feed?limit=10", "", bobTok)
	if wFeed.Code != 200 {
		t.Fatalf("get feed: %d %s", wFeed.Code, wFeed.Body)
	}
	var page model.PostPage
	_ = json.Unmarshal(wFeed.Body.Bytes(), &page)
	if len(page.Items) != 1 || page.Items[0].Text != "Hello feed #go" || page.NextCursor != nil {
		t.Fatalf("unexpected feed response: %+v", page)
	}

	// Bad cursor -> 400
	if w := doReq(t, r, http.MethodGet, "/api/v1/feed?cursor=bad!!!", "", bobTok); w.Code != 400 {
		t.Fatalf("bad cursor: %d", w.Code)
	}
}
