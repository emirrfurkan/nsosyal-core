package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"

	"github.com/emirrfurkan/nsosyal-core/internal/auth"
	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/repository/redisstore"
)

func TestRateLimitMiddlewareAndBlacklist(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	rc := redisstore.NewFromClient(rdb)

	limiter := redisstore.NewSlidingWindowLimiter(rc)
	bl := redisstore.NewTokenBlacklist(rc)
	mgr := auth.NewTokenManager("0123456789abcdef0123456789abcdef", 15*time.Minute)

	r := gin.New()
	r.POST("/login", RateLimit(limiter, "login", 2, time.Minute), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	r.GET("/me", Authenticate(mgr, bl), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	// 1. Sliding window rate limit: 2 allowed, 3rd returns 429 + Retry-After + X-RateLimit-Remaining
	for i := range 2 {
		req := httptest.NewRequest(http.MethodPost, "/login", nil)
		req.RemoteAddr = "203.0.113.10:1234"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("req %d status = %d, want 200", i, w.Code)
		}
		if w.Header().Get("X-RateLimit-Limit") != "2" {
			t.Fatalf("missing X-RateLimit-Limit header: %q", w.Header().Get("X-RateLimit-Limit"))
		}
	}
	req3 := httptest.NewRequest(http.MethodPost, "/login", nil)
	req3.RemoteAddr = "203.0.113.10:1234"
	w3 := httptest.NewRecorder()
	r.ServeHTTP(w3, req3)
	if w3.Code != http.StatusTooManyRequests {
		t.Fatalf("3rd req status = %d, want 429", w3.Code)
	}
	if w3.Header().Get("Retry-After") == "" || w3.Header().Get("X-RateLimit-Remaining") != "0" {
		t.Fatalf("missing rate-limit headers on 429: Retry-After=%q Remaining=%q",
			w3.Header().Get("Retry-After"), w3.Header().Get("X-RateLimit-Remaining"))
	}

	// 2. Logout blacklist: valid JWT succeeds, after revoking jti it returns 401
	tok, jti, _, err := mgr.GenerateAccessToken("user-1", model.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	reqOK := httptest.NewRequest(http.MethodGet, "/me", nil)
	reqOK.Header.Set("Authorization", "Bearer "+tok)
	wOK := httptest.NewRecorder()
	r.ServeHTTP(wOK, reqOK)
	if wOK.Code != http.StatusOK {
		t.Fatalf("before blacklist: status = %d, want 200", wOK.Code)
	}

	if err := bl.Revoke(context.Background(), jti, 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	reqRev := httptest.NewRequest(http.MethodGet, "/me", nil)
	reqRev.Header.Set("Authorization", "Bearer "+tok)
	wRev := httptest.NewRecorder()
	r.ServeHTTP(wRev, reqRev)
	if wRev.Code != http.StatusUnauthorized {
		t.Fatalf("after blacklist: status = %d, want 401", wRev.Code)
	}
}
