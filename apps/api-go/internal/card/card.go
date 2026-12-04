// Package card opens a gate: it releases a suggestion's wording, with either
// a dictionary-grounded card about the word or a one-line note about the
// rule.
package card

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"iter"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/cache"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/dictionary"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/httpx"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/llm"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/schema"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/session"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/telemetry"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/text"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/wordnet"
)

const (
	cacheSize = 5_000
	cacheFor  = 24 * time.Hour
)

// Card is a word, explained from the dictionary's own senses.
type Card struct {
	Word          string                   `json:"word"`
	Lemma         string                   `json:"lemma"`
	PartOfSpeech  string                   `json:"partOfSpeech"`
	Definition    string                   `json:"definition"`
	SenseID       string                   `json:"senseId"`
	Synonyms      []llm.SynonymNuance      `json:"synonyms"`
	UseCases      []string                 `json:"useCases"`
	Register      string                   `json:"register"`
	WhyHere       *string                  `json:"whyHere"`
	Pronunciation dictionary.Pronunciation `json:"pronunciation"`
}

// Note is what a grammar or wordiness gate teaches: a rule, in one line.
type Note struct {
	Corrected string `json:"corrected"`
	Note      string `json:"note"`
}

// Response is an opened gate. Exactly one of Card and Note is set, named by
// Kind.
type Response struct {
	Kind string `json:"kind"` // "card" or "note"
	Card *Card  `json:"card,omitempty"`
	Note *Note  `json:"note,omitempty"`
	// The wording the gate was withholding, or nil for a word the reader
	// looked up themselves.
	Replacement *string `json:"replacement"`
	Alternative *string `json:"alternative"`
}

// The events of a streamed card.
type (
	DefinitionEvent struct {
		Kind         string `json:"kind"` // "definition"
		Word         string `json:"word"`
		PartOfSpeech string `json:"partOfSpeech"`
		Definition   string `json:"definition"`
	}
	SynonymEvent struct {
		Kind   string `json:"kind"` // "synonym"
		Word   string `json:"word"`
		Nuance string `json:"nuance"`
	}
	ExampleEvent struct {
		Kind string `json:"kind"` // "example"
		Text string `json:"text"`
	}
	DoneEvent struct {
		Kind     string    `json:"kind"` // "done"
		Response *Response `json:"response"`
	}
	ErrorEvent struct {
		Kind  string `json:"kind"` // "error"
		Error any    `json:"error"`
	}
)

// target is which word the card is about, and what opening it releases.
type target struct {
	word string
	// Every word in the change that could be the lesson, best first. The
	// dictionary decides between them: it is the only thing that knows which
	// of "Our data indicate that" it has an entry for.
	//
	// Empty when the change teaches no word anyone could look up: a
	// determiner, a preposition, an auxiliary. Such a gate is a rule, not
	// vocabulary, so it takes the note path with grammar and wordiness.
	candidates  []string
	sentence    string
	replacement *string
	// The model's one-line rationale from /propose, or empty.
	reason string
	// "suggestion" or "lookup".
	kind string
	// Empty for a lookup.
	suggestionType string
}

// Prepared is the outcome of everything that can be decided before the model
// runs.
//
// Ready is set for a note and for a cache hit. Both are answers already, and
// both routes return them without generating anything.
type Prepared struct {
	Ready *Response

	target target
	entry  *wordnet.Entry
	key    string
	// Started in Prepare and read at assembly. It comes from a different
	// source over the network, and the generation about to run takes several
	// seconds: long enough to cover it for free.
	sound <-chan dictionary.Pronunciation
}

// Service opens gates.
type Service struct {
	model      *llm.Client
	sessions   session.Store
	dictionary *dictionary.Service
	telemetry  *telemetry.Counters

	// Keyed by word and sentence. The sense cannot be the key: it is chosen
	// by the model, using the sentence, so it is unknown until after the call
	// the cache exists to avoid. Word and sentence makes reopening a card
	// free and still shares across readers who write the same phrase, which
	// for stock academic sentences is not rare.
	cards *cache.Cache[Response]
}

// New builds the service.
func New(model *llm.Client, sessions session.Store, words *dictionary.Service, counters *telemetry.Counters) *Service {
	return &Service{
		model:      model,
		sessions:   sessions,
		dictionary: words,
		telemetry:  counters,
		cards:      cache.New[Response](cacheSize, cacheFor),
	}
}

