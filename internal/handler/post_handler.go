package handler

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/emirrfurkan/nsosyal-core/internal/middleware"
	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// PostService is the behaviour required by post & comment HTTP handlers.
type PostService interface {
	CreatePost(ctx context.Context, in model.CreatePostInput) (*model.Post, error)
	GetPost(ctx context.Context, id string, viewerID ...string) (*model.Post, error)
	DeletePost(ctx context.Context, actor *model.AuthClaims, id string) error
	LikePost(ctx context.Context, postID, userID string) (int64, error)
	UnlikePost(ctx context.Context, postID, userID string) error
	ListUserPosts(ctx context.Context, userID string, limit int, cursorStr string, viewerID ...string) (*model.PostPage, error)
	CreateComment(ctx context.Context, in model.CreateCommentInput) (*model.Comment, error)
	ListPostComments(ctx context.Context, postID string, limit int, cursorStr string) (*model.CommentPage, error)
}

type PostHandler struct {
	svc PostService
}

func NewPostHandler(svc PostService) *PostHandler {
	return &PostHandler{svc: svc}
}

type createPostRequest struct {
	Text string `json:"text" binding:"required"`
}

type createCommentRequest struct {
	Text     string  `json:"text" binding:"required"`
	ParentID *string `json:"parentId"`
}

func (h *PostHandler) CreatePost(c *gin.Context) {
	claims, ok := middleware.ClaimsFromContext(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	var req createPostRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleBindError(c, err)
		return
	}
	p, err := h.svc.CreatePost(c.Request.Context(), model.CreatePostInput{
		AuthorID: claims.UserID,
		Text:     req.Text,
	})
	if err != nil {
		handleError(c, err)
		return
	}
	c.Header("Location", "/api/v1/posts/"+p.ID)
	c.JSON(http.StatusCreated, p)
}

func (h *PostHandler) GetPost(c *gin.Context) {
	viewerID := ""
	if claims, ok := middleware.ClaimsFromContext(c); ok {
		viewerID = claims.UserID
	}
	p, err := h.svc.GetPost(c.Request.Context(), c.Param("id"), viewerID)
	if err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusOK, p)
}

func (h *PostHandler) DeletePost(c *gin.Context) {
	claims, ok := middleware.ClaimsFromContext(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	if err := h.svc.DeletePost(c.Request.Context(), claims, c.Param("id")); err != nil {
		handleError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *PostHandler) LikePost(c *gin.Context) {
	claims, ok := middleware.ClaimsFromContext(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	postID := c.Param("id")
	count, err := h.svc.LikePost(c.Request.Context(), postID, claims.UserID)
	if err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"postId":    postID,
		"likeCount": count,
		"likedByMe": true,
	})
}

func (h *PostHandler) UnlikePost(c *gin.Context) {
	claims, ok := middleware.ClaimsFromContext(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	if err := h.svc.UnlikePost(c.Request.Context(), c.Param("id"), claims.UserID); err != nil {
		handleError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *PostHandler) ListUserPosts(c *gin.Context) {
	limit, ok := queryInt(c, "limit", 0)
	if !ok {
		return
	}
	viewerID := ""
	if claims, ok := middleware.ClaimsFromContext(c); ok {
		viewerID = claims.UserID
	}
	page, err := h.svc.ListUserPosts(c.Request.Context(), c.Param("id"), limit, c.Query("cursor"), viewerID)
	if err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}

func (h *PostHandler) CreateComment(c *gin.Context) {
	claims, ok := middleware.ClaimsFromContext(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	var req createCommentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleBindError(c, err)
		return
	}
	cm, err := h.svc.CreateComment(c.Request.Context(), model.CreateCommentInput{
		PostID:   c.Param("id"),
		AuthorID: claims.UserID,
		ParentID: req.ParentID,
		Text:     req.Text,
	})
	if err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusCreated, cm)
}

func (h *PostHandler) ListPostComments(c *gin.Context) {
	limit, ok := queryInt(c, "limit", 0)
	if !ok {
		return
	}
	page, err := h.svc.ListPostComments(c.Request.Context(), c.Param("id"), limit, c.Query("cursor"))
	if err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}
