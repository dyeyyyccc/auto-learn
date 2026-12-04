// Package ratelimit bounds how many requests one address may make.
//
// /propose and /card each spend a model call and neither sits behind a login,
// so a public URL is an open invitation to spend the model key. The sentence
// cap bounds what a single request can cost; this bounds how many arrive.
//
// Per-IP is a weak key, and deliberately so: it is the proportionate measure
// while there is no account to key on, not a defence against a distributed
// caller.
package ratelimit

import (
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/httpx"
)

// Limit is how many requests one address may make in each window.
type Limit struct {
	Window time.Duration
	Max    int
}

// The limits, by name. Routes that are the same spend share a name, so a
// second route is not a second door to the same budget.
//
// The numbers come from the shape of one honest session: a paste is a single
// /propose followed by an opening per gate, so cards have to be far looser
// than proposals. Someone reviewing quickly should never meet these.
var Limits = map[string]Limit{
	// Everything not named below, the telemetry pings included.
	"default": {time.Minute, 120},
	"propose": {time.Minute, 10},
	"card":    {time.Minute, 60},
	// One dictation stands in for one paste, so it gets the same allowance
	// as the /propose it is about to feed.
	"dictate": {time.Minute, 10},
	// Looser, like card and for the same reason: hearing every word you are
	// taught is the good case.
	"speak": {time.Minute, 60},
	// A spoken turn is a reply and a review, but it stands in for one paste.
	"converse": {time.Minute, 10},
	// One word per conversation started. Five a minute is someone flicking
	// between rooms; more is not practice.
	"sessionWord": {time.Minute, 5},
	// A verdict and a rewrite, two model calls like a conversation turn.
	"lesson": {time.Minute, 10},
	// One word per lesson, fetched when the step opens.
	"lessonWord": {time.Minute, 5},
}

// Past this many counters, the expired ones are swept before adding another.
const sweepAbove = 10_000

type window struct {
	count   int
	resetAt time.Time
}

// Limiter counts requests per limit name and address.
//
// The counters live in this process, so with more than one instance each
// counts on its own and a limit is per instance. Move them to Redis when a
// limit has to hold across instances.
type Limiter struct {
	mu      sync.Mutex
	windows map[string]*window
	now     func() time.Time
}

// New starts a limiter with every allowance full.
func New() *Limiter {
	return &Limiter{windows: map[string]*window{}, now: time.Now}
}

// SetClock replaces the limiter's clock, for tests that cross a window.
func (l *Limiter) SetClock(now func() time.Time) { l.now = now }

// Limit wraps a route in the named limit. It panics on a name that is not in
// Limits, which is a mistake in the route table and shows at startup.
func (l *Limiter) Limit(name string, next http.Handler) http.Handler {
	limit, ok := Limits[name]
	if !ok {
		panic("ratelimit: no limit named " + name)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := name + ":" + clientIP(r)

		if retryAfter, limited := l.take(key, limit); limited {
			httpx.RetryAfter(w, retryAfter)
			// The browser parses every failure as an API error; any other
			// shape arrives as "the server sent back something unexpected".
			httpx.JSON(w, http.StatusTooManyRequests, httpx.APIError{
				Code:    "rate_limited",
				Message: "Too many requests in a short time. Wait a moment, then try again.",
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// take counts one request. When the allowance is spent it reports how many
// seconds remain until the window resets.
func (l *Limiter) take(key string, limit Limit) (retryAfter int, limited bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	current := l.windows[key]

	if current == nil || !current.resetAt.After(now) {
		if len(l.windows) > sweepAbove {
			for k, w := range l.windows {
				if !w.resetAt.After(now) {
					delete(l.windows, k)
				}
			}
		}
		current = &window{resetAt: now.Add(limit.Window)}
		l.windows[key] = current
	}

	current.count++
	if current.count > limit.Max {
		return int(math.Ceil(current.resetAt.Sub(now).Seconds())), true
	}
	return 0, false
}

// clientIP is the client's address as one trusted proxy hop reports it: the
// last entry of X-Forwarded-For is what the host's load balancer appended.
// Trusting the whole chain would let a client name its own address in that
// header and step around the limit entirely.
func clientIP(r *http.Request) string {
	forwarded := strings.Join(r.Header.Values("X-Forwarded-For"), ",")
	entries := strings.Split(forwarded, ",")
	if last := strings.TrimSpace(entries[len(entries)-1]); last != "" {
		return last
	}
	return "local"
}

// Size is how many counters are held, for the test that they are swept.
func (l *Limiter) Size() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.windows)
}
