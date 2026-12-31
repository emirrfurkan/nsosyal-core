package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/emirrfurkan/nsosyal-core/internal/auth"
	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

func TestAuthenticateAndRequireRole(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	mgr := auth.NewTokenManager("0123456789abcdef0123456789abcdef", 15*time.Minute).WithClock(func() time.Time { return now })

	r := gin.New()
	r.GET("/protected", Authenticate(mgr), func(c *gin.Context) {
		claims, ok := ClaimsFromContext(c)
		if !ok {
			c.Status(http.StatusInternalServerError)
			return
		}
		c.JSON(http.StatusOK, gin.H{"user_id": claims.UserID, "role": claims.Role})
	})
	r.GET("/admin", Authenticate(mgr), RequireRole(model.RoleAdmin), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	userTok, _, _, _ := mgr.GenerateAccessToken("u1", model.RoleUser)
	adminTok, _, _, _ := mgr.GenerateAccessToken("a1", model.RoleAdmin)

	tests := []struct {
		name   string
		path   string
		header string
		want   int
	}{
		{"missing header", "/protected", "", 401},
		{"wrong scheme", "/protected", "Basic abc", 401},
		{"malformed token", "/protected", "Bearer not.a.jwt", 401},
		{"valid user", "/protected", "Bearer " + userTok, 200},
		{"user on admin route", "/admin", "Bearer " + userTok, 403},
		{"admin on admin route", "/admin", "Bearer " + adminTok, 200},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d (%s)", w.Code, tc.want, w.Body.String())
			}
		})
	}

	// Expired token
	now = now.Add(20 * time.Minute)
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "Bearer "+userTok)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expired token status = %d, want 401", w.Code)
	}
}
