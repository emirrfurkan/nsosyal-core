package handler

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
)

// NewRouter wires all routes. Dependencies are injected by the caller.
func NewRouter(users *UserHandler, health *HealthHandler) *gin.Engine {
	r := gin.New()
	r.Use(gin.Logger(), gin.CustomRecovery(func(c *gin.Context, rec any) {
		slog.ErrorContext(c.Request.Context(), "panic recovered", "panic", rec, "path", c.FullPath())
		writeError(c, http.StatusInternalServerError, "internal_error", "an unexpected error occurred")
	}))

	r.GET("/health", health.Health)
	r.GET("/ready", health.Ready)

	v1 := r.Group("/api/v1")
	u := v1.Group("/users")
	u.POST("", users.Create)
	u.GET("", users.List)
	u.GET("/:id", users.Get)
	u.PATCH("/:id", users.Update)
	u.DELETE("/:id", users.Delete)

	r.NoRoute(func(c *gin.Context) {
		writeError(c, http.StatusNotFound, "not_found", "route not found")
	})
	return r
}
