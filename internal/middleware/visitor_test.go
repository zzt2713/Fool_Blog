package middleware

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestIsBot(t *testing.T) {
	cases := []struct {
		ua   string
		want bool
	}{
		{"", true},
		{"   ", true},
		{"curl/8.16.0", true},
		{"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)", true},
		{"Mozilla/5.0 (compatible; Applebot/0.1; +http://www.apple.com/go/applebot)", true},
		{"python-requests/2.31.0", true},
		{"Go-http-client/2.0", true},
		{"Mozilla/5.0 (compatible; Baiduspider/2.0)", true},
		{"HeadlessChrome/120.0", true},
		{"meta-webindexer/1.1 (+https://developers.facebook.com/docs/sharing/webmasters/crawler)", true},
		{"HatchFeed/1.0 (+https://agent.meta.ai; link preview)", true},
		{"Mozilla/5.0 (compatible; meta-externalagent/1.1)", true},
		{"Mozilla/5.0 (Linux; Android 6.0.1) (compatible; GoogleOther)", true},
		{"facebookexternalhit/1.1", true},
		{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/157.0.0.0 Safari/537.36", false},
		{"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Safari/605.1.15", false},
		{"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148", false},
	}
	for _, c := range cases {
		if got := IsBot(c.ua); got != c.want {
			t.Errorf("IsBot(%q) = %v, want %v", c.ua, got, c.want)
		}
	}
}

func TestShouldCountVisit(t *testing.T) {
	cases := []struct {
		method, path, accept string
		want                 bool
	}{
		{"GET", "/", "text/html,application/xhtml+xml", true},
		{"GET", "/article/42", "text/html", true},
		{"GET", "/archive", "*/*", true},
		{"HEAD", "/", "", true},
		{"GET", "/.git/config", "text/html", false},
		{"GET", "/.env", "text/html", false},
		{"GET", "/wp-login.php", "text/html", false},
		{"GET", "/keyfile.json", "text/html", false},
		{"GET", "/static/app.css", "text/css,*/*;q=0.1", false},
		{"GET", "/uploads/a.webp", "image/webp,*/*", false},
		{"GET", "/sitemap.xml", "*/*", false},
		{"POST", "/article/42/like", "text/html", false},
		{"GET", "/api/articles", "application/json", false},
	}
	for _, c := range cases {
		got := shouldCountVisit(newTestContext(c.method, c.path, c.accept))
		if got != c.want {
			t.Errorf("shouldCountVisit(%s %s accept=%q) = %v, want %v",
				c.method, c.path, c.accept, got, c.want)
		}
	}
}

func newTestContext(method, path, accept string) *gin.Context {
	req := httptest.NewRequest(method, path, nil)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = req
	return c
}
