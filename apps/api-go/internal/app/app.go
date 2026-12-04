// Package app wires the API: every route, behind the plumbing they share.
package app

import (
	"net/http"
	"strings"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/auth"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/card"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/converse"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/dictate"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/dictionary"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/feedback"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/httpx"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/llm"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/propose"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/ratelimit"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/schema"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/session"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/speech"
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
	// Model is how the language and voice models are called. Nil means over
	// the network, configured by the environment.
	Model *llm.Client
	// Dictionary is where meanings and pronunciations come from. Nil means
	// one with no WordNet open, which answers every lookup "unavailable".
	Dictionary *dictionary.Service
}

// app is one instance of everything the routes share: every route reports to
// the same counters and spends from the same allowances.
type app struct {
	telemetry *telemetry.Counters
	sessions  session.Store
	limits    *ratelimit.Limiter

	propose  *propose.Service
	card     *card.Service
	speech   *speech.Service
	dictate  *dictate.Service
	converse *converse.Service
	feedback *feedback.Service
}

// New builds the whole API as one handler.
func New(cfg Config) http.Handler {
	if cfg.WebOrigin == "" {
		cfg.WebOrigin = "http://localhost:3000"
	}
	if cfg.Sessions == nil {
		cfg.Sessions = session.NewMemory()
	}
	if cfg.Model == nil {
		cfg.Model = &llm.Client{}
	}
	if cfg.Dictionary == nil {
		cfg.Dictionary = dictionary.New(nil)
	}
	a := &app{
		telemetry: telemetry.New(),
		sessions:  cfg.Sessions,
		limits:    ratelimit.New(),
	}
	// One of each, shared the way the routes share them: the speaking partner
	// and the daily lesson review speech through the same propose service the
	// editor uses, so a turn's review counts as a proposal like any other.
	a.propose = propose.New(cfg.Model, a.sessions, a.telemetry)
	a.card = card.New(cfg.Model, a.sessions, cfg.Dictionary, a.telemetry)
	a.speech = speech.New(cfg.Model, a.telemetry)
	a.dictate = dictate.New(cfg.Model, a.telemetry)
	a.converse = converse.New(cfg.Model, a.propose, cfg.Dictionary, a.telemetry)
	a.feedback = feedback.New(cfg.Model, a.propose, a.converse, cfg.Dictionary, a.telemetry)

	mux := http.NewServeMux()
	// Not rate limited. See health.
	mux.Handle("GET /health", httpx.Handle(health))

	mux.Handle("GET /telemetry", a.limits.Limit("default", httpx.Handle(a.telemetrySnapshot)))
	mux.Handle("POST /telemetry", a.limits.Limit("default", httpx.Handle(a.telemetryEvent)))

	mux.Handle("GET /me", a.limits.Limit("default", auth.RequireCaller(httpx.Handle(me))))

	// Everything below spends a model, so all of it sits behind the sign-in
	// lock and its own allowance. The lock comes first: a caller who is
	// refused has not used any of their allowance.
	route := func(pattern, limit string, handler httpx.HandlerFunc) {
		mux.Handle(pattern, auth.SignedIn(a.limits.Limit(limit, httpx.Handle(handler))))
	}
	route("POST /propose", "propose", a.proposeJSON)
	route("POST /propose/stream", "propose", a.proposeStream)
	route("POST /card", "card", a.cardJSON)
	route("POST /card/stream", "card", a.cardStream)
	route("GET /speak/{word}", "speak", a.speakWord)
	route("POST /speak", "speak", a.speakReply)
	route("POST /dictate", "dictate", a.dictateRecording)
	route("POST /converse", "converse", a.converseTurn)
	route("POST /converse/word", "sessionWord", a.sessionWord)
	route("POST /lesson/word", "lessonWord", a.lessonWord)
	route("POST /lesson/feedback", "lesson", a.lessonFeedback)

	// The mux answers an unknown path with its own 404 page and a known path
	// with the wrong method with a 405. The Hono app answers both the same
	// way, so both are replaced here.
	routes := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := mux.Handler(r); pattern == "" {
			httpx.NotFound(w, r)
			return
		}
		// Through the mux itself, which is what fills in path values.
		mux.ServeHTTP(w, r)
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
	request, err := schema.ParseTelemetryEvent(body)
	if err != nil {
		return err
	}

	a.telemetry.Record(request.Event)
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
