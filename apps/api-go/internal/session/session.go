// Package session holds a proposal between /propose writing it and /card
// opening one of its gates.
//
// The JSON a session is stored as is the same JSON the TypeScript API stores,
// under the same Redis key, so that while both are running a card request can
// be answered by either of them whichever one wrote the proposal.
package session

import (
	"context"
	"crypto/rand"
	"fmt"
	"time"
)

// TTL is an hour: a session is meaningful only while someone reviews one
// paste.
const TTL = time.Hour

// SilentFix is a tier-1 fix, already applied to the sentence's text.
type SilentFix struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Original    string `json:"original"`
	Replacement string `json:"replacement"`
	Start       int    `json:"start"`
	End         int    `json:"end"`
	Note        string `json:"note"`
}

// Gated is a suggestion as the server holds it, including Replacement, which
// is deliberately absent from what the client is sent. Releasing it is what
// opening the card does.
type Gated struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Original    string `json:"original"`
	Start       int    `json:"start"`
	End         int    `json:"end"`
	Teaser      string `json:"teaser"`
	Replacement string `json:"replacement"`
	// The model's one-line rationale; seeds the card's "why here".
	Reason string `json:"reason"`
}

// Sentence is one sentence of a proposal.
type Sentence struct {
	Index    int    `json:"index"`
	Original string `json:"original"`
	// Tier-1 fixes already applied. Every span is an offset into this.
	Text        string      `json:"text"`
	SilentFixes []SilentFix `json:"silentFixes"`
	Gated       []Gated     `json:"gated"`
}

// Proposal is one stored session.
type Proposal struct {
	ID     string `json:"id"`
	Option string `json:"option"`
	// Milliseconds since the epoch, as the TypeScript API writes it.
	CreatedAt int64      `json:"createdAt"`
	Sentences []Sentence `json:"sentences"`
}

// Store is where sessions live. There are two, chosen at boot by whether
// REDIS_URL is set.
//
// Get reports a session that does not exist, has expired or cannot be read as
// found == false with no error: all three are the same thing to a reader, who
// is told the session has expired and asked for the sentence again. An error
// means the store itself could not be reached.
type Store interface {
	Create(ctx context.Context, option string, sentences []Sentence) (*Proposal, error)
	Get(ctx context.Context, id string) (proposal *Proposal, found bool, err error)
}

// FindSuggestion looks a gate up by id.
//
// Derived from Get, not stored separately. A suggestion index would be a
// second thing to expire, and one that outlived its sentences would hand the
// card service a replacement with no sentence to put it in.
func FindSuggestion(ctx context.Context, store Store, sessionID, suggestionID string) (*Sentence, *Gated, error) {
	proposal, found, err := store.Get(ctx, sessionID)
	if err != nil || !found {
		return nil, nil, err
	}
	for i := range proposal.Sentences {
		sentence := &proposal.Sentences[i]
		for j := range sentence.Gated {
			if sentence.Gated[j].ID == suggestionID {
				return sentence, &sentence.Gated[j], nil
			}
		}
	}
	return nil, nil, nil
}

// FindSentence looks a sentence up by its index in the paste.
func FindSentence(ctx context.Context, store Store, sessionID string, index int) (*Sentence, error) {
	proposal, found, err := store.Get(ctx, sessionID)
	if err != nil || !found {
		return nil, err
	}
	for i := range proposal.Sentences {
		if proposal.Sentences[i].Index == index {
			return &proposal.Sentences[i], nil
		}
	}
	return nil, nil
}

func build(option string, sentences []Sentence, now time.Time) *Proposal {
	// Never nil, so the stored JSON has [] where the TypeScript API has [],
	// not null.
	if sentences == nil {
		sentences = []Sentence{}
	}
	for i := range sentences {
		if sentences[i].SilentFixes == nil {
			sentences[i].SilentFixes = []SilentFix{}
		}
		if sentences[i].Gated == nil {
			sentences[i].Gated = []Gated{}
		}
	}
	return &Proposal{ID: NewID(), Option: option, CreatedAt: now.UnixMilli(), Sentences: sentences}
}

// NewID is a random version-4 UUID. A session id is the only thing standing
// between a stranger and someone's withheld wordings, so it comes from the
// system's secure source.
func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("session: no secure randomness: " + err.Error())
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