// Prepare is everything that can refuse the request, and everything already
// known.
//
// Split out because the streaming route has to run all of it while it can
// still send a status code: an expired session, a word the dictionary does
// not carry, a grammar gate that needs no model call at all. Once the first
// byte of an NDJSON body is out, none of those can be a status any more.
func (s *Service) Prepare(ctx context.Context, request *schema.Card) (*Prepared, error) {
	t, err := s.resolveTarget(ctx, request)
	if err != nil {
		return nil, err
	}

	// Grammar and wordiness cost nothing extra. /propose already wrote the
	// in-context reason, and that one line is what either has to teach, so
	// there is no dictionary lookup and no second model call. Both return a
	// note, so nothing lands in the word bank: a corrected verb is not
	// vocabulary the writer learned, and neither is a sentence that was
	// shortened.
	//
	// A third case joins them: a word-choice or register gate whose entire
	// change is a function word. "our experiment" to "the experiment" is a
	// sound register fix, and its lesson is a determiner, which is nothing a
	// dictionary can be asked about. A note says the true thing at no cost.
	if t.suggestionType == "grammar" || t.suggestionType == "wordiness" || len(t.candidates) == 0 {
		s.telemetry.NoteOpened()
		note := t.reason
		if note == "" {
			note = "Grammatical correction."
			if t.suggestionType == "wordiness" {
				note = "Says the same thing in fewer words."
			}
		}
		return &Prepared{Ready: &Response{
			Kind:        "note",
			Note:        &Note{Corrected: t.word, Note: note},
			Replacement: t.replacement,
		}}, nil
	}

	// Intent, counted before anything can fail: the reader clicked.
	s.telemetry.CardRequested()
	if t.kind == "lookup" {
		s.telemetry.Lookup()
	}

	// Asked before the card cache, because which word this card is about is
	// not known until the dictionary has been asked. Senses come from WordNet
	// on local disk behind their own cache, so this is cheap.
	word, found := s.firstKnown(t.candidates)

	if found.Status == dictionary.Unavailable {
		s.telemetry.CardFailed()
		return nil, httpx.Fail(http.StatusBadGateway, "upstream_failed",
			"I couldn't reach the dictionary just now. Try that word again in a moment.")
	}

	// Candidates that exist and are all unknown is a different fact from
	// having no candidates at all, and only the second is a construction.
	// This one is the grounding refusing to guess, which is the behaviour the
	// whole card path is built on.
	if found.Status == dictionary.Absent {
		s.telemetry.CardFailed()
		return nil, httpx.Fail(http.StatusUnprocessableEntity, "no_dictionary_entry",
			"I couldn't find \""+t.word+"\" in the dictionary, so I won't guess at what it means.")
	}

	key := cacheKey(word, t.sentence)
	if cached, ok := s.cards.Get(key); ok {
		// A cached card still has to release the right replacement: the same
		// word can be cached from a lookup and later opened as a gate.
		s.telemetry.CardDelivered()
		cached.Replacement = t.replacement
		return &Prepared{Ready: &cached}, nil
	}

	// The subject narrows to the word the dictionary answered about, so the
	// card is written about "greater", not "far greater effect".
	t.word = word

	sound := make(chan dictionary.Pronunciation, 1)
	go func() {
		// Not tied to the request: what is learned here is cached for the
		// next reader of the same word, and the fetch bounds itself.
		sound <- s.dictionary.Pronunciation(context.WithoutCancel(ctx), word)
	}()

	return &Prepared{target: t, entry: found.Entry, key: key, sound: sound}, nil
}

// firstKnown is the first candidate the dictionary has an entry for.
//
// An unreadable dictionary stops the walk immediately. Carrying on would turn
// "the dictionary is down" into "none of these words exist", which is the
// false statement the three statuses exist to prevent.
func (s *Service) firstKnown(candidates []string) (string, dictionary.Retrieval) {
	for _, word := range candidates {
		retrieved := s.dictionary.Lookup(word)
		if retrieved.Status != dictionary.Absent {
			return word, retrieved
		}
	}
	return "", dictionary.Retrieval{Status: dictionary.Absent}
}

// Build opens a gate in one answer.
func (s *Service) Build(ctx context.Context, request *schema.Card) (*Response, error) {
	prepared, err := s.Prepare(ctx, request)
	if err != nil {
		return nil, err
	}
	if prepared.Ready != nil {
		return prepared.Ready, nil
	}

	var generated llm.ModelCard
	usage, err := s.model.GenerateObject(ctx, llm.CardCall, llm.CardSystemPrompt, prepared.prompt(), &generated)
	if err != nil {
		// Counted separately so a flaky model cannot pass for engagement.
		s.telemetry.CardFailed()
		log.Printf("[CardService] card call failed for %q: %v", prepared.target.word, err)
		return nil, httpx.Fail(http.StatusBadGateway, "upstream_failed", "Could not build the card.")
	}
	s.telemetry.Spend(llm.CardModel, &usage)

	response, err := s.assemble(prepared, &generated)
	if err != nil {
		s.telemetry.CardFailed()
		return nil, err
	}
	s.telemetry.CardDelivered()
	return response, nil
}

