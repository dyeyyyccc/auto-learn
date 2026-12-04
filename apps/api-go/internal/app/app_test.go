package app_test

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/app"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/ratelimit"
)

// The limiter has its own tests; this is about the wiring.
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

// A recording sent without a declared length cannot be refused up front. It
// is cut off at the limit as it is read, and answered the same way.
func TestAnOverlongRecordingOfUndeclaredLengthIsRefused(t *testing.T) {
	var upload bytes.Buffer
	form := multipart.NewWriter(&upload)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="audio"; filename="recording.webm"`)
	header.Set("Content-Type", "audio/webm;codecs=opus")
	part, _ := form.CreatePart(header)
	_, _ = part.Write(make([]byte, 4*1024*1024))
	_ = form.Close()

	// Wrapped so the length is unknown, as a chunked upload's is.
	request := httptest.NewRequest(http.MethodPost, "/dictate", io.MultiReader(&upload))
	request.Header.Set("Content-Type", form.FormDataContentType())
	recorder := httptest.NewRecorder()
	app.New(app.Config{}).ServeHTTP(recorder, request)

	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("status %d, want 413", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "recording_too_long") {
		t.Errorf("body %s", recorder.Body)
	}
}
