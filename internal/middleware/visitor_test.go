package middleware

import "testing"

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
		{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/157.0.0.0 Safari/537.36", false},
		{"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Safari/605.1.15", false},
		{"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148", false},
	}
	for _, c := range cases {
		if got := isBot(c.ua); got != c.want {
			t.Errorf("isBot(%q) = %v, want %v", c.ua, got, c.want)
		}
	}
}
