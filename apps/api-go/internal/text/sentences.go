package text

import (
	"strings"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

// MaxSentences is the hard cap on a paste. Overflow is refused, never
// silently truncated.
const MaxSentences = 3

// SplitSentences splits a paste into sentences.
//
// The web app shows a live count from the same rules as you type; that count
// is a hint, and this is the authority on the cap. Both follow the Unicode
// sentence-boundary rules (UAX #29), which know nothing of abbreviations:
// "Dr. Smith arrived." is two sentences to both.
func SplitSentences(s string) []string {
	sentences := []string{}

	// U+0085, the "next line" control, ends a paragraph in the Unicode rules
	// and so in JavaScript. The library does not treat it as one, so the text
	// is cut after each here and every piece is segmented on its own, which
	// is what a paragraph break means.
	for _, paragraph := range strings.SplitAfter(Trim(s), "\u0085") {
		sentences = splitParagraph(paragraph, sentences)
	}
	return sentences
}

func splitParagraph(rest string, sentences []string) []string {
	var pending string
	flush := func() {
		if sentence := Trim(pending); sentence != "" {
			sentences = append(sentences, sentence)
		}
		pending = ""
	}

	state := -1
	for len(rest) > 0 {
		var segment string
		segment, rest, state = uniseg.FirstSentenceInString(rest, state)
		pending += segment

		// A paragraph break belongs to the sentence it ends, and a sentence
		// that a semicolon continues has not ended.
		if (rest == "\u0085" || continuesSentence(rest)) && !endsParagraph(segment) {
			continue
		}
		flush()
	}
	flush()
	return sentences
}

// continuesSentence reports whether what follows a full stop keeps the
// sentence going: "see below.; then" is one sentence.
//
// Unicode 15.1 moved the semicolons into the class that does this, joining
// the comma and the colon. JavaScript's segmenter follows that; the library
// used here carries the tables from just before it, and breaks. So that one
// rule is applied here.
func continuesSentence(rest string) bool {
	next, _ := utf8.DecodeRuneInString(rest)
	switch next {
	case ';', 0x037e, 0xfe14, 0xfe54, 0xff1b:
		return true
	}
	return false
}

// endsParagraph reports whether a segment ended at a line or paragraph
// break, which ends a sentence whatever comes next.
func endsParagraph(segment string) bool {
	last, _ := utf8.DecodeLastRuneInString(segment)
	switch last {
	case '\n', '\r', 0x0085, 0x2028, 0x2029:
		return true
	}
	return false
}
