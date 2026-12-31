package handler

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// ErrorBody is the single error envelope used by every endpoint:
//
//	{"error": {"code": "...", "message": "..."}}
type ErrorBody struct {
	Error ErrorDetail `json:"error"`
}

type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeError(c *gin.Context, status int, code, message string) {
	c.AbortWithStatusJSON(status, ErrorBody{Error: ErrorDetail{Code: code, Message: message}})
}

// handleError maps domain errors to HTTP responses. Unknown errors are
// logged with full detail but only a generic message reaches the client.
func handleError(c *gin.Context, err error) {
	var ve *model.ValidationError
	var ce *model.ConflictError
	switch {
	case errors.As(err, &ve):
		writeError(c, http.StatusUnprocessableEntity, "validation_error", ve.Error())
	case errors.As(err, &ce):
		writeError(c, http.StatusConflict, "conflict", ce.Error())
	case errors.Is(err, model.ErrNotFound):
		writeError(c, http.StatusNotFound, "not_found", "resource not found")
	default:
		slog.ErrorContext(c.Request.Context(), "internal error",
			"err", err, "method", c.Request.Method, "path", c.FullPath())
		writeError(c, http.StatusInternalServerError, "internal_error", "an unexpected error occurred")
	}
}
