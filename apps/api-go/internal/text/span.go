package text

import "strings"

// Span is a stretch of a sentence, in JavaScript string offsets, because the
// browser is what slices with them.
type Span struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// LocateSpan finds a substring within a sentence, preferring whole-word
// matches, searching from a JavaScript string offset.
//
// The model returns the text it wants replaced, not character offsets: models
// are unreliable at offsets, and a wrong one silently corrupts the sentence.
// ok is false when the text is not found, and the caller then drops the
// suggestion instead of guessing.
//
// An edge of original is anchored to a word boundary only when that edge is a
// word character. Anchoring both edges regardless would fail spans like
// "very big," or "  the"; anchoring neither lets "art" match inside "restart"
// and corrupt the sentence. "Word character" is ASCII letters, digits and
// underscore, as in the original, so an accented letter does not anchor.
func LocateSpan(sentence, original string, fromIndex int) (span Span, ok bool) {
	if original == "" {
		return Span{}, false
	}

	// The search is over the sentence from fromIndex on, and the start of
	// that is a boundary whatever came before it.
	skipped := byteOffset(sentence, fromIndex)
	haystack := sentence[skipped:]

	leading := isWordByte(original[0])
	trailing := isWordByte(original[len(original)-1])

	for at := 0; at <= len(haystack)-len(original); {
		found := strings.Index(haystack[at:], original)
		if found < 0 {
			break
		}
		start := at + found
		end := start + len(original)

		boundaryBefore := start == 0 || !isWordByte(haystack[start-1])
		boundaryAfter := end == len(haystack) || !isWordByte(haystack[end])
		if (!leading || boundaryBefore) && (!trailing || boundaryAfter) {
			// Counted from where the search really began, which is past
			// fromIndex when that fell inside a two-unit character.
			unitStart := Len(sentence[:skipped]) + Len(haystack[:start])
			return Span{Start: unitStart, End: unitStart + Len(original)}, true
		}
		at = start + 1
	}
	return Span{}, false
}
