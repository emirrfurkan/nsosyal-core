package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// Pinger is satisfied by *pgxpool.Pool and *repository.CouchbaseStore.
type Pinger interface {
	Ping(ctx context.Context) error
}

type HealthHandler struct {
	checks []Pinger
}

func NewHealthHandler(checks ...Pinger) *HealthHandler {
	return &HealthHandler{checks: checks}
}

// Health is a liveness probe: the process is up.
func (h *HealthHandler) Health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// Ready is a readiness probe: all registered dependencies are reachable.
func (h *HealthHandler) Ready(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()
	for _, p := range h.checks {
		if p == nil {
			continue
		}
		if err := p.Ping(ctx); err != nil {
			writeError(c, http.StatusServiceUnavailable, "not_ready", "dependency unreachable")
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"status": "ready"})
}
