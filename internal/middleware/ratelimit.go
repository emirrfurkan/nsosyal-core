package middleware

import (
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/emirrfurkan/nsosyal-core/internal/repository/redisstore"
)

// RateLimit enforces a per-subject, per-route rate limit using key `rl:{userId|IP}:{route}`.
// It emits X-RateLimit-Limit and X-RateLimit-Remaining on every response, and
// 429 Too Many Requests + Retry-After when the quota is exceeded.
func RateLimit(limiter redisstore.RateLimiter, routeTag string, limit int, window time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		if limiter == nil || limit <= 0 || window <= 0 {
			c.Next()
			return
		}

		subject := c.ClientIP()
		if claims, ok := ClaimsFromContext(c); ok && claims.UserID != "" {
			subject = claims.UserID
		}
		key := fmt.Sprintf("rl:%s:%s", subject, routeTag)

		res, err := limiter.Allow(c.Request.Context(), key, limit, window)
		if err != nil {
			// Fail open on transient Redis outage so legitimate traffic isn't dropped.
			slog.WarnContext(c.Request.Context(), "rate limiter error; allowing request", "key", key, "err", err)
			c.Next()
			return
		}

		c.Header("X-RateLimit-Limit", strconv.Itoa(res.Limit))
		c.Header("X-RateLimit-Remaining", strconv.Itoa(res.Remaining))

		if !res.Allowed {
			retrySec := max(int(math.Ceil(res.RetryAfter.Seconds())), 1)
			c.Header("Retry-After", strconv.Itoa(retrySec))
			abortJSON(c, http.StatusTooManyRequests, "rate_limit_exceeded", "too many requests, please retry later")
			return
		}
		c.Next()
	}
}
