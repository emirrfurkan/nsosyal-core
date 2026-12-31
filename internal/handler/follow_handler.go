package handler

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/emirrfurkan/nsosyal-core/internal/middleware"
	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// FollowService is the behaviour required by follow HTTP handlers.
type FollowService interface {
	Follow(ctx context.Context, followerID, followeeID string) (*model.Follow, error)
	Unfollow(ctx context.Context, followerID, followeeID string) error
	ListFollowers(ctx context.Context, userID string, limit int, cursorStr string) (*model.FollowPage, error)
	ListFollowing(ctx context.Context, userID string, limit int, cursorStr string) (*model.FollowPage, error)
}

type FollowHandler struct {
	svc FollowService
}

func NewFollowHandler(svc FollowService) *FollowHandler {
	return &FollowHandler{svc: svc}
}

func (h *FollowHandler) Follow(c *gin.Context) {
	claims, ok := middleware.ClaimsFromContext(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	f, err := h.svc.Follow(c.Request.Context(), claims.UserID, c.Param("id"))
	if err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusCreated, f)
}

func (h *FollowHandler) Unfollow(c *gin.Context) {
	claims, ok := middleware.ClaimsFromContext(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	if err := h.svc.Unfollow(c.Request.Context(), claims.UserID, c.Param("id")); err != nil {
		handleError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *FollowHandler) Followers(c *gin.Context) {
	limit, ok := queryInt(c, "limit", 0)
	if !ok {
		return
	}
	page, err := h.svc.ListFollowers(c.Request.Context(), c.Param("id"), limit, c.Query("cursor"))
	if err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}

func (h *FollowHandler) Following(c *gin.Context) {
	limit, ok := queryInt(c, "limit", 0)
	if !ok {
		return
	}
	page, err := h.svc.ListFollowing(c.Request.Context(), c.Param("id"), limit, c.Query("cursor"))
	if err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}
