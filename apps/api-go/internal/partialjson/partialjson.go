// Package partialjson reads JSON that has not finished arriving.
//
// A model streams one JSON document a few characters at a time. To show work
// before the document is complete, each prefix has to be read as the value it
// is so far: an object missing its closing brace, an array stopped mid-element,
// a string cut off halfway through a word.
//
// The rules follow what the Vercel AI SDK's partial parser does, because the
// preview logic ported from the TypeScript API was written against it:
//
//   - an unfinished string is kept as far as it goes;
//   - an unfinished literal (tru, fal, nu) is completed;
//   - an unfinished number is kept up to its last digit;
//   - an object key with no value yet is left out;
//   - anything that could not be a prefix of valid JSON stops the read there,
//     keeping what came before.
package partialjson

import (
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Parse reads a prefix of a JSON document.
//
// Objects come back as map[string]any, arrays as []any, numbers as float64,
// as encoding/json decodes into an any. ok is false when there is no value to
// report yet: the text is empty, or stops before its first value has begun.
func Parse(text string) (value any, ok bool) {
	p := parser{text: text}
	return p.value()
}

type parser struct {
	text string
	pos  int
	// Set once the text stops being a prefix of valid JSON. Everything read
	// before that point is kept, and nothing after it is trusted.
	stopped bool
}

func (p *parser) done() bool { return p.stopped || p.pos >= len(p.text) }

func (p *parser) skipSpace() {
	for p.pos < len(p.text) {
		switch p.text[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

func (p *parser) value() (any, bool) {
	p.skipSpace()
	if p.done() {
		return nil, false
	}

	switch c := p.text[p.pos]; {
	case c == '{':
		return p.object(), true
	case c == '[':
		return p.array(), true
	case c == '"':
		s, _ := p.string()
		return s, true
	case c == '-' || (c >= '0' && c <= '9'):
		return p.number()
	case c == 't':
		return p.literal("true", true)
	case c == 'f':
		return p.literal("false", false)
	case c == 'n':
		return p.literal("null", nil)
	default:
		p.stopped = true
		return nil, false
	}
}

func (p *parser) object() map[string]any {
	p.pos++ // {
	object := map[string]any{}

	for {
		p.skipSpace()
		if p.done() {
			return object
		}
		switch p.text[p.pos] {
		case '}':
			p.pos++
			return object
		case ',':
			p.pos++
			continue
		case '"':
		default:
			p.stopped = true
			return object
		}

		key, closed := p.string()
		if !closed {
			return object
		}
		p.skipSpace()
		if p.done() {
			return object
		}
		if p.text[p.pos] != ':' {
			p.stopped = true
			return object
		}
		p.pos++

		value, ok := p.value()
		if !ok {
			return object
		}
		object[key] = value
	}
}

func (p *parser) array() []any {
	p.pos++ // [
	array := []any{}

	for {
		p.skipSpace()
		if p.done() {
			return array
		}
		switch p.text[p.pos] {
		case ']':
			p.pos++
			return array
		case ',':
			p.pos++
			continue
		}

		value, ok := p.value()
		if !ok {
			return array
		}
		array = append(array, value)
	}
}

// string reads a string, decoding its escapes. closed is false when the text
// ended before the closing quote; the string is then what there is of it,
// without any escape or character that was cut in half.
func (p *parser) string() (s string, closed bool) {
	p.pos++ // "
	var out strings.Builder

	for p.pos < len(p.text) {
		c := p.text[p.pos]
		switch {
		case c == '"':
			p.pos++
			return out.String(), true

		case c == '\\':
			if p.pos+1 >= len(p.text) {
				p.pos = len(p.text)
				return out.String(), false
			}
			if p.text[p.pos+1] == 'u' {
				r, size, ok := p.unicodeEscape(p.pos)
				if !ok {
					// Cut off mid-escape, or half of a surrogate pair.
					p.pos = len(p.text)
					return out.String(), false
				}
				out.WriteRune(r)
				p.pos += size
				continue
			}
			decoded, ok := simpleEscapes[p.text[p.pos+1]]
			if !ok {
				p.stopped = true
				return out.String(), false
			}
			out.WriteByte(decoded)
			p.pos += 2

		default:
			r, size := utf8.DecodeRuneInString(p.text[p.pos:])
			if r == utf8.RuneError && size <= 1 {
				// A character split across two chunks. It is whole in the
				// next prefix, so it is left out of this one.
				p.pos = len(p.text)
				return out.String(), false
			}
			out.WriteString(p.text[p.pos : p.pos+size])
			p.pos += size
		}
	}
	return out.String(), false
}

var simpleEscapes = map[byte]byte{
	'"': '"', '\\': '\\', '/': '/',
	'b': '\b', 'f': '\f', 'n': '\n', 'r': '\r', 't': '\t',
}

// unicodeEscape decodes the \uXXXX at start, and the second half of a
// surrogate pair if it is one. ok is false when the text ends first.
func (p *parser) unicodeEscape(start int) (r rune, size int, ok bool) {
	unit := func(at int) (rune, bool) {
		if at+6 > len(p.text) || p.text[at] != '\\' || p.text[at+1] != 'u' {
			return 0, false
		}
		n, err := strconv.ParseUint(p.text[at+2:at+6], 16, 16)
		return rune(n), err == nil
	}

	first, ok := unit(start)
	if !ok {
		return 0, 0, false
	}
	if !utf16.IsSurrogate(first) {
		return first, 6, true
	}

	second, ok := unit(start + 6)
	if !ok {
		if start+6 >= len(p.text) || len(p.text)-(start+6) < 6 {
			// The other half has not arrived yet.
			return 0, 0, false
		}
		// It has, and it is not the other half: an unpaired surrogate.
		return utf8.RuneError, 6, true
	}
	if pair := utf16.DecodeRune(first, second); pair != utf8.RuneError {
		return pair, 12, true
	}
	return utf8.RuneError, 6, true
}

// number keeps the longest prefix that is a number: "12." is 12 so far, and
// "-" alone is nothing yet.
func (p *parser) number() (any, bool) {
	start := p.pos
	for p.pos < len(p.text) && strings.IndexByte("+-0123456789.eE", p.text[p.pos]) >= 0 {
		p.pos++
	}

	for end := p.pos; end > start; end-- {
		if last := p.text[end-1]; last < '0' || last > '9' {
			continue
		}
		if n, err := strconv.ParseFloat(p.text[start:end], 64); err == nil {
			return n, true
		}
	}
	return nil, false
}

// literal reads true, false or null, completing one that has only begun.
func (p *parser) literal(word string, value any) (any, bool) {
	rest := p.text[p.pos:]
	if strings.HasPrefix(rest, word) {
		p.pos += len(word)
		return value, true
	}
	if strings.HasPrefix(word, rest) {
		p.pos = len(p.text)
		return value, true
	}
	p.stopped = true
	return nil, false
}
