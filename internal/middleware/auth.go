package middleware

import (
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

const authClaimsKey = "auth_claims"

// TokenVerifier is the minimal interface Authenticate needs.
type TokenVerifier interface {
	ParseAccessToken(tokenStr string) (*model.AuthClaims, error)
}

type errorEnvelope struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func abortJSON(c *gin.Context, status int, code, msg string) {
	c.AbortWithStatusJSON(status, errorEnvelope{Error: errorDetail{Code: code, Message: msg}})
}

// Authenticate validates the Bearer JWT and stores AuthClaims in the Gin context.
func Authenticate(verifier TokenVerifier) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw := strings.TrimSpace(c.GetHeader("Authorization"))
		parts := strings.SplitN(raw, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || strings.TrimSpace(parts[1]) == "" {
			abortJSON(c, http.StatusUnauthorized, "unauthorized", "missing or malformed authorization header")
			return
		}

		claims, err := verifier.ParseAccessToken(strings.TrimSpace(parts[1]))
		if err != nil {
			abortJSON(c, http.StatusUnauthorized, "unauthorized", "invalid or expired token")
			return
		}

		c.Set(authClaimsKey, claims)
		c.Next()
	}
}

// RequireRole allows the request only when the authenticated user holds one of the given roles.
func RequireRole(roles ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		claims, ok := ClaimsFromContext(c)
		if !ok {
			abortJSON(c, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		if !slices.Contains(roles, claims.Role) {
			abortJSON(c, http.StatusForbidden, "forbidden", "insufficient permissions")
			return
		}
		c.Next()
	}
}

// ClaimsFromContext retrieves the authenticated user's claims placed by Authenticate.
func ClaimsFromContext(c *gin.Context) (*model.AuthClaims, bool) {
	v, ok := c.Get(authClaimsKey)
	if !ok {
		return nil, false
	}
	claims, ok := v.(*model.AuthClaims)
	return claims, ok && claims != nil
}
