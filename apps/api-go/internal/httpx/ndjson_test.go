package httpx_test

import (
	"bufio"
	"context"
	"iter"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/httpx"
)

func TestNDJSONSendsEachEventAsItHappens(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpx.NDJSON(w, r, func(context.Context) iter.Seq[any] {
			return func(yield func(any) bool) {
				if !yield(map[string]string{"kind": "gate"}) {
					return
				}
				// The second event waits until the client has read the first,
				// which it can only do if the first was flushed, not buffered.
				<-release
				yield(map[string]string{"kind": "done"})
			}
		})
	}))
	defer server.Close()

	response, err := http.Post(server.URL, "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if got := response.Header.Get("Content-Type"); got != "application/x-ndjson; charset=utf-8" {
		t.Errorf("content type %q", got)
	}
	if got := response.Header.Get("X-Accel-Buffering"); got != "no" {
		t.Errorf("x-accel-buffering %q", got)
	}

	lines := bufio.NewScanner(response.Body)
	if !lines.Scan() || lines.Text() != `{"kind":"gate"}` {
		t.Fatalf("first line %q", lines.Text())
	}
	close(release)
	if !lines.Scan() || lines.Text() != `{"kind":"done"}` {
		t.Fatalf("second line %q", lines.Text())
	}
}

// A reader who closes the tab should stop costing money mid-generation: the
// context the events were given is cancelled, which is what a model call
// made with it is listening for.
func TestNDJSONCancelsTheWorkWhenTheReaderLeaves(t *testing.T) {
	cancelled := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpx.NDJSON(w, r, func(ctx context.Context) iter.Seq[any] {
			return func(yield func(any) bool) {
				yield(map[string]string{"kind": "gate"})
				<-ctx.Done()
				close(cancelled)
			}
		})
	}))
	defer server.Close()

	ctx, leave := context.WithCancel(context.Background())
	request, _ := http.NewRequestWithContext(ctx, http.MethodPost, server.URL, nil)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	bufio.NewReader(response.Body).ReadString('\n')
	leave()
	response.Body.Close()

	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("the work carried on after the reader left")
	}
}
