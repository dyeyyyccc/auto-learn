// Package app wires the API: every route, behind the plumbing they share.
package app

import (
	"net/http"
	"strings"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/auth"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/httpx"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/ratelimit"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/session"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/telemetry"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/validate"
)

// The JSON body limit every route but /dictate has. A single request's cost
// stays bounded; /dictate sets its own, larger limit for its upload.
const maxJSONBody = 100 * 1024

// Config is what the environment decides.
type Config struct {
	// WebOrigin is the one origin CORS allows. Empty means the local web app.
	WebOrigin string
	// Sessions is where proposals are kept between /propose and /card. Nil
	// means in this process's memory.
	Sessions session.Store
}

// app is one instance of everything the routes share: every route reports to
// the same counters and spends from the same allowances.
type app struct {
	telemetry *telemetry.Counters
	sessions  session.Store
	limits    *ratelimit.Limiter
}

// New builds the whole API as one handler.
func New(cfg Config) http.Handler {
	if cfg.WebOrigin == "" {
		cfg.WebOrigin = "http://localhost:3000"
	}
	if cfg.Sessions == nil {
		cfg.Sessions = session.NewMemory()
	}
	a := &app{
		telemetry: telemetry.New(),
		sessions:  cfg.Sessions,
		limits:    ratelimit.New(),
	}

	mux := http.NewServeMux()
	// Not rate limited. See health.
	mux.Handle("GET /health", httpx.Handle(health))

	mux.Handle("GET /telemetry", a.limits.Limit("default", httpx.Handle(a.telemetrySnapshot)))
	mux.Handle("POST /telemetry", a.limits.Limit("default", httpx.Handle(a.telemetryEvent)))

	mux.Handle("GET /me", a.limits.Limit("default", auth.RequireCaller(httpx.Handle(me))))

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

func (a *app) telemetrySnapshot(w http.ResponseWriter, _ *http.Request) error {
	httpx.JSON(w, http.StatusOK, a.telemetry.Snapshot())
	return nil
}

// telemetryEvent takes everything the server cannot see for itself.
//
// Taking a suggestion and recalling a word both happen entirely in the
// browser, the second against a bank the server has never held a copy of, so
// the client is the only thing that can report either.
func (a *app) telemetryEvent(w http.ResponseWriter, r *http.Request) error {
	body, err := validate.Body(r)
	if err != nil {
		return err
	}
	object, err := validate.Object(body)
	if err != nil {
		return err
	}
	event, err := validate.Enum(validate.Field(object, "event"), telemetry.Events)
	if err != nil {
		return err
	}

	a.telemetry.Record(event)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// me answers with who the API thinks is calling.
//
// Small on purpose, and not a placeholder: it is the only route that proves
// the whole chain works end to end (session cookie, minted token, verified
// signature), and it is what the client calls to find out whether its token
// is still good before it tries to sync anything.
func me(w http.ResponseWriter, r *http.Request) error {
	caller, _ := auth.CallerFrom(r.Context())
	httpx.JSON(w, http.StatusOK, caller)
	return nil
}
