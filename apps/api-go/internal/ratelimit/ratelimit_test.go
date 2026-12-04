package ratelimit_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/ratelimit"
)

var served = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
})

func hit(handler http.Handler, forwardedFor ...string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/", nil)
	for _, value := range forwardedFor {
		request.Header.Add("X-Forwarded-For", value)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestServesTheWholeAllowanceBeforeRefusingAnything(t *testing.T) {
	route := ratelimit.New().Limit("propose", served)

	for i := range ratelimit.Limits["propose"].Max {
		if got := hit(route).Code; got != http.StatusNoContent {
			t.Fatalf("request %d of the allowance: status %d", i+1, got)
		}
	}

	refused := hit(route)
	if refused.Code != http.StatusTooManyRequests {
		t.Fatalf("the request after the allowance: status %d", refused.Code)
	}
	// The shape the browser parses every failure with.
	if got := refused.Body.String(); got != `{"code":"rate_limited","message":"Too many requests in a short time. Wait a moment, then try again."}` {
		t.Errorf("refused with %s", got)
	}
	if got := refused.Header().Get("Retry-After"); got != "60" {
		t.Errorf("Retry-After %q, want 60", got)
	}
}

func TestTheAllowanceComesBackWhenTheWindowEnds(t *testing.T) {
	now := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	limiter := ratelimit.New()
	limiter.SetClock(func() time.Time { return now })
	route := limiter.Limit("sessionWord", served)

	for range 5 {
		hit(route)
	}

	now = now.Add(19500 * time.Millisecond)
	refused := hit(route)
	if refused.Code != http.StatusTooManyRequests {
		t.Fatalf("mid-window: status %d", refused.Code)
	}
	// Rounded up: told to wait 40 seconds with 40.5 left, a client would
	// come back half a second early and be refused again.
	if got := refused.Header().Get("Retry-After"); got != "41" {
		t.Errorf("Retry-After %q, want 41", got)
	}

	now = now.Add(40500 * time.Millisecond)
	if got := hit(route).Code; got != http.StatusNoContent {
		t.Errorf("after the window: status %d", got)
	}
}

func TestLimitsEachNameSeparately(t *testing.T) {
	limiter := ratelimit.New()
	word := limiter.Limit("sessionWord", served)
	lesson := limiter.Limit("lessonWord", served)
	// Two routes that are the same spend share one allowance.
	propose, stream := limiter.Limit("propose", served), limiter.Limit("propose", served)

	for range 5 {
		hit(word)
	}
	if got := hit(word).Code; got != http.StatusTooManyRequests {
		t.Fatalf("sessionWord was not exhausted: %d", got)
	}
	if got := hit(lesson).Code; got != http.StatusNoContent {
		t.Errorf("exhausting one limit refused another: %d", got)
	}

	for range 5 {
		hit(propose)
		hit(stream)
	}
	if got := hit(stream).Code; got != http.StatusTooManyRequests {
		t.Errorf("a second route was a second door to the same budget: %d", got)
	}
}

func TestCountsEachAddressSeparatelyAndTrustsOnlyTheLastHop(t *testing.T) {
	route := ratelimit.New().Limit("sessionWord", served)

	for range 5 {
		hit(route, "198.51.100.7")
	}
	if got := hit(route, "198.51.100.7").Code; got != http.StatusTooManyRequests {
		t.Fatalf("the address was not exhausted: %d", got)
	}

	if got := hit(route, "203.0.113.9").Code; got != http.StatusNoContent {
		t.Errorf("another address was refused: %d", got)
	}
	if got := hit(route).Code; got != http.StatusNoContent {
		t.Errorf("a request with no forwarded address was refused: %d", got)
	}

	// A client that writes its own X-Forwarded-For only adds entries before
	// the one the load balancer appends, in one header or several.
	if got := hit(route, "10.0.0.1, 198.51.100.7").Code; got != http.StatusTooManyRequests {
		t.Errorf("naming another address first stepped around the limit: %d", got)
	}
	if got := hit(route, "10.0.0.1", "198.51.100.7").Code; got != http.StatusTooManyRequests {
		t.Errorf("a second header line stepped around the limit: %d", got)
	}
}

func TestSweepsExpiredCountersInsteadOfGrowingForever(t *testing.T) {
	now := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	limiter := ratelimit.New()
	limiter.SetClock(func() time.Time { return now })
	route := limiter.Limit("default", served)

	for i := range 10_002 {
		hit(route, "10."+itoa(i>>16)+"."+itoa(i>>8&255)+"."+itoa(i&255))
	}
	now = now.Add(2 * time.Minute)
	hit(route, "192.0.2.1")

	if got := limiter.Size(); got != 1 {
		t.Errorf("%d counters after every window expired, want 1", got)
	}
}

func itoa(n int) string {
	const digits = "0123456789"
	if n < 10 {
		return digits[n : n+1]
	}
	return itoa(n/10) + digits[n%10:n%10+1]
}