// Stream is the same card, sent as the model writes it.
//
// A card takes several seconds, and the definition, which is the line the
// reader clicked for, is finished long before the examples are.
//
// Nothing is withheld here the way it is on /propose: by this point the gate
// has opened. What still holds is that the events are a preview. Nothing is
// built from them, "done" carries the same payload Build returns, and a
// client that ignored every preview would be correct.
//
// ctx ends when the reader closes the card, so an abandoned one stops
// billing.
func (s *Service) Stream(ctx context.Context, prepared *Prepared) iter.Seq[any] {
	return func(yield func(any) bool) {
		if prepared.Ready != nil {
			yield(DoneEvent{Kind: "done", Response: prepared.Ready})
			return
		}

		response, err := s.stream(ctx, prepared, yield)
		switch {
		case err == errStopped:
		case err == nil:
			s.telemetry.CardDelivered()
			yield(DoneEvent{Kind: "done", Response: response})
		case ctx.Err() != nil:
			// A reader who left is not a failure, and there is nobody to tell.
		default:
			s.telemetry.CardFailed()
			log.Printf("[CardService] card stream failed for %q: %v", prepared.target.word, err)
			var body any = httpx.APIError{Code: "upstream_failed", Message: "Could not build the card."}
			var refusal *httpx.Error
			if errors.As(err, &refusal) {
				body = refusal.Body
			}
			yield(ErrorEvent{Kind: "error", Error: body})
		}
	}
}

// errStopped means the reader stopped taking events.
var errStopped = errors.New("the reader stopped")

func (s *Service) stream(ctx context.Context, prepared *Prepared, yield func(any) bool) (*Response, error) {
	answer, err := s.model.StreamObject(ctx, llm.CardCall, llm.CardSystemPrompt, prepared.prompt())
	if err != nil {
		return nil, err
	}

	var sent progress
	for partial := range answer.Partials() {
		for _, event := range prepared.preview(partial, &sent) {
			if !yield(event) {
				return nil, errStopped
			}
		}
	}

	var generated llm.ModelCard
	if err := answer.Decode(&generated); err != nil {
		return nil, err
	}
	s.telemetry.Spend(llm.CardModel, answer.Usage())
	return s.assemble(prepared, &generated)
}

func (p *Prepared) prompt() string {
	return llm.CardUser(llm.CardInput{
		Word:     p.target.word,
		Sentence: p.target.sentence,
		Senses:   p.entry.Senses,
		Synonyms: p.entry.Synonyms,
		Reason:   p.target.reason,
	})
}

func (p *Prepared) offers(senseID string) bool {
	return slices.ContainsFunc(p.entry.Senses, func(sense wordnet.Sense) bool { return sense.SenseID == senseID })
}

// progress is how much of a card a stream has sent.
type progress struct {
	definition bool
	synonyms   int
	examples   int
}

var partsOfSpeech = []string{"noun", "verb", "adjective", "adverb"}

// preview turns a half-written card into events that are safe to send.
//
// Same rule as the propose stream: a field is only trustworthy once the next
// one has begun, JSON being written in order. The senseId is checked before
// anything at all is sent. It is the first field generated, and the senses on
// offer are already known, so a card grounded in a sense that was never
// supplied is caught before the reader has been shown a definition for it.
func (p *Prepared) preview(partial any, sent *progress) []any {
	card, _ := partial.(map[string]any)

	// partOfSpeech having begun is what proves senseId is finished.
	senseID, ok := card["senseId"].(string)
	partOfSpeech, begun := card["partOfSpeech"]
	if !ok || !begun || !p.offers(senseID) {
		return nil
	}

	var events []any
	_, synonymsBegun := card["synonyms"]
	_, useCasesBegun := card["useCases"]
	_, registerBegun := card["register"]

	if !sent.definition {
		kind, _ := partOfSpeech.(string)
		definition, written := card["definition"].(string)
		// synonyms having begun is what proves definition is finished.
		if !slices.Contains(partsOfSpeech, kind) || !written || !synonymsBegun {
			return nil
		}
		sent.definition = true
		events = append(events, DefinitionEvent{Kind: "definition", Word: p.target.word, PartOfSpeech: kind, Definition: definition})
	}

	// The last element is only closed once the next field has started.
	synonyms, _ := card["synonyms"].([]any)
	settled := len(synonyms) - 1
	if useCasesBegun {
		settled = len(synonyms)
	}
	for ; sent.synonyms < settled; sent.synonyms++ {
		synonym, _ := synonyms[sent.synonyms].(map[string]any)
		word, _ := synonym["word"].(string)
		nuance, written := synonym["nuance"].(string)
		if word == "" || !written {
			return events
		}
		events = append(events, SynonymEvent{Kind: "synonym", Word: word, Nuance: nuance})
	}

	useCases, _ := card["useCases"].([]any)
	settled = len(useCases) - 1
	if registerBegun {
		settled = len(useCases)
	}
	for ; sent.examples < settled; sent.examples++ {
		example, written := useCases[sent.examples].(string)
		if !written {
			return events
		}
		events = append(events, ExampleEvent{Kind: "example", Text: example})
	}
	return events
}

