// Package llm talks to the model providers.
//
// The TypeScript API reaches them through an SDK. There is none here: this
// package writes each request and reads each answer itself, for the three
// providers the API uses (OpenAI, ElevenLabs, and anything local that speaks
// OpenAI's API), and it carries the prompts, the answer schemas and the
// failure policy that go with each call.
package llm

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"strings"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/partialjson"
)

// Usage is what one call cost, in the units the price table uses.
type Usage struct {
	InputTokens       int
	CachedInputTokens int
	OutputTokens      int
}

// ObjectStream is one JSON document arriving from a model.
//
// Range over Partials while it arrives, then call Decode for the finished
// document. Partials are a preview and nothing more: fields may be missing and
// strings may be fragments, so anything built from them has to decide for
// itself what is safe to use. Decode is the only place the answer is trusted.
type ObjectStream struct {
	body   io.ReadCloser
	schema *Schema
	text   strings.Builder
	usage  *Usage
	err    error
	read   bool
}

// ReadObjectStream reads a streamed answer from a provider's response body.
// It takes ownership of the body and closes it when the stream ends.
//
// Both of OpenAI's streaming formats are understood, told apart by the events
// themselves: the Responses API, which the OpenAI models are called through,
// and Chat Completions, which Ollama speaks.
func ReadObjectStream(body io.ReadCloser) *ObjectStream {
	return &ObjectStream{body: body}
}

// Partials yields the document as it stands after each chunk that changed
// it. Breaking out of the loop early abandons the call and closes the body,
// which is what stops a provider billing for an answer nobody is reading.
func (s *ObjectStream) Partials() iter.Seq[any] {
	return func(yield func(any) bool) {
		if s.read {
			return
		}
		s.read = true
		defer s.body.Close()

		var last []byte
		for data, err := range serverSentEvents(s.body) {
			if err != nil {
				s.err = fmt.Errorf("reading the model stream: %w", err)
				return
			}
			if data == "[DONE]" {
				return
			}

			delta, err := s.event(data)
			if err != nil {
				s.err = err
				return
			}
			if delta == "" {
				continue
			}
			s.text.WriteString(delta)

			partial, ok := partialjson.Parse(s.text.String())
			if !ok {
				continue
			}
			// Many chunks add nothing readable: half a key, a comma, space.
			encoded, _ := json.Marshal(partial)
			if string(encoded) == string(last) {
				continue
			}
			last = encoded
			if !yield(partial) {
				return
			}
		}
	}
}

// Decode reads the finished document into v, checked against the call's
// schema. It reads the stream to its end first if Partials did not.
func (s *ObjectStream) Decode(v any) error {
	for range s.Partials() {
	}
	if s.err != nil {
		return s.err
	}
	return s.schema.decode(s.text.String(), v)
}

// cancelOnClose releases a call's deadline when its stream is done with.
type cancelOnClose struct {
	io.ReadCloser
	cancel func()
}

func (c *cancelOnClose) Close() error {
	defer c.cancel()
	return c.ReadCloser.Close()
}

// Usage is what the call cost, or nil when the provider did not say. Known
// only once the stream has ended.
func (s *ObjectStream) Usage() *Usage { return s.usage }

// event takes one SSE payload and returns the text it adds, recording usage
// and failures on the way past.
func (s *ObjectStream) event(data string) (delta string, err error) {
	var event struct {
		// Responses API.
		Type     string `json:"type"`
		Delta    any    `json:"delta"`
		Response *struct {
			Usage *struct {
				InputTokens  int `json:"input_tokens"`
				OutputTokens int `json:"output_tokens"`
				Details      struct {
					CachedTokens int `json:"cached_tokens"`
				} `json:"input_tokens_details"`
			} `json:"usage"`
			Error *providerError `json:"error"`
		} `json:"response"`

		// Chat Completions.
		Choices []struct {
			Delta struct {
				Content string `json:"content"`
				Refusal string `json:"refusal"`
			} `json:"delta"`
		} `json:"choices"`
		Usage *struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
			Details          struct {
				CachedTokens int `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`

		// Either, when the provider gives up mid-stream.
		Error   *providerError `json:"error"`
		Message string         `json:"message"`
	}
	if err := json.Unmarshal([]byte(data), &event); err != nil {
		return "", fmt.Errorf("the model stream sent something unreadable: %w", err)
	}

	if event.Error != nil {
		return "", fmt.Errorf("the model failed mid-answer: %s", event.Error.Message)
	}

	switch event.Type {
	case "response.output_text.delta":
		text, _ := event.Delta.(string)
		return text, nil
	case "response.refusal.delta", "response.refusal.done":
		return "", errors.New("the model refused to answer")
	case "error":
		return "", fmt.Errorf("the model failed mid-answer: %s", event.Message)
	case "response.incomplete":
		// Cut off, usually by the output cap. Whatever arrived is judged like
		// any other answer: half a document will not parse.
		return "", nil
	case "response.failed":
		reason := event.Type
		if event.Response != nil && event.Response.Error != nil {
			reason = event.Response.Error.Message
		}
		return "", fmt.Errorf("the model did not finish its answer: %s", reason)
	case "response.completed":
		if event.Response != nil && event.Response.Usage != nil {
			u := event.Response.Usage
			s.usage = &Usage{
				InputTokens:       u.InputTokens,
				CachedInputTokens: u.Details.CachedTokens,
				OutputTokens:      u.OutputTokens,
			}
		}
		return "", nil
	}

	if u := event.Usage; u != nil {
		s.usage = &Usage{
			InputTokens:       u.PromptTokens,
			CachedInputTokens: u.Details.CachedTokens,
			OutputTokens:      u.CompletionTokens,
		}
	}
	for _, choice := range event.Choices {
		if choice.Delta.Refusal != "" {
			return "", errors.New("the model refused to answer")
		}
		delta += choice.Delta.Content
	}
	return delta, nil
}

type providerError struct {
	Message string `json:"message"`
}

// serverSentEvents yields the data of each event in an SSE body. Comments,
// event names and ids are skipped: neither provider puts anything in them
// that the payload does not repeat.
func serverSentEvents(body io.Reader) iter.Seq2[string, error] {
	return func(yield func(string, error) bool) {
		lines := bufio.NewReader(body)
		var data []string

		flush := func() bool {
			if len(data) == 0 {
				return true
			}
			joined := strings.Join(data, "\n")
			data = data[:0]
			return yield(joined, nil)
		}

		for {
			// ReadString rather than a Scanner: a line here has no useful
			// upper bound, and a Scanner gives up at 64 KB.
			line, err := lines.ReadString('\n')
			line = strings.TrimRight(line, "\r\n")

			switch {
			case line == "":
				if !flush() {
					return
				}
			case strings.HasPrefix(line, "data:"):
				data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
			}

			if err != nil {
				// A body that ends without a blank line still delivered its
				// last event.
				if !flush() {
					return
				}
				if !errors.Is(err, io.EOF) {
					yield("", err)
				}
				return
			}
		}
	}
}
