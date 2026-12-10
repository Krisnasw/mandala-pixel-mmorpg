package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/ratelimit"
)

func TestClientIP(t *testing.T) {
	cases := []struct {
		name, remote, cf, xff, want string
	}{
		{"direct client", "203.0.113.5:4000", "", "", "203.0.113.5"},
		{"direct client cannot spoof", "203.0.113.5:4000", "1.1.1.1", "2.2.2.2", "203.0.113.5"},
		{"through cloudflared", "127.0.0.1:5000", "198.51.100.7", "198.51.100.7, 127.0.0.1", "198.51.100.7"},
		{"through the dev server", "127.0.0.1:5000", "", "10.0.0.8", "10.0.0.8"},
		{"local browser", "[::1]:5000", "", "", "::1"},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodPost, "/api/login", nil)
		r.RemoteAddr = c.remote
		if c.cf != "" {
			r.Header.Set("cf-connecting-ip", c.cf)
		}
		if c.xff != "" {
			r.Header.Set("x-forwarded-for", c.xff)
		}
		if got := clientIP(r); got != c.want {
			t.Errorf("%s: clientIP = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestLimited(t *testing.T) {
	now := time.Unix(0, 0)
	l := ratelimit.New(2, time.Minute, func() time.Time { return now })
	h := limited(l, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	call := func(remote string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/login", nil)
		r.RemoteAddr = remote
		w := httptest.NewRecorder()
		h(w, r)
		return w
	}
	for i := 0; i < 2; i++ {
		if w := call("203.0.113.5:1"); w.Code != http.StatusOK {
			t.Fatalf("attempt %d: %d", i+1, w.Code)
		}
	}
	w := call("203.0.113.5:1")
	if w.Code != http.StatusTooManyRequests || w.Header().Get("retry-after") != "60" {
		t.Fatalf("over the limit: %d retry-after=%q, want 429 and 60", w.Code, w.Header().Get("retry-after"))
	}
	for i := 0; i < 5; i++ {
		if w := call("127.0.0.1:1"); w.Code != http.StatusOK {
			t.Fatalf("loopback limited on attempt %d", i+1)
		}
	}
}

func TestOriginOK(t *testing.T) {
	cases := []struct {
		name, remote, host, origin, fwd string
		want                            bool
	}{
		{"no origin (bot)", "203.0.113.5:1", "game.example", "", "", true},
		{"same host", "203.0.113.5:1", "game.example", "https://game.example", "", true},
		{"other site", "203.0.113.5:1", "game.example", "https://evil.example", "", false},
		{"host header is the trust anchor, not x-forwarded-host", "127.0.0.1:1", "localhost:8081", "https://evil.example", "evil.example", false},
		{"garbage origin", "203.0.113.5:1", "game.example", "null", "", false},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, "/ws", nil)
		r.RemoteAddr, r.Host = c.remote, c.host
		if c.origin != "" {
			r.Header.Set("origin", c.origin)
		}
		if c.fwd != "" {
			r.Header.Set("x-forwarded-host", c.fwd)
		}
		if got := originOK(r); got != c.want {
			t.Errorf("%s: originOK = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestBucketDropsFlood(t *testing.T) {
	now := time.Unix(100, 0)
	var b bucket
	allowed := 0
	for i := 0; i < msgBurst*2; i++ {
		if b.allow(now) {
			allowed++
		}
	}
	if allowed != msgBurst {
		t.Fatalf("burst allowed %d, want %d", allowed, msgBurst)
	}
	now = now.Add(time.Second) // a second of real time refills msgRate tokens
	allowed = 0
	for i := 0; i < msgRate*2; i++ {
		if b.allow(now) {
			allowed++
		}
	}
	if allowed != msgRate {
		t.Fatalf("after 1s allowed %d, want %d", allowed, msgRate)
	}
}
