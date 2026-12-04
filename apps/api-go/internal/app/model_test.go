package app_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
)

// fakeModel stands where the providers are. It answers each outgoing request
// from the case's queues, which are written per SDK function because that is
// what the TypeScript recorder stubs: the request is recognised by its shape
// and answered in the provider's own wire format, so the real client code
// runs between the service and the stub.
type fakeModel struct {
	mu     sync.Mutex
	queues map[string][]json.RawMessage
	// What the Free Dictionary answers, or nil when it is unreachable.
	pronunciation json.RawMessage
	// Calls that found their queue empty.
	unanswered []string
}

func newFakeModel(t *testing.T, c contractCase) *fakeModel {
	fake := &fakeModel{queues: map[string][]json.RawMessage{}, pronunciation: c.Pronunciation}
	if c.Model != nil {
		if err := json.Unmarshal(c.Model, &fake.queues); err != nil {
			t.Fatalf("case model stubs: %v", err)
		}
	}
	return fake
}

// env is the environment the model client sees: the real one, with keys the
// TypeScript recorder never needs because its SDK is mocked whole.
func (f *fakeModel) env(name string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	switch name {
	case "OPENAI_API_KEY", "ELEVENLABS_API_KEY":
		return "test-key"
	}
	return ""
}

// leftover names the stubs nothing asked for.
func (f *fakeModel) leftover() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var names []string
	for name, queue := range f.queues {
		if len(queue) > 0 {
			names = append(names, fmt.Sprintf("%s (%d)", name, len(queue)))
		}
	}
	return names
}

func (f *fakeModel) take(name string) (json.RawMessage, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	queue := f.queues[name]
	if len(queue) == 0 {
		f.unanswered = append(f.unanswered, name)
		return nil, false
	}
	f.queues[name] = queue[1:]
	return queue[0], true
}

type modelStub struct {
	Error    *string           `json:"error"`
	Object   json.RawMessage   `json:"object"`
	Text     string            `json:"text"`
	Partials []json.RawMessage `json:"partials"`
	Usage    *struct {
		InputTokens  int `json:"inputTokens"`
		OutputTokens int `json:"outputTokens"`
		Details      struct {
			CacheReadTokens int `json:"cacheReadTokens"`
		} `json:"inputTokenDetails"`
	} `json:"usage"`
	Audio *struct {
		Base64 string `json:"base64"`
	} `json:"audio"`
	DurationInSeconds *float64 `json:"durationInSeconds"`
}

// usage is the stub's usage as the Responses API reports it.
func (s *modelStub) usage() map[string]any {
	if s.Usage == nil {
		return nil
	}
	return map[string]any{
		"input_tokens":         s.Usage.InputTokens,
		"output_tokens":        s.Usage.OutputTokens,
		"input_tokens_details": map[string]any{"cached_tokens": s.Usage.Details.CacheReadTokens},
	}
}

// RoundTrip answers one request. A stub the fake cannot serve is a broken
// case, not a provider failure: it is noted for the test to report, because
// the client would otherwise just see a dead connection and try again.
func (f *fakeModel) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := f.serve(r)
	if err != nil && !errors.Is(err, errUnreachable) {
		f.mu.Lock()
		f.unanswered = append(f.unanswered, err.Error())
		f.mu.Unlock()
	}
	return response, err
}

var errUnreachable = errors.New("fetch failed")

