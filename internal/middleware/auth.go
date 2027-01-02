package middleware

import (
	"context"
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

// TokenBlacklist checks whether an access token's JTI has been revoked on logout.
type TokenBlacklist interface {
	IsRevoked(ctx context.Context, jti string) (bool, error)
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

// ExtractBearerToken parses the Bearer token from an Authorization header.
func ExtractBearerToken(header string) (string, bool) {
	raw := strings.TrimSpace(header)
	parts := strings.SplitN(raw, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", false
	}
	tok := strings.TrimSpace(parts[1])
	return tok, tok != ""
}

// Authenticate validates the Bearer JWT, optionally checks a Redis logout blacklist,
// and stores AuthClaims in the Gin context.
func Authenticate(verifier TokenVerifier, blacklists ...TokenBlacklist) gin.HandlerFunc {
	var bl TokenBlacklist
	if len(blacklists) > 0 {
		bl = blacklists[0]
	}
	return func(c *gin.Context) {
		tok, ok := ExtractBearerToken(c.GetHeader("Authorization"))
		if !ok {
			abortJSON(c, http.StatusUnauthorized, "unauthorized", "missing or malformed authorization header")
			return
		}

		claims, err := verifier.ParseAccessToken(tok)
		if err != nil {
			abortJSON(c, http.StatusUnauthorized, "unauthorized", "invalid or expired token")
			return
		}

		if bl != nil {
			revoked, err := bl.IsRevoked(c.Request.Context(), claims.JTI)
			if err != nil || revoked {
				abortJSON(c, http.StatusUnauthorized, "token_revoked", "token has been revoked")
				return
			}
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
