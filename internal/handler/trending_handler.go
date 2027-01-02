package handler

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// TrendingStore is satisfied by *redisstore.TrendingRepository.
type TrendingStore interface {
	TopHashtags(ctx context.Context, hours, limit int) ([]model.TrendingTag, error)
}

type TrendingHandler struct {
	store TrendingStore
}

func NewTrendingHandler(store TrendingStore) *TrendingHandler {
	return &TrendingHandler{store: store}
}

var allowedTrendingWindows = map[string]int{
	"1h":  1,
	"6h":  6,
	"12h": 12,
	"24h": 24,
	"48h": 48,
}

func (h *TrendingHandler) GetTrending(c *gin.Context) {
	window := c.DefaultQuery("window", "24h")
	hours, ok := allowedTrendingWindows[window]
	if !ok {
		writeError(c, http.StatusBadRequest, "invalid_query", "window must be one of: 1h, 6h, 12h, 24h, 48h")
		return
	}
	tags, err := h.store.TopHashtags(c.Request.Context(), hours, 10)
	if err != nil {
		handleError(c, err)
		return
	}
	if tags == nil {
		tags = []model.TrendingTag{}
	}
	c.JSON(http.StatusOK, model.TrendingResponse{Window: window, Items: tags})
}
