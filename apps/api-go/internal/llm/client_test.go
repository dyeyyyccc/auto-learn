package llm

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func answering(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

func testClient(transport http.RoundTripper, env map[string]string) *Client {
	return &Client{
		HTTP:   &http.Client{Transport: transport},
		Getenv: func(name string) string { return env[name] },
		Sleep:  func(context.Context, time.Duration) error { return nil },
	}
}

func TestACallWithoutItsKeyFailsBeforeAnythingIsSent(t *testing.T) {
	sent := 0
	client := testClient(roundTrip(func(*http.Request) (*http.Response, error) {
		sent++
		return answering(200, "{}"), nil
	}), nil)

	if _, _, err := client.GenerateText(context.Background(), ConverseCall, "s", "p"); err == nil {
		t.Error("a text call went out with no OpenAI key")
	}
	if _, err := client.StreamObject(context.Background(), ProposeCall, "s", "p"); err == nil {
		t.Error("a streamed call went out with no OpenAI key")
	}
	if _, err := client.Speak(context.Background(), "word"); err == nil {
		t.Error("speech went out with no ElevenLabs key")
	}
	if _, err := client.Transcribe(context.Background(), []byte{1}); err == nil {
		t.Error("transcription went out with no key at all")
	}
	if sent != 0 {
		t.Errorf("%d requests were sent", sent)
	}
}

func TestACallerWhoLeavesStopsTheRetries(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	sent := 0
	client := testClient(roundTrip(func(*http.Request) (*http.Response, error) {
		sent++
		return answering(500, "down"), nil
	}), map[string]string{"OPENAI_API_KEY": "k"})
	client.Sleep = func(ctx context.Context, _ time.Duration) error {
		cancel()
		return ctx.Err()
	}

	var out ModelProposal
	_, err := client.GenerateObject(ctx, ProposeCall, "s", "p", &out)
	if !errors.Is(err, context.Canceled) || sent != 1 {
		t.Errorf("after the caller left: %d requests, %v", sent, err)
	}
}

func TestTheDeadlineCoversEveryAttempt(t *testing.T) {
	var sent atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent.Add(1)
		// A provider that accepts the call and then stalls. The body is read
		// first, or the server cannot notice the client hanging up.
		io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	defer server.Close()

	client := &Client{Getenv: func(name string) string {
		return map[string]string{"OLLAMA_MODEL": "local", "OLLAMA_BASE_URL": server.URL}[name]
	}}
	call := ConverseCall
	call.Timeout = 80 * time.Millisecond

	started := time.Now()
	_, _, err := client.GenerateText(context.Background(), call, "s", "p")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a stalled provider: %v", err)
	}
	if waited := time.Since(started); waited > 2*time.Second || sent.Load() != 1 {
		t.Errorf("waited %s over %d attempts", waited, sent.Load())
	}
}

func TestBreakingOutOfAStreamHangsUp(t *testing.T) {
	gone := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		defer close(gone)
		for {
			if _, err := io.WriteString(w, `data: {"choices":[{"delta":{"content":"[1,"}}]}`+"\n\n"); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	}))
	defer server.Close()

	client := &Client{Getenv: func(name string) string {
		return map[string]string{"OLLAMA_MODEL": "local", "OLLAMA_BASE_URL": server.URL + "/v1/"}[name]
	}}
	call := ProposeCall
	call.Schema = nil
	stream, err := client.StreamObject(context.Background(), call, "s", "p")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for range stream.Partials() {
		if seen++; seen == 3 {
			break
		}
	}
	select {
	case <-gone:
	case <-time.After(2 * time.Second):
		t.Error("the provider was still being read after the reader left")
	}
}

func TestRetryDelay(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	header := func(pairs ...string) http.Header {
		h := http.Header{}
		for i := 0; i < len(pairs); i += 2 {
			h.Set(pairs[i], pairs[i+1])
		}
		return h
	}
	cases := []struct {
		name    string
		header  http.Header
		backoff time.Duration
		want    time.Duration
	}{
		{"nothing named", header(), 2 * time.Second, 2 * time.Second},
		{"no answer at all", nil, 4 * time.Second, 4 * time.Second},
		{"seconds", header("Retry-After", "3"), 2 * time.Second, 3 * time.Second},
		{"a fraction of a second", header("Retry-After", "0.5"), 2 * time.Second, 500 * time.Millisecond},
		{"milliseconds win", header("Retry-After-Ms", "250", "Retry-After", "9"), 2 * time.Second, 250 * time.Millisecond},
		{"a date", header("Retry-After", "Thu, 01 Jan 2026 12:00:07 GMT"), 2 * time.Second, 7 * time.Second},
		{"a date already past", header("Retry-After", "Thu, 01 Jan 2026 11:00:00 GMT"), 2 * time.Second, 2 * time.Second},
		{"a minute or more is not honoured", header("Retry-After", "60"), 2 * time.Second, 2 * time.Second},
		{"zero is honoured", header("Retry-After", "0"), 2 * time.Second, 0},
		{"nonsense", header("Retry-After", "soon"), 2 * time.Second, 2 * time.Second},
	}
	for _, c := range cases {
		if got := retryDelay(c.header, c.backoff, now); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func TestSchemaCheckSaysWhereAnAnswerStopsFitting(t *testing.T) {
	var card ModelCard
	err := CardSchema.decode(`{"senseId":"s0","partOfSpeech":"noun","definition":"d",
		"synonyms":[{"word":"a","nuance":"n"},{"word":"b"}],"useCases":["x","y"],
		"register":"formal","whyHere":null,"alternative":null}`, &card)
	if err == nil || !strings.Contains(err.Error(), "answer.synonyms[1].nuance is missing") {
		t.Errorf("a synonym with no nuance: %v", err)
	}

	var proposal ModelProposal
	if err := ProposalSchema.decode(`{"sentences":[{"index":2.0,"edits":[]},{"index":1e0,"edits":[]}]} `, &proposal); err != nil {
		t.Fatalf("whole numbers spelled with a point: %v", err)
	}
	if proposal.Sentences[0].Index != 2 || proposal.Sentences[1].Index != 1 {
		t.Errorf("indexes read as %+v", proposal.Sentences)
	}
	if err := ProposalSchema.decode(`{"sentences":[]} trailing`, &proposal); err == nil {
		t.Error("text after the document was accepted")
	}
}
