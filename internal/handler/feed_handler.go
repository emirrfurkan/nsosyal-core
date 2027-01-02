package handler

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/emirrfurkan/nsosyal-core/internal/middleware"
	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// FeedService is the behaviour required by the feed HTTP handler.
type FeedService interface {
	GetFeed(ctx context.Context, userID string, limit int, cursorStr string) (*model.PostPage, error)
}

type FeedHandler struct {
	svc FeedService
}

func NewFeedHandler(svc FeedService) *FeedHandler {
	return &FeedHandler{svc: svc}
}

func (h *FeedHandler) GetFeed(c *gin.Context) {
	claims, ok := middleware.ClaimsFromContext(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	limit, ok := queryInt(c, "limit", 0)
	if !ok {
		return
	}
	page, err := h.svc.GetFeed(c.Request.Context(), claims.UserID, limit, c.Query("cursor"))
	if err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}
