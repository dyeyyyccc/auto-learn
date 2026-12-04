// Package text is the string logic the API shares with the web app: sentence
// splitting, span location, and working out which word a change teaches.
//
// The web app runs the TypeScript originals in packages/shared, and the two
// have to agree exactly: the browser shows a live sentence count that the API
// then enforces, and it slices sentences at offsets the API computed. So this
// package answers as JavaScript does where the two languages differ: offsets
// and lengths count UTF-16 code units, and "whitespace" is JavaScript's set.
//
// contract/shared.json holds what the TypeScript answers for a few hundred
// inputs; this package's tests replay it.
package text

import (
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// Len is a string's length as JavaScript counts it: UTF-16 code units. A
// character outside the basic plane, an emoji for one, counts as two.
func Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// byteOffset turns a JavaScript string offset into an offset into s. An
// offset past the end is the end.
func byteOffset(s string, units int) int {
	if units <= 0 {
		return 0
	}
	n := 0
	for i, r := range s {
		if n >= units {
			return i
		}
		n += utf16.RuneLen(r)
	}
	return len(s)
}

// Slice is s.slice(start, end) in JavaScript string offsets.
func Slice(s string, start, end int) string {
	from, to := byteOffset(s, start), byteOffset(s, end)
	if to < from {
		return ""
	}
	return s[from:to]
}

// IsSpace reports whether r is whitespace to JavaScript: what \s matches and
// what trim removes. It differs from unicode.IsSpace in two characters: the
// byte-order mark is whitespace here, and U+0085 is not.
func IsSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x00a0, 0xfeff, 0x2028, 0x2029:
		return true
	case 0x0085:
		return false
	}
	return unicode.Is(unicode.Zs, r)
}

// Trim is JavaScript's String.prototype.trim.
func Trim(s string) string {
	return strings.TrimFunc(s, IsSpace)
}

// Fields splits on runs of whitespace, as split(/\s+/) does, except that it
// never yields the empty strings JavaScript puts at the edges. Every caller
// in the original discards those.
func Fields(s string) []string {
	return strings.FieldsFunc(s, IsSpace)
}

// isWordByte is \w without the unicode flag: ASCII letters, digits and
// underscore. An accented letter is not a word character to it.
func isWordByte(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func isLetterOrNumber(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r)
}

// BareWord strips edge punctuation, so "results," looks up as "results".
func BareWord(token string) string {
	return strings.TrimFunc(token, func(r rune) bool { return !isLetterOrNumber(r) })
}

// Lower is toLowerCase for the comparisons made here. Go and JavaScript
// lowercase the same way for every character that can appear in an English
// lemma; they differ only in context-dependent special cases such as a final
// Greek sigma.
func Lower(s string) string {
	if utf8.ValidString(s) {
		return strings.ToLower(s)
	}
	return s
}
