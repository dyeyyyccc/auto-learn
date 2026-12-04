package propose

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/llm"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/schema"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/session"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/telemetry"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// A reader who leaves mid-stream gets no closing event, the provider call is
// dropped, and nothing is stored for them.
func TestAStreamNobodyIsReadingStopsQuietly(t *testing.T) {
	first := "data: {\"type\":\"response.output_text.delta\",\"delta\":" +
		`"{\"sentences\":[{\"index\":0,\"edits\":[{\"type\":\"typo\",\"original\":\"polcy\",\"replacement\":\"policy\",\"reason\":\"M"` +
		"}\n\n"

	dropped := make(chan struct{})
	model := &llm.Client{
		Getenv: func(string) string { return "test-key" },
		HTTP: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			reader, writer := io.Pipe()
			go func() {
				_, _ = writer.Write([]byte(first))
				// The rest never comes: the provider is still writing.
				<-r.Context().Done()
				close(dropped)
				writer.CloseWithError(r.Context().Err())
			}()
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: reader}, nil
		})},
	}
	counters := telemetry.New()
	service := New(model, session.NewMemory(), counters)

	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	request := &schema.Propose{Text: "The polcy changed.", Option: "academic"}

	var events []any
	for event := range service.Stream(ctx, request, []string{"The polcy changed."}) {
		events = append(events, event)
		leave()
	}

	if len(events) != 1 {
		t.Fatalf("%d events, want only the previewed fix: %+v", len(events), events)
	}
	if _, ok := events[0].(FixEvent); !ok {
		t.Errorf("the event was %T, want a previewed fix", events[0])
	}
	select {
	case <-dropped:
	case <-time.After(5 * time.Second):
		t.Error("the provider call was still open after the reader left")
	}
	if counters.Snapshot().Proposals != 0 {
		t.Error("an abandoned stream was counted as a proposal")
	}
}
