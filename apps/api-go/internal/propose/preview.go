// Package propose turns a model's edits into what a reader may see.
//
// So far it holds the streaming preview: the part of /propose/stream that
// decides, while the model is still writing, what is safe to send.
package propose

import "slices"

// Tier 1: mechanical slips, fixed silently and shown in the diff.
var silentTypes = []string{"typo", "spacing", "punctuation"}

// Teasers say that a better wording exists without saying what it is. Built
// from the type, never from the model's text: the model's reason would give
// away the word being withheld.
var teasers = map[string]string{
	"grammar":     "grammar fix available",
	"word-choice": "stronger word available",
	"register":    "register could be more academic",
	"wordiness":   "this can be said in fewer words",
}

// FixEvent is a silent fix, previewed.
type FixEvent struct {
	Kind        string `json:"kind"` // "fix"
	Sentence    int    `json:"sentence"`
	Type        string `json:"type"`
	Original    string `json:"original"`
	Replacement string `json:"replacement"`
}

// GateEvent is a gated suggestion, previewed. It has no replacement field.
// That is the gate: the wording is not on the wire until a card releases it.
type GateEvent struct {
	Kind     string `json:"kind"` // "gate"
	Sentence int    `json:"sentence"`
	Type     string `json:"type"`
	Original string `json:"original"`
	Teaser   string `json:"teaser"`
}

// Preview turns half-written proposals into events that are safe to send.
// One Preview serves one stream: it remembers what it has already sent.
type Preview struct {
	// How many of each sentence's edits have been sent.
	emitted map[int]int
}

// NewPreview starts a preview for one stream.
func NewPreview() *Preview {
	return &Preview{emitted: map[int]int{}}
}

// Next returns the events a newer partial proposal adds.
//
// A streamed value can be a fragment: type may read "word-cho" and original
// may be the first half of the writer's phrase. The rule throughout is that a
// field is only trustworthy once the next one has begun. JSON is written in
// order, so replacement existing at all is the proof that original is closed.
// Every type is checked rather than trusted, because a fragment that is not
// yet a known type must not be classified, and classification is what decides
// whether a replacement may be sent.
func (p *Preview) Next(partial any) []any {
	var events []any

	sentences, _ := field(partial, "sentences").([]any)
	for _, sentence := range sentences {
		number, ok := field(sentence, "index").(float64)
		if !ok {
			continue
		}
		index := int(number)

		edits, _ := field(sentence, "edits").([]any)
		for next := p.emitted[index]; next < len(edits); next++ {
			event := toEvent(index, edits[next])
			// Order matters more than throughput: an edit that is not yet
			// safe to send stops the sentence instead of being skipped over.
			if event == nil {
				break
			}
			p.emitted[index] = next + 1
			events = append(events, event)
		}
	}
	return events
}

func toEvent(sentence int, edit any) any {
	original, ok := field(edit, "original").(string)
	if !ok {
		return nil
	}
	kind, _ := field(edit, "type").(string)
	replacement, begun := field(edit, "replacement").(string)

	if slices.Contains(silentTypes, kind) {
		// reason having begun is what proves replacement is finished.
		if _, finished := field(edit, "reason").(string); !begun || !finished {
			return nil
		}
		return FixEvent{Kind: "fix", Sentence: sentence, Type: kind, Original: original, Replacement: replacement}
	}

	teaser, gated := teasers[kind]
	if !gated {
		return nil
	}
	// Nothing withheld is read here, so replacement merely having started is
	// enough. Its value is never sent.
	if !begun {
		return nil
	}
	return GateEvent{Kind: "gate", Sentence: sentence, Type: kind, Original: original, Teaser: teaser}
}

// field reads one key of a partial object, or nil when the value is not an
// object or does not have it yet.
func field(value any, key string) any {
	object, _ := value.(map[string]any)
	return object[key]
}
