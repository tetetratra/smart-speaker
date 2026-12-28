package screenupdates

import (
	"net/http/httptest"
	"testing"
)

func TestResourceOriginUsesPublicHostWithoutForwardedHeaders(t *testing.T) {
	for _, tc := range []struct {
		host, origin string
		ok           bool
	}{
		{"speaker.example", "https://speaker.example", true},
		{"127.0.0.1:8081", "http://127.0.0.1:8081", true},
		{"localhost:8081", "http://localhost:5173", true},
		{"speaker.example", "https://other.example", false},
		{"speaker.example", "chrome-extension://aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", false},
		{"speaker.example", "", false},
		{"localhost:8081", "http://other.example:5173", false},
	} {
		r := httptest.NewRequest("GET", "http://"+tc.host+"/ws/chat", nil)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("X-Forwarded-Host", "other.example")
		if got := AcceptsResourceOrigin(r); got != tc.ok {
			t.Errorf("%s %q: %v", tc.host, tc.origin, got)
		}
	}
}
