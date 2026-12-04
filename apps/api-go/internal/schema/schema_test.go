package schema_test

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/httpx"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/schema"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/validate"
)

// One recorded body: either the value the schema accepted it as, or the
// message it was refused with.
type recorded struct {
	Input   json.RawMessage `json:"input"`
	Value   json.RawMessage `json:"value"`
	Message *string         `json:"message"`
}

// parser adapts one Parse function: it parses a decoded body, and makes an
// empty request of the same type for the expected value to be read into.
type parser struct {
	parse func(body any) (any, error)
	empty func() any
}

func of[T any](parse func(any) (*T, error)) parser {
	return parser{
		parse: func(body any) (any, error) { return parse(body) },
		empty: func() any { return new(T) },
	}
}

var parsers = map[string]parser{
	"ProposeRequest":        of(schema.ParsePropose),
	"CardRequest":           of(schema.ParseCard),
	"ConverseRequest":       of(schema.ParseConverse),
	"SessionWordRequest":    of(schema.ParseSessionWord),
	"LessonWordRequest":     of(schema.ParseLessonWord),
	"LessonFeedbackRequest": of(schema.ParseLessonFeedback),
	"SpeakReply":            of(schema.ParseSpeakReply),
	"TelemetryEvent":        of(schema.ParseTelemetryEvent),
	// A path parameter, not a body: always a string by the time it is parsed.
	"SpeakWord": {
		parse: func(body any) (any, error) {
			word, err := schema.ParseSpeakWord(body.(string))
			return &word, err
		},
		empty: func() any { return new(string) },
	},
}

// Every body the TypeScript schemas were recorded answering has to get the
// same answer here: accepted as the same request, or refused in the same
// words.
func TestEverySchemaAnswersAsRecorded(t *testing.T) {
	raw, err := os.ReadFile("../../../../contract/shared.json")
	if err != nil {
		t.Fatalf("reading the record: %v", err)
	}
	var file struct {
		Validation map[string][]recorded `json:"validation"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("parsing the record: %v", err)
	}

	for name := range parsers {
		if len(file.Validation[name]) < 20 {
			t.Errorf("%s: only %d recorded bodies", name, len(file.Validation[name]))
		}
	}

	total := 0
	for name, cases := range file.Validation {
		p, ok := parsers[name]
		if !ok {
			t.Errorf("%s is recorded and has no parser here", name)
			continue
		}

		for _, c := range cases {
			total++
			var body any
			if err := json.Unmarshal(c.Input, &body); err != nil {
				t.Fatalf("%s: bad recorded input %s", name, c.Input)
			}
			got, err := p.parse(body)

			if c.Message != nil {
				var refusal *httpx.Error
				if !errors.As(err, &refusal) {
					t.Errorf("%s accepted %s\nwant refusal: %s", name, c.Input, *c.Message)
					continue
				}
				if message := refusal.Body.(httpx.APIError).Message; message != *c.Message {
					t.Errorf("%s refused %s\n got: %s\nwant: %s", name, c.Input, message, *c.Message)
				}
				continue
			}

			if err != nil {
				t.Errorf("%s refused %s\n with: %v\nwant it accepted as %s", name, c.Input, err, c.Value)
				continue
			}
			want := p.empty()
			if err := json.Unmarshal(c.Value, want); err != nil {
				t.Fatalf("%s: recorded value does not fit the request type: %v", name, err)
			}
			if !reflect.DeepEqual(got, want) {
				gotJSON, _ := json.Marshal(got)
				t.Errorf("%s accepted %s\n  as: %s\nwant: %s", name, c.Input, gotJSON, c.Value)
			}
		}
	}
	if total < 400 {
		t.Errorf("only %d recorded bodies in all", total)
	}
}

// A body that is not JSON at all reaches a schema as "nothing there".
func TestABodyThatIsNotJSONIsRefusedByTheSchema(t *testing.T) {
	_, err := schema.ParsePropose(validate.Missing)
	var refusal *httpx.Error
	if !errors.As(err, &refusal) {
		t.Fatal("accepted a missing body")
	}
	if got := refusal.Body.(httpx.APIError).Message; got != "Invalid input: expected object, received undefined" {
		t.Errorf("refused with %q", got)
	}
}

func TestRecentTurnsKeepsTheNewest(t *testing.T) {
	var turns []schema.Turn
	for i := range 15 {
		turns = append(turns, schema.Turn{Role: "learner", Text: string(rune('a' + i))})
	}

	recent := schema.RecentTurns(turns)
	if len(recent) != schema.MaxHistoryTurns || recent[0].Text != "d" || recent[11].Text != "o" {
		t.Errorf("kept %d turns, from %q to %q", len(recent), recent[0].Text, recent[len(recent)-1].Text)
	}
	if got := schema.RecentTurns(turns[:3]); len(got) != 3 {
		t.Errorf("a short conversation was cut to %d turns", len(got))
	}
	if got := schema.RecentTurns(nil); len(got) != 0 {
		t.Errorf("no conversation became %d turns", len(got))
	}
}
