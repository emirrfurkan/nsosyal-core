package handler

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"

	"github.com/emirrfurkan/nsosyal-core/internal/middleware"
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

// handleBindError maps JSON syntax errors to 400 and struct-tag validation errors to 422.
func handleBindError(c *gin.Context, err error) {
	var vErrs validator.ValidationErrors
	if errors.As(err, &vErrs) {
		msgs := make([]string, 0, len(vErrs))
		for _, fe := range vErrs {
			field := strings.ToLower(fe.Field())
			switch fe.Tag() {
			case "required":
				msgs = append(msgs, fmt.Sprintf("%s is required", field))
			case "email":
				msgs = append(msgs, fmt.Sprintf("%s must be a valid email address", field))
			case "min":
				msgs = append(msgs, fmt.Sprintf("%s must be at least %s characters", field, fe.Param()))
			case "max":
				msgs = append(msgs, fmt.Sprintf("%s must be at most %s characters", field, fe.Param()))
			case "oneof":
				msgs = append(msgs, fmt.Sprintf("%s must be one of: %s", field, fe.Param()))
			default:
				msgs = append(msgs, fmt.Sprintf("%s failed %s validation", field, fe.Tag()))
			}
		}
		writeError(c, http.StatusUnprocessableEntity, "validation_error", strings.Join(msgs, "; "))
		return
	}
	writeError(c, http.StatusBadRequest, "invalid_json", "request body must be valid JSON")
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
	case errors.Is(err, model.ErrInvalidCredentials):
		writeError(c, http.StatusUnauthorized, "invalid_credentials", "invalid credentials")
	case errors.Is(err, model.ErrTokenReused):
		writeError(c, http.StatusUnauthorized, "token_revoked", "refresh token has been revoked")
	case errors.Is(err, model.ErrUnauthorized), errors.Is(err, model.ErrInvalidToken):
		writeError(c, http.StatusUnauthorized, "unauthorized", "invalid or expired token")
	case errors.Is(err, model.ErrForbidden):
		writeError(c, http.StatusForbidden, "forbidden", "insufficient permissions")
	case errors.Is(err, model.ErrSelfFollow):
		writeError(c, http.StatusBadRequest, "self_follow", err.Error())
	case errors.Is(err, model.ErrInvalidCursor):
		writeError(c, http.StatusBadRequest, "invalid_cursor", err.Error())
	case errors.Is(err, model.ErrAlreadyFollowing):
		writeError(c, http.StatusConflict, "already_following", err.Error())
	case errors.Is(err, model.ErrNotFound):
		writeError(c, http.StatusNotFound, "not_found", "resource not found")
	default:
		slog.ErrorContext(c.Request.Context(), "internal_error",
			"request_id", middleware.RequestIDFromContext(c.Request.Context()),
			"err", err,
			"method", c.Request.Method,
			"path", c.FullPath(),
		)
		writeError(c, http.StatusInternalServerError, "internal_error", "an unexpected error occurred")
	}
}
