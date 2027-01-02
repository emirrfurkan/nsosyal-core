package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"

	"github.com/emirrfurkan/nsosyal-core/internal/auth"
	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/repository/redisstore"
)

func TestTrendingEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	rc := redisstore.NewFromClient(rdb)

	trending := redisstore.NewTrendingRepository(rc)
	_ = trending.RecordHashtags(context.Background(), []string{"go", "redis"}, time.Now().UTC())
	_ = trending.RecordHashtags(context.Background(), []string{"go"}, time.Now().UTC())

	mgr := auth.NewTokenManager("0123456789abcdef0123456789abcdef", 15*time.Minute)
	tok, _, _, _ := mgr.GenerateAccessToken("u1", model.RoleUser)
	r := NewRouter(NewUserHandler(nil), NewAuthHandler(nil, nil), nil, nil, NewHealthHandler(okPinger{}), mgr, RouterOptions{
		Trending: NewTrendingHandler(trending),
	})

	w := doReq(t, r, http.MethodGet, "/api/v1/trending?window=24h", "", tok)
	if w.Code != 200 {
		t.Fatalf("trending: %d %s", w.Code, w.Body)
	}
	var resp model.TrendingResponse
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Window != "24h" || len(resp.Items) != 2 || resp.Items[0].Tag != "go" || resp.Items[0].Count != 2 {
		t.Fatalf("unexpected trending response: %+v", resp)
	}

	if wBad := doReq(t, r, http.MethodGet, "/api/v1/trending?window=99h", "", tok); wBad.Code != 400 {
		t.Fatalf("invalid window should return 400, got %d", wBad.Code)
	}
}
