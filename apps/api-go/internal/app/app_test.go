package app_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/app"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/ratelimit"
)

// The limiter has its own tests; this is about the wiring. The contract's
// rate-limit case goes through a route that is not ported yet.
func TestTheDefaultLimitIsAttachedAndTheHealthCheckIsExempt(t *testing.T) {
	api := app.New(app.Config{})
	get := func(path string) int {
		recorder := httptest.NewRecorder()
		api.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		return recorder.Code
	}

	for range ratelimit.Limits["default"].Max {
		if got := get("/telemetry"); got != http.StatusOK {
			t.Fatalf("within the allowance: status %d", got)
		}
	}
	if got := get("/telemetry"); got != http.StatusTooManyRequests {
		t.Errorf("past the allowance: status %d, want 429", got)
	}

	// A platform health check polls from one address every few seconds. If it
	// met the limit the host would read 429 as "unhealthy" and restart a
	// service that was working.
	for range 500 {
		if got := get("/health"); got != http.StatusOK {
			t.Fatalf("the health check was refused: %d", got)
		}
	}

	// Each app counts for itself: a second one starts with full allowances.
	other := httptest.NewRecorder()
	app.New(app.Config{}).ServeHTTP(other, httptest.NewRequest(http.MethodGet, "/telemetry", nil))
	if other.Code != http.StatusOK {
		t.Errorf("a new app inherited another's counters: %d", other.Code)
	}
}
