package httpx_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/httpx"
)

// The contract case for the body limit goes through /propose, which is not
// ported yet, so the limit is pinned here until it is.
func TestLimitBody(t *testing.T) {
	read := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			httpx.PayloadTooLarge(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	handler := httpx.LimitBody(10, httpx.PayloadTooLarge, read)

	post := func(body io.Reader) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/", body))
		return recorder
	}

	if got := post(strings.NewReader("0123456789")).Code; got != http.StatusNoContent {
		t.Errorf("a body at the limit: status %d, want 204", got)
	}

	over := post(strings.NewReader("0123456789a"))
	if over.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("a body over the limit: status %d, want 413", over.Code)
	}
	if got := over.Body.String(); got != `{"message":"Payload Too Large","statusCode":413}` {
		t.Errorf("a body over the limit: body %s", got)
	}

	// No declared length, as a chunked upload has: refused when read.
	chunked := post(io.MultiReader(strings.NewReader("0123456789a")))
	if chunked.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("an undeclared body over the limit: status %d, want 413", chunked.Code)
	}
}
