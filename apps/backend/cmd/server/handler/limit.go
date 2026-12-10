package handler

import (
	"fmt"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/ratelimit"
)

// Attempts per client IP: enough for a player who mistypes, too few to guess passwords or mass-create accounts.
const (
	loginMax       = 20
	loginWindow    = 10 * time.Minute
	registerMax    = 5
	registerWindow = time.Hour
)

func newLimits() (login, register *ratelimit.Limiter) {
	return ratelimit.New(loginMax, loginWindow, time.Now), ratelimit.New(registerMax, registerWindow, time.Now)
}

// limited refuses a client IP past l's limit with 429 and Retry-After. A loopback client (this machine: smoke
// tests, local play) is never limited.
func limited(l *ratelimit.Limiter, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		if p := net.ParseIP(ip); p != nil && p.IsLoopback() {
			next(w, r)
			return
		}
		if ok, retry := l.Allow(ip); !ok {
			mins := int(math.Ceil(retry.Minutes()))
			w.Header().Set("retry-after", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
			fail(w, http.StatusTooManyRequests, fmt.Sprintf("Too many attempts. Try again in %d min.", mins))
			return
		}
		next(w, r)
	}
}

// clientIP is who sent the request. A peer on this machine is a proxy (the dev server, cloudflared), so its
// headers are trusted: Cloudflare's cf-connecting-ip, else the last X-Forwarded-For hop (the one the proxy added).
// shortcut: anyone who can reach the dev server directly may set cf-connecting-ip; only Cloudflare should reach
// it in production, or the proxy should strip the header from other callers.
func clientIP(r *http.Request) string {
	host := peer(r)
	if !peerIsLocal(r) {
		return host
	}
	if v := strings.TrimSpace(r.Header.Get("cf-connecting-ip")); v != "" {
		return v
	}
	if xff := r.Header.Get("x-forwarded-for"); xff != "" {
		hops := strings.Split(xff, ",")
		return strings.TrimSpace(hops[len(hops)-1])
	}
	return host
}

// peer is the address of whoever opened the connection.
func peer(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// peerIsLocal: the connection comes from this machine, i.e. through a local proxy whose headers we trust.
func peerIsLocal(r *http.Request) bool {
	p := net.ParseIP(peer(r))
	return p != nil && p.IsLoopback()
}
