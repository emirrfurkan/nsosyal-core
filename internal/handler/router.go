package handler

import (
	"log/slog"
	"net/http"
	"net/http/pprof"
	"time"

	"github.com/gin-gonic/gin"

	swaggerdocs "github.com/emirrfurkan/nsosyal-core/docs/swagger"
	"github.com/emirrfurkan/nsosyal-core/internal/middleware"
	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/repository/redisstore"
)

// RouterOptions configures optional cross-cutting middleware and handlers.
type RouterOptions struct {
	Feed             *FeedHandler
	Trending         *TrendingHandler
	Blacklist        middleware.TokenBlacklist
	Limiter          redisstore.RateLimiter
	RateLimitGeneral int
	RateLimitLogin   int
	RateLimitWindow  time.Duration
	EnablePprof      bool
}

// NewRouter wires all routes. Dependencies are injected by the caller.
func NewRouter(
	users *UserHandler,
	authHandler *AuthHandler,
	follows *FollowHandler,
	posts *PostHandler,
	health *HealthHandler,
	verifier middleware.TokenVerifier,
	opts ...RouterOptions,
) *gin.Engine {
	var opt RouterOptions
	if len(opts) > 0 {
		opt = opts[0]
	}

	r := gin.New()
	r.Use(
		middleware.RequestID(),
		middleware.StructuredLogger(),
		gin.CustomRecovery(func(c *gin.Context, rec any) {
			slog.ErrorContext(c.Request.Context(), "panic_recovered",
				"request_id", middleware.RequestIDFromContext(c.Request.Context()),
				"panic", rec,
				"path", c.FullPath(),
			)
			writeError(c, http.StatusInternalServerError, "internal_error", "an unexpected error occurred")
		}),
	)

	r.GET("/health", health.Health)
	r.GET("/ready", health.Ready)

	// OpenAPI / Swagger UI (with Bearer Authorize button)
	r.GET("/swagger/index.html", func(c *gin.Context) {
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(swaggerdocs.IndexHTML))
	})
	r.GET("/swagger/openapi.yaml", func(c *gin.Context) {
		c.Data(http.StatusOK, "application/yaml; charset=utf-8", swaggerdocs.OpenAPISpec)
	})

	// Optional runtime profiling (disabled by default; enable via ENABLE_PPROF=true)
	if opt.EnablePprof {
		dbg := r.Group("/debug/pprof")
		dbg.GET("/", gin.WrapF(pprof.Index))
		dbg.GET("/cmdline", gin.WrapF(pprof.Cmdline))
		dbg.GET("/profile", gin.WrapF(pprof.Profile))
		dbg.GET("/symbol", gin.WrapF(pprof.Symbol))
		dbg.GET("/trace", gin.WrapF(pprof.Trace))
		dbg.GET("/:name", gin.WrapF(pprof.Index))
	}

	v1 := r.Group("/api/v1")

	// Public authentication routes (login has a stricter rate limit)
	authGroup := v1.Group("/auth")
	authGroup.POST("/register", middleware.RateLimit(opt.Limiter, "register", opt.RateLimitGeneral, opt.RateLimitWindow), authHandler.Register)
	authGroup.POST("/login", middleware.RateLimit(opt.Limiter, "login", opt.RateLimitLogin, opt.RateLimitWindow), authHandler.Login)
	authGroup.POST("/refresh", middleware.RateLimit(opt.Limiter, "refresh", opt.RateLimitGeneral, opt.RateLimitWindow), authHandler.Refresh)
	authGroup.POST("/logout", authHandler.Logout)

	// Authenticated routes (with JWT logout blacklist + per-user sliding-window rate limit)
	authed := v1.Group("",
		middleware.Authenticate(verifier, opt.Blacklist),
		middleware.RateLimit(opt.Limiter, "api", opt.RateLimitGeneral, opt.RateLimitWindow),
	)
	authed.GET("/auth/me", authHandler.Me)

	u := authed.Group("/users")
	u.POST("", middleware.RequireRole(model.RoleAdmin), users.Create)
	u.GET("", users.List)
	u.GET("/:id", users.Get)
	u.PATCH("/:id", users.Update)
	u.DELETE("/:id", users.Delete)

	if follows != nil {
		u.POST("/:id/follow", follows.Follow)
		u.DELETE("/:id/follow", follows.Unfollow)
		u.GET("/:id/followers", follows.Followers)
		u.GET("/:id/following", follows.Following)
	}

	if posts != nil {
		u.GET("/:id/posts", posts.ListUserPosts)
		p := authed.Group("/posts")
		p.POST("", posts.CreatePost)
		p.GET("/:id", posts.GetPost)
		p.DELETE("/:id", posts.DeletePost)
		p.POST("/:id/like", posts.LikePost)
		p.DELETE("/:id/like", posts.UnlikePost)
		p.POST("/:id/comments", posts.CreateComment)
		p.GET("/:id/comments", posts.ListPostComments)
	}

	if opt.Feed != nil {
		authed.GET("/feed", opt.Feed.GetFeed)
	}

	if opt.Trending != nil {
		authed.GET("/trending", opt.Trending.GetTrending)
	}

	r.NoRoute(func(c *gin.Context) {
		writeError(c, http.StatusNotFound, "not_found", "route not found")
	})
	return r
}
