package llm_test

import (
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/llm"
)

const document = `{"sentences":[{"index":0,"edits":[{"type":"typo","original":"polcy","replacement":"policy","reason":"Misspelling."}]}]}`

// responsesStream is the document as OpenAI's Responses API streams it,
// cut into chunks of the given size.
func responsesStream(text string, chunk int) string {
	var b strings.Builder
	b.WriteString("event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_1\"}}\n\n")
	for start := 0; start < len(text); start += chunk {
		delta, _ := json.Marshal(text[start:min(start+chunk, len(text))])
		fmt.Fprintf(&b, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":%s}\n\n", delta)
	}
	b.WriteString("event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":1200,\"output_tokens\":150,\"input_tokens_details\":{\"cached_tokens\":1000}}}}\n\n")
	return b.String()
}

// chatStream is the same document as Chat Completions streams it, which is
// what Ollama speaks.
func chatStream(text string, chunk int) string {
	var b strings.Builder
	b.WriteString("data: {\"choices\":[{\"delta\":{\"role\":\"assistant\",\"content\":\"\"}}]}\n\n")
	for start := 0; start < len(text); start += chunk {
		delta, _ := json.Marshal(text[start:min(start+chunk, len(text))])
		fmt.Fprintf(&b, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", delta)
	}
	b.WriteString("data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1200,\"completion_tokens\":150,\"prompt_tokens_details\":{\"cached_tokens\":1000}}}\n\n")
	b.WriteString("data: [DONE]\n\n")
	return b.String()
}

type proposal struct {
	Sentences []struct {
		Index int `json:"index"`
		Edits []struct {
			Type        string `json:"type"`
			Original    string `json:"original"`
			Replacement string `json:"replacement"`
			Reason      string `json:"reason"`
		} `json:"edits"`
	} `json:"sentences"`
}

func TestObjectStream(t *testing.T) {
	formats := map[string]func(string, int) string{
		"responses":        responsesStream,
		"chat completions": chatStream,
	}

	for name, format := range formats {
		for _, chunk := range []int{1, 7, len(document)} {
			t.Run(fmt.Sprintf("%s, %d at a time", name, chunk), func(t *testing.T) {
				stream := llm.ReadObjectStream(io.NopCloser(strings.NewReader(format(document, chunk))))

				var last any
				count := 0
				for partial := range stream.Partials() {
					if reflect.DeepEqual(partial, last) {
						t.Fatal("yielded a partial that changed nothing")
					}
					last = partial
					count++
				}
				if chunk == 1 && count < 20 {
					t.Errorf("only %d partials from a character-at-a-time stream", count)
				}

				var want any
				_ = json.Unmarshal([]byte(document), &want)
				if !reflect.DeepEqual(last, want) {
					t.Errorf("the last partial is not the document\n got: %#v", last)
				}

				var decoded proposal
				if err := stream.Decode(&decoded); err != nil {
					t.Fatalf("Decode: %v", err)
				}
				if got := decoded.Sentences[0].Edits[0].Replacement; got != "policy" {
					t.Errorf("decoded replacement %q", got)
				}

				want2 := llm.Usage{InputTokens: 1200, CachedInputTokens: 1000, OutputTokens: 150}
				if usage := stream.Usage(); usage == nil || *usage != want2 {
					t.Errorf("usage %+v, want %+v", usage, want2)
				}
			})
		}
	}
}

func TestObjectStreamDecodeWithoutReadingPartials(t *testing.T) {
	stream := llm.ReadObjectStream(io.NopCloser(strings.NewReader(responsesStream(document, 5))))
	var decoded proposal
	if err := stream.Decode(&decoded); err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if len(decoded.Sentences) != 1 {
		t.Errorf("decoded %d sentences", len(decoded.Sentences))
	}
}

func TestObjectStreamFailures(t *testing.T) {
	cases := map[string]string{
		"a provider error mid-stream": "data: {\"type\":\"response.output_text.delta\",\"delta\":\"{\\\"sent\"}\n\n" +
			"data: {\"type\":\"error\",\"message\":\"overloaded\"}\n\n",
		"a response that failed": "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"message\":\"server error\"}}}\n\n",
		"a response cut off by the token cap": "data: {\"type\":\"response.output_text.delta\",\"delta\":\"{\\\"sentences\\\":[\"}\n\n" +
			"data: {\"type\":\"response.incomplete\",\"response\":{}}\n\n",
		"a chat error":                    "data: {\"error\":{\"message\":\"model not found\"}}\n\n",
		"a refusal":                       "data: {\"choices\":[{\"delta\":{\"refusal\":\"I can't help with that.\"}}]}\n\n",
		"a connection that drops halfway": "data: {\"type\":\"response.output_text.delta\",\"delta\":\"{\\\"sentences\\\":[\"}\n\n",
		"an answer that is not JSON":      "data: {\"choices\":[{\"delta\":{\"content\":\"Sure! Here you go\"}}]}\n\ndata: [DONE]\n\n",
		"nothing at all":                  "",
		"an unreadable event":             "data: {not json\n\n",
	}

	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			stream := llm.ReadObjectStream(io.NopCloser(strings.NewReader(body)))
			for range stream.Partials() {
			}
			var decoded proposal
			if err := stream.Decode(&decoded); err == nil {
				t.Fatal("Decode succeeded on a stream that did not deliver the document")
			}
		})
	}
}

type closeSpy struct {
	io.Reader
	closed bool
}

func (c *closeSpy) Close() error { c.closed = true; return nil }

// A reader who closes the tab makes the handler stop ranging. That has to
// hang up on the provider, or the abandoned answer is generated and paid for
// anyway.
func TestObjectStreamClosesTheBodyWhenAbandoned(t *testing.T) {
	body := &closeSpy{Reader: strings.NewReader(responsesStream(document, 1))}
	stream := llm.ReadObjectStream(body)

	for range stream.Partials() {
		break
	}
	if !body.closed {
		t.Error("the provider's response was left open")
	}
}

func TestObjectStreamReadsCRLFAndCommentsAndMultilineData(t *testing.T) {
	body := ": keep-alive\r\n\r\n" +
		"event: response.output_text.delta\r\nid: 1\r\ndata: {\"type\":\"response.output_text.delta\",\r\ndata: \"delta\":\"{\\\"a\\\":1}\"}\r\n\r\n" +
		// No blank line after the last event.
		"data: {\"type\":\"response.completed\",\"response\":{}}"
	stream := llm.ReadObjectStream(io.NopCloser(strings.NewReader(body)))

	var decoded map[string]int
	if err := stream.Decode(&decoded); err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if decoded["a"] != 1 {
		t.Errorf("decoded %v", decoded)
	}
	if stream.Usage() != nil {
		t.Error("usage reported when the provider sent none")
	}
}
