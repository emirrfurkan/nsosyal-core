package handler

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/emirrfurkan/nsosyal-core/internal/middleware"
	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// NewRouter wires all routes. Dependencies are injected by the caller.
func NewRouter(
	users *UserHandler,
	authHandler *AuthHandler,
	follows *FollowHandler,
	posts *PostHandler,
	health *HealthHandler,
	verifier middleware.TokenVerifier,
) *gin.Engine {
	r := gin.New()
	r.Use(gin.Logger(), gin.CustomRecovery(func(c *gin.Context, rec any) {
		slog.ErrorContext(c.Request.Context(), "panic recovered", "panic", rec, "path", c.FullPath())
		writeError(c, http.StatusInternalServerError, "internal_error", "an unexpected error occurred")
	}))

	r.GET("/health", health.Health)
	r.GET("/ready", health.Ready)

	v1 := r.Group("/api/v1")

	// Public authentication routes
	authGroup := v1.Group("/auth")
	authGroup.POST("/register", authHandler.Register)
	authGroup.POST("/login", authHandler.Login)
	authGroup.POST("/refresh", authHandler.Refresh)
	authGroup.POST("/logout", authHandler.Logout)

	// Authenticated routes
	authed := v1.Group("", middleware.Authenticate(verifier))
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
		p.POST("/:id/comments", posts.CreateComment)
		p.GET("/:id/comments", posts.ListPostComments)
	}

	r.NoRoute(func(c *gin.Context) {
		writeError(c, http.StatusNotFound, "not_found", "route not found")
	})
	return r
}
