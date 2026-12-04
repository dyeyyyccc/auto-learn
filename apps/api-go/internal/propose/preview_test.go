package propose_test

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/llm"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/propose"
)

// The streaming case from the contract: what the model returned, and the
// lines the Hono API sent for it.
func streamingCase(t *testing.T) (object json.RawMessage, partials []json.RawMessage, wantLines []json.RawMessage) {
	t.Helper()
	raw, err := os.ReadFile("../../../../contract/fixtures.json")
	if err != nil {
		t.Fatalf("reading the contract: %v", err)
	}
	var fixtures struct {
		Cases []struct {
			Name  string `json:"name"`
			Model struct {
				StreamObject []struct {
					Partials []json.RawMessage `json:"partials"`
					Object   json.RawMessage   `json:"object"`
				} `json:"streamObject"`
			} `json:"model"`
			Steps []struct {
				Response struct {
					Lines []json.RawMessage `json:"lines"`
				} `json:"response"`
			} `json:"steps"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatalf("parsing the contract: %v", err)
	}
	for _, c := range fixtures.Cases {
		if c.Name == "propose stream: previews, then closes with the same payload" {
			lines := c.Steps[0].Response.Lines
			stub := c.Model.StreamObject[0]
			// The last line is `done`, which is built from the finished
			// document and is not the preview's to produce.
			return stub.Object, stub.Partials, lines[:len(lines)-1]
		}
	}
	t.Fatal("the contract no longer has the streaming case")
	return nil, nil, nil
}

func assertSameEvents(t *testing.T, got []any, want []json.RawMessage) {
	t.Helper()
	if len(got) != len(want) {
		encoded, _ := json.Marshal(got)
		t.Fatalf("%d events, want %d\n got: %s", len(got), len(want), encoded)
	}
	for i := range got {
		encoded, _ := json.Marshal(got[i])
		var g, w any
		_ = json.Unmarshal(encoded, &g)
		_ = json.Unmarshal(want[i], &w)
		if !reflect.DeepEqual(g, w) {
			t.Errorf("event %d\n got: %s\nwant: %s", i, encoded, want[i])
		}
	}
}

// The preview given exactly the half-written objects the SDK handed the
// TypeScript service has to send exactly what that service sent.
func TestPreviewMatchesTheContractOnTheSamePartials(t *testing.T) {
	_, partials, want := streamingCase(t)

	preview := propose.NewPreview()
	var got []any
	for _, raw := range partials {
		var partial any
		_ = json.Unmarshal(raw, &partial)
		got = append(got, preview.Next(partial)...)
	}
	assertSameEvents(t, got, want)
}

// The whole path the port has to rebuild, end to end: the document arrives
// from a provider as server-sent events, is read while incomplete, and comes
// out as the same lines the Hono API sent. Run at several chunk sizes because
// the result must not depend on where the provider happens to cut the text.
func TestPreviewMatchesTheContractFromARawProviderStream(t *testing.T) {
	object, _, want := streamingCase(t)

	// Re-encoded the way a model writes it: compact, keys in schema order.
	text := string(object)

	for _, chunk := range []int{1, 2, 3, 5, 11, 64, len(text)} {
		t.Run(fmt.Sprintf("%d at a time", chunk), func(t *testing.T) {
			var sse strings.Builder
			for start := 0; start < len(text); start += chunk {
				delta, _ := json.Marshal(text[start:min(start+chunk, len(text))])
				fmt.Fprintf(&sse, "data: {\"type\":\"response.output_text.delta\",\"delta\":%s}\n\n", delta)
			}
			sse.WriteString("data: {\"type\":\"response.completed\",\"response\":{}}\n\n")

			stream := llm.ReadObjectStream(io.NopCloser(strings.NewReader(sse.String())))
			preview := propose.NewPreview()
			var got []any
			for partial := range stream.Partials() {
				got = append(got, preview.Next(partial)...)
			}
			assertSameEvents(t, got, want)

			// The gate, on the bytes: nothing withheld is in any preview line.
			encoded, _ := json.Marshal(got)
			for _, withheld := range []string{"substantial", "effect on outcomes", "anything"} {
				if strings.Contains(string(encoded), withheld) {
					t.Errorf("the preview leaked %q", withheld)
				}
			}
		})
	}
}

func TestPreviewHoldsBackWhatIsNotYetSafe(t *testing.T) {
	parse := func(text string) any {
		var v any
		if err := json.Unmarshal([]byte(text), &v); err != nil {
			t.Fatalf("bad test: %v", err)
		}
		return v
	}

	cases := map[string]string{
		"a sentence with no index yet":             `{"sentences":[{"edits":[{"type":"typo","original":"a","replacement":"b","reason":""}]}]}`,
		"a type that is still a fragment":          `{"sentences":[{"index":0,"edits":[{"type":"word-cho","original":"big","replacement":"x"}]}]}`,
		"a type the schema does not have":          `{"sentences":[{"index":0,"edits":[{"type":"rewrite","original":"big","replacement":"x","reason":"y"}]}]}`,
		"a silent fix whose replacement is open":   `{"sentences":[{"index":0,"edits":[{"type":"typo","original":"polcy","replacement":"pol"}]}]}`,
		"a gate whose original may still be open":  `{"sentences":[{"index":0,"edits":[{"type":"grammar","original":"many ex"}]}]}`,
		"an edit with no original":                 `{"sentences":[{"index":0,"edits":[{"type":"typo"}]}]}`,
		"an edit behind one that is not yet ready": `{"sentences":[{"index":0,"edits":[{"type":"typo","original":"a"},{"type":"grammar","original":"b","replacement":"c","reason":"d"}]}]}`,
		"something that is not a proposal":         `["sentences"]`,
	}
	for name, partial := range cases {
		t.Run(name, func(t *testing.T) {
			if events := propose.NewPreview().Next(parse(partial)); len(events) != 0 {
				encoded, _ := json.Marshal(events)
				t.Errorf("sent %s", encoded)
			}
		})
	}
}

func TestPreviewSendsEachEditOnce(t *testing.T) {
	var partial any
	_ = json.Unmarshal([]byte(`{"sentences":[{"index":0,"edits":[{"type":"grammar","original":"many exam","replacement":"many exams","reason":"Plural."}]}]}`), &partial)

	preview := propose.NewPreview()
	if first := preview.Next(partial); len(first) != 1 {
		t.Fatalf("first pass sent %d events", len(first))
	}
	if again := preview.Next(partial); len(again) != 0 {
		t.Errorf("the same partial sent %d more events", len(again))
	}
}