// assemble turns the model's object into the response, and guards the
// grounding claim: if it returned a senseId that was not supplied, the card
// is not dictionary-backed.
func (s *Service) assemble(prepared *Prepared, generated *llm.ModelCard) (*Response, error) {
	if !prepared.offers(generated.SenseID) {
		return nil, httpx.Fail(http.StatusBadGateway, "upstream_failed", "The model picked a meaning that was not on offer.")
	}

	card := &Card{
		Word:         prepared.target.word,
		Lemma:        prepared.entry.Word,
		PartOfSpeech: generated.PartOfSpeech,
		Definition:   generated.Definition,
		SenseID:      generated.SenseID,
		Synonyms:     generated.Synonyms,
		UseCases:     generated.UseCases,
		Register:     generated.Register,
		// Word-derived, not request-derived, so unlike the replacement it is
		// safe to keep on the cached card.
		Pronunciation: <-prepared.sound,
	}
	if prepared.target.kind != "lookup" {
		card.WhyHere = generated.WhyHere
	}

	response := Response{Kind: "card", Card: card, Alternative: generated.Alternative}
	s.cards.Set(prepared.key, response)

	response.Replacement = prepared.target.replacement
	return &response, nil
}

// resolveTarget works out which word the card is about.
//
// For a gated suggestion that is the replacement: the word being introduced
// is the one worth learning, not the one being replaced.
func (s *Service) resolveTarget(ctx context.Context, request *schema.Card) (target, error) {
	if request.Kind == "suggestion" {
		sentence, suggestion, err := session.FindSuggestion(ctx, s.sessions, request.SessionID, request.SuggestionID)
		if err != nil {
			return target{}, err
		}
		if suggestion == nil {
			return target{}, httpx.Fail(http.StatusBadRequest, "suggestion_not_found",
				"That suggestion has expired. Submit the sentence again.")
		}

		// The word, not the span. A gate may cover a phrase ("big effect"
		// becomes "significant effect") and a dictionary has entries for
		// words.
		candidates := text.WordsToTeach(suggestion.Original, suggestion.Replacement)

		// The fallback is the note's subject: when nothing here can be
		// looked up, "the experiment" is what the reader is being shown, and
		// there is no single word to put a heading on.
		word := suggestion.Replacement
		if len(candidates) > 0 {
			word = candidates[0]
		}
		return target{
			word:       word,
			candidates: candidates,
			sentence:   sentence.Text,
			// What gets spliced into the sentence is still the whole
			// replacement. Only the card's subject narrows.
			replacement:    &suggestion.Replacement,
			reason:         suggestion.Reason,
			kind:           "suggestion",
			suggestionType: suggestion.Type,
		}, nil
	}

	sentence, err := session.FindSentence(ctx, s.sessions, request.SessionID, request.SentenceIndex)
	if err != nil {
		return target{}, err
	}
	if sentence == nil {
		return target{}, httpx.Fail(http.StatusBadRequest, "session_not_found", "That session has expired.")
	}
	if !strings.Contains(text.Lower(sentence.Text), text.Lower(request.Word)) {
		return target{}, httpx.Fail(http.StatusBadRequest, "word_not_in_sentence", "That word is not in this sentence.")
	}

	return target{
		word: request.Word,
		// A word the reader tapped themselves. They chose it, so it is looked
		// up whatever class it belongs to, and a tap on "the" is answered by
		// the dictionary saying so.
		candidates: []string{request.Word},
		sentence:   sentence.Text,
		kind:       "lookup",
	}, nil
}

func cacheKey(word, sentence string) string {
	sum := sha256.Sum256([]byte(text.Lower(word) + "|" + text.Trim(sentence)))
	return hex.EncodeToString(sum[:])
}
