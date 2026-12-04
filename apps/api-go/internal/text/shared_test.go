package text_test

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/text"
)

// What packages/shared answers, recorded by apps/api/src/contract/shared.spec.ts.
type recorded struct {
	MaxSentences   int `json:"maxSentences"`
	SplitSentences []struct {
		Text      string   `json:"text"`
		Sentences []string `json:"sentences"`
	} `json:"splitSentences"`
	LocateSpan []struct {
		Sentence  string `json:"sentence"`
		Original  string `json:"original"`
		FromIndex int    `json:"fromIndex"`
		Span      *struct {
			Start int `json:"start"`
			End   int `json:"end"`
		} `json:"span"`
	} `json:"locateSpan"`
	WordsToTeach []struct {
		Original    string   `json:"original"`
		Replacement string   `json:"replacement"`
		Words       []string `json:"words"`
	} `json:"wordsToTeach"`
	FindUsedForm []struct {
		Sentence string  `json:"sentence"`
		Lemma    string  `json:"lemma"`
		Form     *string `json:"form"`
	} `json:"findUsedForm"`
	IsAudioMediaType []struct {
		Value *string `json:"value"`
		Audio bool    `json:"audio"`
	} `json:"isAudioMediaType"`
}

func load(t *testing.T) recorded {
	t.Helper()
	raw, err := os.ReadFile("../../../../contract/shared.json")
	if err != nil {
		t.Fatalf("reading the record: %v", err)
	}
	var r recorded
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatalf("parsing the record: %v", err)
	}
	return r
}

func TestSplitSentencesMatchesTheRecord(t *testing.T) {
	r := load(t)
	if len(r.SplitSentences) < 50 {
		t.Fatalf("only %d recorded texts", len(r.SplitSentences))
	}
	if text.MaxSentences != r.MaxSentences {
		t.Errorf("MaxSentences is %d, and the web app's is %d", text.MaxSentences, r.MaxSentences)
	}
	for _, c := range r.SplitSentences {
		if got := text.SplitSentences(c.Text); !reflect.DeepEqual(got, c.Sentences) {
			t.Errorf("SplitSentences(%q)\n got: %q\nwant: %q", c.Text, got, c.Sentences)
		}
	}
}

func TestLocateSpanMatchesTheRecord(t *testing.T) {
	r := load(t)
	if len(r.LocateSpan) < 40 {
		t.Fatalf("only %d recorded spans", len(r.LocateSpan))
	}
	for _, c := range r.LocateSpan {
		got, ok := text.LocateSpan(c.Sentence, c.Original, c.FromIndex)
		switch {
		case c.Span == nil && ok:
			t.Errorf("LocateSpan(%q, %q, %d) = %+v, want not found", c.Sentence, c.Original, c.FromIndex, got)
		case c.Span != nil && (!ok || got.Start != c.Span.Start || got.End != c.Span.End):
			t.Errorf("LocateSpan(%q, %q, %d) = %+v found %v, want %+v", c.Sentence, c.Original, c.FromIndex, got, ok, *c.Span)
		}
	}
}

func TestWordsToTeachMatchesTheRecord(t *testing.T) {
	r := load(t)
	if len(r.WordsToTeach) < 20 {
		t.Fatalf("only %d recorded changes", len(r.WordsToTeach))
	}
	for _, c := range r.WordsToTeach {
		if got := text.WordsToTeach(c.Original, c.Replacement); !reflect.DeepEqual(got, c.Words) {
			t.Errorf("WordsToTeach(%q, %q) = %q, want %q", c.Original, c.Replacement, got, c.Words)
		}
	}
}

func TestFindUsedFormMatchesTheRecord(t *testing.T) {
	r := load(t)
	if len(r.FindUsedForm) < 10 {
		t.Fatalf("only %d recorded sentences", len(r.FindUsedForm))
	}
	for _, c := range r.FindUsedForm {
		got, ok := text.FindUsedForm(c.Sentence, c.Lemma)
		switch {
		case c.Form == nil && ok:
			t.Errorf("FindUsedForm(%q, %q) = %q, want not found", c.Sentence, c.Lemma, got)
		case c.Form != nil && (!ok || got != *c.Form):
			t.Errorf("FindUsedForm(%q, %q) = %q found %v, want %q", c.Sentence, c.Lemma, got, ok, *c.Form)
		}
	}
}

func TestIsAudioMediaTypeMatchesTheRecord(t *testing.T) {
	r := load(t)
	if len(r.IsAudioMediaType) < 10 {
		t.Fatalf("only %d recorded content types", len(r.IsAudioMediaType))
	}
	for _, c := range r.IsAudioMediaType {
		value := ""
		if c.Value != nil {
			value = *c.Value
		}
		if got := text.IsAudioMediaType(value); got != c.Audio {
			t.Errorf("IsAudioMediaType(%q) = %v, want %v", value, got, c.Audio)
		}
	}
}

func TestLenCountsAsJavaScriptDoes(t *testing.T) {
	for s, want := range map[string]int{"": 0, "abc": 3, "café": 4, "😀": 2, "a😀b": 4, "中文": 2} {
		if got := text.Len(s); got != want {
			t.Errorf("Len(%q) = %d, want %d", s, got, want)
		}
	}
}

func TestTrimRemovesWhatJavaScriptCallsWhitespace(t *testing.T) {
	// The byte-order mark is whitespace to JavaScript and U+0085 is not; Go's
	// own TrimSpace has those two the other way round.
	if got := text.Trim(string(rune(0xfeff)) + "\u00a0 a\u0085 \u2028\t"); got != "a\u0085" {
		t.Errorf("Trim = %q", got)
	}
}
