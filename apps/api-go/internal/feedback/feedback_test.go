package feedback

import (
	"reflect"
	"testing"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/llm"
)

func TestSquashKeepsOnlyWhatWasSaid(t *testing.T) {
	cases := map[string]string{
		"  I’m, like,   REALLY sure!  ": "i'm like really sure",
		"Unit 7 — done.":                "unit 7 done",
		"...":                           "",
		"Café\tau\nlait":                "café au lait",
	}
	for in, want := range cases {
		if got := squash(in); got != want {
			t.Errorf("squash(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOnlyRemovalsKeepsNotesThatOnlyTakeWordsAway(t *testing.T) {
	answer := "So basically, I built a bot. It was, you know, kind of hard. I mean it works. Um, yes."
	notes := []llm.FillerNote{
		{Quote: "So basically, I built a bot.", Without: "I built a bot."},
		// A rewrite, not a removal.
		{Quote: "It was, you know, kind of hard.", Without: "It was difficult."},
		// Never said.
		{Quote: "Honestly, it works.", Without: "It works."},
		// Removes nothing.
		{Quote: "I mean it works.", Without: "I mean it works."},
		// Removes everything.
		{Quote: "Um, yes.", Without: ""},
		{Quote: "It was, you know, kind of hard.", Without: "It was kind of hard."},
		{Quote: "I mean it works.", Without: "It works."},
		// True, and one past the limit.
		{Quote: "Um, yes.", Without: "Yes."},
	}

	kept := onlyRemovals(notes, answer)
	want := []llm.FillerNote{notes[0], notes[5], notes[6]}
	if !reflect.DeepEqual(kept, want) {
		t.Errorf("kept %+v, want %+v", kept, want)
	}
	if none := onlyRemovals(nil, answer); none == nil || len(none) != 0 {
		t.Errorf("no notes should be an empty list, got %#v", none)
	}
}

func TestOnlyHeardDropsQuotesTheLearnerDidNotSay(t *testing.T) {
	said, unsaid, blank := "I BUILD bots", "I manage teams.", "?!"
	parts := onlyHeard([]llm.LessonPart{
		{Label: "point", Quote: &said},
		{Label: "reason", Quote: &unsaid},
		{Label: "example", Quote: &blank},
		{Label: "close"},
	}, "I build bots. They help people.")

	if parts[0].Quote != &said {
		t.Error("a quote that was said, in other capitals, was dropped")
	}
	for _, part := range parts[1:] {
		if part.Quote != nil {
			t.Errorf("%s kept the quote %q", part.Label, *part.Quote)
		}
	}
}

func TestRewriteTargetPicksTheWeakestAndTheWordSentence(t *testing.T) {
	sentences := []string{"I build bots.", "They mitigated the risk.", "It was fine."}
	cases := []struct {
		weakest int
		word    string
		want    string
		ok      bool
	}{
		{2, "mitigate", "They mitigated the risk. It was fine.", true},
		{1, "mitigate", "They mitigated the risk.", true},
		{-1, "", "", false},
		{9, "absent", "", false},
		{0, "", "I build bots.", true},
	}
	for _, c := range cases {
		got, ok := rewriteTarget(sentences, c.weakest, c.word)
		if got != c.want || ok != c.ok {
			t.Errorf("rewriteTarget(%d, %q) = %q, %v; want %q, %v", c.weakest, c.word, got, ok, c.want, c.ok)
		}
	}
}
