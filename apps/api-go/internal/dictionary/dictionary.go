// Package dictionary is where a word card's facts come from: senses out of
// WordNet on local disk, pronunciation from Free Dictionary over the network.
//
// Which source is which is the design. A card cannot be written without
// senses, so they do not depend on anyone's uptime. Pronunciation can be
// missing without costing the reader the card, so the network sits where its
// failure is cosmetic.
package dictionary

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/cache"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/text"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/wordnet"
)

// Status is how a lookup ended. "WordNet has no entry" and "the lookup did not
// work" are different facts, and a reader is told different things for each.
type Status int

const (
	Found Status = iota
	Absent
	Unavailable
)

// Retrieval is the outcome of a lookup. Entry is set only when Status is Found.
type Retrieval struct {
	Status Status
	Entry  *wordnet.Entry
}

// Senses is the part of WordNet the service reads.
type Senses interface {
	Lookup(word string) (*wordnet.Entry, error)
}

const (
	// FreeDictionaryURL is where pronunciation is asked for, word appended.
	FreeDictionaryURL = "https://api.dictionaryapi.dev/api/v2/entries/en"

	cacheSize            = 10_000
	cacheFor             = 24 * time.Hour
	pronunciationTimeout = 2500 * time.Millisecond
	maxPronunciationBody = 2 << 20
)

// Service answers lookups, remembering what it has already been asked.
type Service struct {
	senses Senses
	client *http.Client
	url    string

	entries *cache.Cache[*wordnet.Entry]
	// Separate, because it is filled from a different source that may not answer.
	sounds *cache.Cache[Pronunciation]
}

// New returns a service reading senses from the given database. A nil
// database is allowed: every lookup then reports Unavailable.
func New(senses Senses) *Service {
	return &Service{
		senses:  senses,
		client:  http.DefaultClient,
		url:     FreeDictionaryURL,
		entries: cache.New[*wordnet.Entry](cacheSize, cacheFor),
		sounds:  cache.New[Pronunciation](cacheSize, cacheFor),
	}
}

// PronounceFrom points the service at another Free Dictionary, for tests.
func (s *Service) PronounceFrom(url string, client *http.Client) {
	s.url, s.client = url, client
}

// Lookup returns the word's senses and synonyms.
func (s *Service) Lookup(word string) Retrieval {
	key := text.Lower(word)

	if entry, ok := s.entries.Get(key); ok {
		return retrieval(entry)
	}

	if s.senses == nil {
		log.Printf("[DictionaryService] WordNet unreadable for %q: no database is open", key)
		return Retrieval{Status: Unavailable}
	}
	entry, err := s.senses.Lookup(key)
	if err != nil {
		// Deliberately not cached. A failure held for a day would outlive
		// whatever caused it by a very long way.
		log.Printf("[DictionaryService] WordNet unreadable for %q: %v", key, err)
		return Retrieval{Status: Unavailable}
	}

	s.entries.Set(key, entry)
	return retrieval(entry)
}

func retrieval(entry *wordnet.Entry) Retrieval {
	if entry == nil {
		return Retrieval{Status: Absent}
	}
	return Retrieval{Status: Found, Entry: entry}
}

// Pronunciation is best effort and never fails: every failure is silence, and
// silence is what the card already handles by synthesising the word.
//
// Start it before the model call and wait for it after; it costs no wall clock
// that the generation was not already spending.
func (s *Service) Pronunciation(ctx context.Context, word string) Pronunciation {
	key := text.Lower(word)

	if heard, ok := s.sounds.Get(key); ok {
		return heard
	}

	heard, keep, err := s.fetchPronunciation(ctx, key)
	if err != nil {
		log.Printf("[DictionaryService] no pronunciation for %q: %v", key, err)
	}
	if keep {
		s.sounds.Set(key, heard)
	}
	return heard
}

// fetchPronunciation reports whether the answer says something about the word
// and so is worth keeping.
func (s *Service) fetchPronunciation(ctx context.Context, key string) (heard Pronunciation, keep bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, pronunciationTimeout)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url+"/"+encodeURIComponent(key), nil)
	if err != nil {
		return Pronunciation{}, false, err
	}
	response, err := s.client.Do(request)
	if err != nil {
		return Pronunciation{}, false, err
	}
	defer response.Body.Close()

	// 404 is a real answer: this word has no recording.
	if response.StatusCode == http.StatusNotFound {
		return Pronunciation{}, true, nil
	}
	// Anything else says nothing about the word: a thirty-second outage
	// should not mute a word for a day.
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return Pronunciation{}, false, nil
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, maxPronunciationBody))
	if err != nil {
		return Pronunciation{}, false, err
	}
	var payload any
	if err := json.Unmarshal(body, &payload); err != nil {
		return Pronunciation{}, false, err
	}
	if _, isList := payload.([]any); !isList {
		return Pronunciation{}, false, nil
	}
	var entries []PhoneticSource
	if err := json.Unmarshal(body, &entries); err != nil {
		return Pronunciation{}, false, err
	}
	return PickPronunciation(entries), true, nil
}

// encodeURIComponent escapes as JavaScript's function of that name does.
func encodeURIComponent(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			strings.IndexByte("-_.!~*'()", c) >= 0:
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	return b.String()
}
