// Package app wires the API: every route, behind the plumbing they share.
package app

import (
	"net/http"
	"strings"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/httpx"
)

// The JSON body limit every route but /dictate has. A single request's cost
// stays bounded; /dictate sets its own, larger limit for its upload.
const maxJSONBody = 100 * 1024

// Config is what the environment decides.
type Config struct {
	// WebOrigin is the one origin CORS allows.
	WebOrigin string
}

// New builds the whole API as one handler.
func New(cfg Config) http.Handler {
	if cfg.WebOrigin == "" {
		cfg.WebOrigin = "http://localhost:3000"
	}

	mux := http.NewServeMux()
	mux.Handle("GET /health", httpx.Handle(health))

	// The mux answers an unknown path with its own 404 page and a known path
	// with the wrong method with a 405. The Hono app answers both the same
	// way, so both are replaced here.
	routes := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler, pattern := mux.Handler(r)
		if pattern == "" {
			httpx.NotFound(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	})

	limited := httpx.LimitBody(maxJSONBody, httpx.PayloadTooLarge, routes)
	return httpx.CORS(cfg.WebOrigin, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/dictate") {
			routes.ServeHTTP(w, r)
			return
		}
		limited.ServeHTTP(w, r)
	}))
}

// health is liveness, for the host's health check.
//
// Exempt from rate limiting, and that exemption is the reason it exists
// separately: a platform health check polls every few seconds from one
// address, which walks straight into a per-IP limit. The host would then read
// 429 as "unhealthy" and restart a service that was working.
//
// It says nothing about the model or the key. It answers "is the process
// up", which is the only question a restart can fix.
func health(w http.ResponseWriter, _ *http.Request) error {
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	return nil
}
