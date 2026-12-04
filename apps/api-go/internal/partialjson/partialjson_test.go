package partialjson_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/partialjson"
)

func TestParse(t *testing.T) {
	cases := []struct {
		name string
		text string
		// As JSON, or "" when there is no value yet.
		want string
	}{
		{"nothing", "", ""},
		{"only space", "  \n", ""},
		{"an open object", `{`, `{}`},
		{"a key that has only begun", `{"sent`, `{}`},
		{"a key with no colon", `{"sentences"`, `{}`},
		{"a key with no value", `{"sentences":`, `{}`},
		{"an open array", `{"sentences":[`, `{"sentences":[]}`},
		{"an open element", `{"sentences":[{`, `{"sentences":[{}]}`},
		{"a number in progress", `{"index":1`, `{"index":1}`},
		{"a number stopped at its point", `{"n":12.`, `{"n":12}`},
		{"a number stopped at its exponent", `{"n":12e`, `{"n":12}`},
		{"a sign with no digits", `{"n":-`, `{}`},
		{"a negative fraction", `[-0.5`, `[-0.5]`},
		{"a string cut mid-word", `{"type":"word-cho`, `{"type":"word-cho"}`},
		{"an empty string just opened", `{"type":"`, `{"type":""}`},
		{"a closed string", `{"type":"typo"`, `{"type":"typo"}`},
		{"a comma with nothing after it", `{"a":1,`, `{"a":1}`},
		{"a second key begun", `{"a":1,"b`, `{"a":1}`},
		{"true begun", `{"ok":tr`, `{"ok":true}`},
		{"false begun", `[f`, `[false]`},
		{"null begun", `{"alt":nu`, `{"alt":null}`},
		{"an escape cut in half", `{"s":"a\`, `{"s":"a"}`},
		{"an escaped quote", `{"s":"say \"hi`, `{"s":"say \"hi"}`},
		{"a newline escape", `{"s":"a\nb`, `{"s":"a\nb"}`},
		{"a unicode escape cut short", `{"s":"caf\u00e`, `{"s":"caf"}`},
		{"a unicode escape", `{"s":"café`, `{"s":"café"}`},
		{"half a surrogate pair", `{"s":"\ud83d`, `{"s":""}`},
		{"a surrogate pair", `{"s":"😀`, `{"s":"😀"}`},
		{"a character split across chunks", "{\"s\":\"caf\xc3", `{"s":"caf"}`},
		{"a bare string", `"hel`, `"hel"`},
		{"text after the value", `{"a":1} trailing`, `{"a":1}`},
		{"not JSON", `<html>`, ""},
		{"not JSON inside an object", `{"a":1,<`, `{"a":1}`},
		{"a wrong literal", `{"a":1,"b":trap`, `{"a":1}`},
		{
			"nested, stopped mid-edit",
			`{"sentences":[{"index":0,"edits":[{"type":"typo","original":"polcy","replacement":"pol`,
			`{"sentences":[{"index":0,"edits":[{"type":"typo","original":"polcy","replacement":"pol"}]}]}`,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := partialjson.Parse(c.text)
			if c.want == "" {
				if ok {
					t.Fatalf("Parse(%q) = %#v, want no value", c.text, got)
				}
				return
			}
			var want any
			if err := json.Unmarshal([]byte(c.want), &want); err != nil {
				t.Fatalf("bad test: %v", err)
			}
			if !ok || !reflect.DeepEqual(got, want) {
				t.Fatalf("Parse(%q)\n got: %#v\nwant: %#v", c.text, got, want)
			}
		})
	}
}

// Whatever the document, reading it whole has to agree with encoding/json,
// and reading any prefix of it has to give a value of the same outer type
// without panicking. This is the property the stream depends on: a prefix is
// never read as something the finished document contradicts in kind.
func TestParseEveryPrefix(t *testing.T) {
	documents := []string{
		`{"sentences":[{"index":0,"edits":[{"type":"typo","original":"polcy","replacement":"policy","reason":"Misspelling."},{"type":"word-choice","original":"big","replacement":"substantial","reason":"More \"precise\".\n"}]},{"index":1,"edits":[]}]}`,
		`{"senseId":"indicate.v.02","partOfSpeech":"verb","definition":"to point out — café, naïve, 😀","synonyms":[{"word":"show","nuance":"plainer"},{"word":"suggest","nuance":"weaker"}],"useCases":["a","b"],"register":"formal","whyHere":null,"alternative":null}`,
		`[1, -2.5e3, true, false, null, "é😀", {"a": {"b": [[]]}}]`,
		"  {\n  \"pretty\" : [ 1 , 2 ] ,\n  \"printed\" : \"yes\"\n}\n",
	}

	for _, document := range documents {
		var want any
		if err := json.Unmarshal([]byte(document), &want); err != nil {
			t.Fatalf("bad test document: %v", err)
		}

		got, ok := partialjson.Parse(document)
		if !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("whole document\n got: %#v\nwant: %#v", got, want)
		}

		for end := range len(document) {
			partial, ok := partialjson.Parse(document[:end])
			if !ok {
				continue
			}
			if reflect.TypeOf(partial) != reflect.TypeOf(want) {
				t.Errorf("prefix %q read as %T, and the document is a %T", document[:end], partial, want)
			}
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add(`{"sentences":[{"index":0,"edits":[{"type":"ty`)
	f.Add(`[1,2,{"a":"\ud83d`)
	f.Fuzz(func(t *testing.T, text string) {
		// Must never panic or hang, whatever arrives.
		partialjson.Parse(text)
	})
}
