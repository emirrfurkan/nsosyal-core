package handler

import (
	"context"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// UserService is the behaviour the HTTP layer needs. Declaring it here
// (consumer side) keeps the handler decoupled from the concrete service.
type UserService interface {
	Create(ctx context.Context, in model.CreateUserInput) (*model.User, error)
	Get(ctx context.Context, id string) (*model.User, error)
	List(ctx context.Context, limit, offset int) ([]model.User, error)
	Update(ctx context.Context, id string, in model.UpdateUserInput) (*model.User, error)
	Delete(ctx context.Context, id string) error
}

type UserHandler struct {
	svc UserService
}

func NewUserHandler(svc UserService) *UserHandler {
	return &UserHandler{svc: svc}
}

type createUserRequest struct {
	Username string `json:"username"`
	Email    string `json:"email"`
}

type updateUserRequest struct {
	Username *string `json:"username"`
	Email    *string `json:"email"`
}

type listUsersResponse struct {
	Items  []model.User `json:"items"`
	Limit  int          `json:"limit"`
	Offset int          `json:"offset"`
}

func (h *UserHandler) Create(c *gin.Context) {
	var req createUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "invalid_json", "request body must be valid JSON")
		return
	}
	u, err := h.svc.Create(c.Request.Context(), model.CreateUserInput{Username: req.Username, Email: req.Email})
	if err != nil {
		handleError(c, err)
		return
	}
	c.Header("Location", "/api/v1/users/"+u.ID)
	c.JSON(http.StatusCreated, u)
}

func (h *UserHandler) Get(c *gin.Context) {
	u, err := h.svc.Get(c.Request.Context(), c.Param("id"))
	if err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusOK, u)
}

func (h *UserHandler) List(c *gin.Context) {
	limit, ok := queryInt(c, "limit", 0)
	if !ok {
		return
	}
	offset, ok := queryInt(c, "offset", 0)
	if !ok {
		return
	}
	users, err := h.svc.List(c.Request.Context(), limit, offset)
	if err != nil {
		handleError(c, err)
		return
	}
	if users == nil {
		users = []model.User{}
	}
	c.JSON(http.StatusOK, listUsersResponse{Items: users, Limit: limit, Offset: offset})
}

func (h *UserHandler) Update(c *gin.Context) {
	var req updateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "invalid_json", "request body must be valid JSON")
		return
	}
	u, err := h.svc.Update(c.Request.Context(), c.Param("id"), model.UpdateUserInput{Username: req.Username, Email: req.Email})
	if err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusOK, u)
}

func (h *UserHandler) Delete(c *gin.Context) {
	if err := h.svc.Delete(c.Request.Context(), c.Param("id")); err != nil {
		handleError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// queryInt parses an optional non-negative integer query parameter and
// writes a 400 response when it is malformed.
func queryInt(c *gin.Context, key string, fallback int) (int, bool) {
	raw := c.Query(key)
	if raw == "" {
		return fallback, true
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 {
		writeError(c, http.StatusBadRequest, "invalid_query", key+" must be a non-negative integer")
		return 0, false
	}
	return v, true
}