func (f *fakeModel) serve(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		body, _ = io.ReadAll(r.Body)
		_ = r.Body.Close()
	}
	path := r.URL.Path

	if r.URL.Host == "api.dictionaryapi.dev" {
		if f.pronunciation == nil {
			return nil, errUnreachable
		}
		return answer(http.StatusOK, "application/json", f.pronunciation), nil
	}

	var function string
	var asked struct {
		Stream bool `json:"stream"`
		Text   *struct {
			Format json.RawMessage `json:"format"`
		} `json:"text"`
	}
	switch {
	case strings.HasSuffix(path, "/responses"):
		_ = json.Unmarshal(body, &asked)
		switch {
		case asked.Stream:
			function = "streamObject"
		case asked.Text != nil && asked.Text.Format != nil:
			function = "generateObject"
		default:
			function = "generateText"
		}
	case strings.Contains(path, "/text-to-speech/"), strings.HasSuffix(path, "/audio/speech"):
		function = "generateSpeech"
	case strings.HasSuffix(path, "/speech-to-text"), strings.HasSuffix(path, "/audio/transcriptions"):
		function = "transcribe"
	default:
		return nil, fmt.Errorf("contract: an unexpected request to %s", r.URL)
	}

	raw, ok := f.take(function)
	if !ok {
		return refusal("contract: no stub left for " + function), nil
	}
	var stub modelStub
	if err := json.Unmarshal(raw, &stub); err != nil {
		return nil, fmt.Errorf("contract: a %s stub is unreadable: %w", function, err)
	}
	if stub.Error != nil {
		return refusal(*stub.Error), nil
	}

	switch function {
	case "generateObject", "generateText":
		text := stub.Text
		if function == "generateObject" {
			text = string(stub.Object)
		}
		return answerJSON(map[string]any{
			"output": []any{map[string]any{
				"type":    "message",
				"content": []any{map[string]any{"type": "output_text", "text": text}},
			}},
			"usage": stub.usage(),
		}), nil

	case "streamObject":
		events, err := streamEvents(&stub)
		if err != nil {
			return nil, err
		}
		return answer(http.StatusOK, "text/event-stream", events), nil

	case "generateSpeech":
		audio, err := base64.StdEncoding.DecodeString(stub.Audio.Base64)
		if err != nil {
			return nil, fmt.Errorf("contract: a speech stub is not base64: %w", err)
		}
		return answer(http.StatusOK, "audio/mpeg", audio), nil

	default: // transcribe
		heard := map[string]any{"text": stub.Text}
		if stub.DurationInSeconds != nil {
			// Where each provider says how long the recording was.
			heard["duration"] = *stub.DurationInSeconds
			heard["words"] = []any{map[string]any{"end": *stub.DurationInSeconds}}
		}
		return answerJSON(heard), nil
	}
}

// streamEvents writes a stubbed stream as the Responses API sends one.
//
// The stub lists the half-written objects the SDK handed the TypeScript
// service. Here the document arrives as text, cut where each of those objects
// ends: an object with its closing brackets and quotes taken off is exactly
// the text that had arrived when the SDK produced it.
func streamEvents(stub *modelStub) ([]byte, error) {
	var whole bytes.Buffer
	if err := json.Compact(&whole, stub.Object); err != nil {
		return nil, fmt.Errorf("contract: a stream stub's object: %w", err)
	}
	document := whole.String()

	var events bytes.Buffer
	send := func(event map[string]any) {
		line, _ := json.Marshal(event)
		events.WriteString("data: ")
		events.Write(line)
		events.WriteString("\n\n")
	}

	sent := 0
	for i, partial := range stub.Partials {
		var compact bytes.Buffer
		if err := json.Compact(&compact, partial); err != nil {
			return nil, fmt.Errorf("contract: stream partial %d: %w", i, err)
		}
		arrived := strings.TrimRight(compact.String(), `}]"`)
		if !strings.HasPrefix(document, arrived) {
			return nil, fmt.Errorf("contract: stream partial %d is not the start of the finished object:\n%s", i, arrived)
		}
		if len(arrived) < sent {
			return nil, fmt.Errorf("contract: stream partial %d is shorter than the one before it", i)
		}
		if len(arrived) > sent {
			send(map[string]any{"type": "response.output_text.delta", "delta": document[sent:len(arrived)]})
			sent = len(arrived)
		}
	}
	if sent < len(document) {
		send(map[string]any{"type": "response.output_text.delta", "delta": document[sent:]})
	}
	send(map[string]any{"type": "response.completed", "response": map[string]any{"usage": stub.usage()}})
	return events.Bytes(), nil
}

func answer(status int, contentType string, body []byte) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {contentType}},
		Body:       io.NopCloser(bytes.NewReader(body)),
	}
}

func answerJSON(value any) *http.Response {
	body, _ := json.Marshal(value)
	return answer(http.StatusOK, "application/json", body)
}

// refusal is a failure the client does not retry, as a stubbed SDK failure
// is one the service sees at once.
func refusal(message string) *http.Response {
	body, _ := json.Marshal(map[string]any{"error": map[string]any{"message": message}})
	return answer(http.StatusBadRequest, "application/json", body)
}
