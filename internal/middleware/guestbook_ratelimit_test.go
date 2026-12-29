package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestGuestbookRateLimitRedirectsStayOnCurrentUI(t *testing.T) {
	gin.SetMode(gin.TestMode)

	hit := func(path string, uiNew bool, ip string) *httptest.ResponseRecorder {
		r := gin.New()
		if uiNew {
			r.Use(func(c *gin.Context) {
				c.Set("ui_new", true)
				c.Next()
			})
		}
		r.POST(path, GuestbookRateLimit(), func(c *gin.Context) {
			c.Status(http.StatusNoContent)
		})

		var last *httptest.ResponseRecorder
		for i := 0; i < 4; i++ {
			req := httptest.NewRequest(http.MethodPost, path, nil)
			req.RemoteAddr = ip + ":1234"
			last = httptest.NewRecorder()
			r.ServeHTTP(last, req)
		}
		return last
	}

	classic := hit("/guestbook", false, "203.0.113.10")
	if classic.Code != http.StatusFound {
		t.Fatalf("classic status = %d, want %d", classic.Code, http.StatusFound)
	}
	if got := classic.Header().Get("Location"); got != "/guestbook?error=rate" {
		t.Fatalf("classic Location = %q, want /guestbook?error=rate", got)
	}

	fresh := hit("/guestbook_new", true, "203.0.113.11")
	if fresh.Code != http.StatusFound {
		t.Fatalf("new ui status = %d, want %d", fresh.Code, http.StatusFound)
	}
	if got := fresh.Header().Get("Location"); got != "/guestbook_new?error=rate" {
		t.Fatalf("new ui Location = %q, want /guestbook_new?error=rate", got)
	}
}
