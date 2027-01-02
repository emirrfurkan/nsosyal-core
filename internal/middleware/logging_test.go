package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRequestIDAndStructuredLogger(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestID(), StructuredLogger())
	var seenID string
	r.GET("/ping", func(c *gin.Context) {
		seenID = RequestIDFromContext(c.Request.Context())
		c.Status(http.StatusOK)
	})

	// Generates a fresh UUID when header is absent
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, httptest.NewRequest(http.MethodGet, "/ping", nil))
	if w1.Code != 200 || seenID == "" || w1.Header().Get(RequestIDHeader) != seenID {
		t.Fatalf("expected generated request id, header=%q ctx=%q", w1.Header().Get(RequestIDHeader), seenID)
	}

	// Propagates caller-supplied X-Request-ID
	req2 := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req2.Header.Set(RequestIDHeader, "trace-abc-123")
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	if seenID != "trace-abc-123" || w2.Header().Get(RequestIDHeader) != "trace-abc-123" {
		t.Fatalf("expected propagated id, got header=%q ctx=%q", w2.Header().Get(RequestIDHeader), seenID)
	}
}
