// Package telemetry counts what happens, in memory.
//
// Reset on restart. That is the right amount of machinery for now: these
// numbers only have to be good enough to answer "is anyone opening the cards,
// and does anyone arrive with an essay". Persist them when the answer starts
// mattering to someone other than us.
package telemetry

import (
	"math"
	"sync"
	"time"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/llm"
)

// Snapshot is the counters at one moment, in the shape GET /telemetry sends.
type Snapshot struct {
	Proposals          int     `json:"proposals"`
	OverflowAttempts   int     `json:"overflowAttempts"`
	CardsRequested     int     `json:"cardsRequested"`
	CardsDelivered     int     `json:"cardsDelivered"`
	CardsFailed        int     `json:"cardsFailed"`
	EditsDropped       int     `json:"editsDropped"`
	NotesOpened        int     `json:"notesOpened"`
	Lookups            int     `json:"lookups"`
	Dictations         int     `json:"dictations"`
	DictationsFailed   int     `json:"dictationsFailed"`
	Accepted           int     `json:"accepted"`
	Rejected           int     `json:"rejected"`
	SaidBackMatched    int     `json:"saidBackMatched"`
	SaidBackMissed     int     `json:"saidBackMissed"`
	DrillsStarted      int     `json:"drillsStarted"`
	DrillsFinished     int     `json:"drillsFinished"`
	WordsRecalled      int     `json:"wordsRecalled"`
	WordsForgotten     int     `json:"wordsForgotten"`
	InputTokens        int     `json:"inputTokens"`
	CachedInputTokens  int     `json:"cachedInputTokens"`
	OutputTokens       int     `json:"outputTokens"`
	SpendUSD           float64 `json:"spendUsd"`
	Pronunciations     int     `json:"pronunciations"`
	CharactersSpoken   int     `json:"charactersSpoken"`
	SecondsTranscribed float64 `json:"secondsTranscribed"`
	ConversationTurns  int     `json:"conversationTurns"`
	TurnsUnreviewed    int     `json:"turnsUnreviewed"`
	// When counting began: the moment this process started.
	Since string `json:"since"`
}

// Counters is safe for use from every request at once.
type Counters struct {
	mu     sync.Mutex
	counts Snapshot
}

// New starts counting from now.
func New() *Counters {
	return &Counters{counts: Snapshot{
		// JavaScript's toISOString, which is what the web app has been reading.
		Since: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	}}
}

func (c *Counters) add(change func(*Snapshot)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	change(&c.counts)
}

func (c *Counters) Proposal() { c.add(func(s *Snapshot) { s.Proposals++ }) }

// Overflow is an over-cap paste: the signal that decides whether essays are
// worth taking.
func (c *Counters) Overflow() { c.add(func(s *Snapshot) { s.OverflowAttempts++ }) }

// CardRequested is a gate clicked: intent, whatever happens next.
func (c *Counters) CardRequested() { c.add(func(s *Snapshot) { s.CardsRequested++ }) }

// CardDelivered is a card that actually reached the reader.
func (c *Counters) CardDelivered() { c.add(func(s *Snapshot) { s.CardsDelivered++ }) }

// CardFailed is a request that no card came back from.
func (c *Counters) CardFailed() { c.add(func(s *Snapshot) { s.CardsFailed++ }) }

// EditsDropped counts edits the model returned that could not be placed in
// the sentence. Per sentence, not per edit site: what matters is how much of a
// proposal was lost, not which loop dropped it.
func (c *Counters) EditsDropped(count int) {
	if count <= 0 {
		return
	}
	c.add(func(s *Snapshot) { s.EditsDropped += count })
}

func (c *Counters) NoteOpened() { c.add(func(s *Snapshot) { s.NotesOpened++ }) }
func (c *Counters) Lookup()     { c.add(func(s *Snapshot) { s.Lookups++ }) }

// Dictation is someone speaking instead of typing: the one voice number worth
// keeping, because it answers whether the feature is used at all.
func (c *Counters) Dictation() { c.add(func(s *Snapshot) { s.Dictations++ }) }

// DictationFailed is a recording that no transcript went back for, whichever
// end was at fault. From where the reader sits both are "I spoke and it did
// not work".
func (c *Counters) DictationFailed() { c.add(func(s *Snapshot) { s.DictationsFailed++ }) }

func (c *Counters) Accepted()        { c.add(func(s *Snapshot) { s.Accepted++ }) }
func (c *Counters) Rejected()        { c.add(func(s *Snapshot) { s.Rejected++ }) }
func (c *Counters) SaidBackMatched() { c.add(func(s *Snapshot) { s.SaidBackMatched++ }) }

// SaidBackMissed counts both kinds of miss: the learner's and the transcriber's.
func (c *Counters) SaidBackMissed() { c.add(func(s *Snapshot) { s.SaidBackMissed++ }) }

// DrillStarted, against DrillFinished, is how many drills are abandoned.
func (c *Counters) DrillStarted()  { c.add(func(s *Snapshot) { s.DrillsStarted++ }) }
func (c *Counters) DrillFinished() { c.add(func(s *Snapshot) { s.DrillsFinished++ }) }

// WordRecalled is self-marked at the card, after the word was shown.
func (c *Counters) WordRecalled()  { c.add(func(s *Snapshot) { s.WordsRecalled++ }) }
func (c *Counters) WordForgotten() { c.add(func(s *Snapshot) { s.WordsForgotten++ }) }

// Spend records the tokens and money of one model call.
//
// usage is nil when the provider did not report it. Accounting is not worth
// failing a request over, so that is simply not counted. A model missing from
// the price table is counted in tokens only: losing the tokens too would hide
// the fact that a model was changed without its price.
func (c *Counters) Spend(model string, usage *llm.Usage) {
	if usage == nil {
		return
	}
	usd, _ := llm.Cost(model, *usage)
	c.add(func(s *Snapshot) {
		s.InputTokens += usage.InputTokens
		s.CachedInputTokens += usage.CachedInputTokens
		s.OutputTokens += usage.OutputTokens
		s.SpendUSD += usd
	})
}

// Pronunciation is a word asked for out loud, whether or not it had to be
// synthesised. Separate from Spoke: this is "does anyone use the button",
// that is "what did it cost".
func (c *Counters) Pronunciation() { c.add(func(s *Snapshot) { s.Pronunciations++ }) }

// Spoke counts characters actually sent for synthesis. A cache hit sends none.
func (c *Counters) Spoke(characters int) {
	if characters <= 0 {
		return
	}
	c.add(func(s *Snapshot) { s.CharactersSpoken += characters })
}

// Transcribed counts audio actually transcribed, in seconds: the unit that
// route is billed in.
func (c *Counters) Transcribed(seconds float64) {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds <= 0 {
		return
	}
	c.add(func(s *Snapshot) { s.SecondsTranscribed += seconds })
}

// Turn is one learner turn answered by the speaking partner, reviewed or not.
func (c *Counters) Turn(reviewed bool) {
	c.add(func(s *Snapshot) {
		s.ConversationTurns++
		if !reviewed {
			s.TurnsUnreviewed++
		}
	})
}

// Snapshot is the counters as they stand.
func (c *Counters) Snapshot() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.counts
	// Fractions of a cent are noise at this scale, and a float that prints as
	// 0.030000000000000002 reads as a bug in the counter.
	s.SpendUSD = math.Round(s.SpendUSD*1e4) / 1e4
	s.SecondsTranscribed = math.Round(s.SecondsTranscribed*10) / 10
	return s
}

// Record counts an outcome the browser reported: taking a suggestion and
// recalling a word both happen entirely there, so it is the only thing that
// can report either. ok is false for an event that does not exist.
func (c *Counters) Record(event string) (ok bool) {
	record, ok := map[string]func(){
		"suggestion_accepted": c.Accepted,
		"suggestion_rejected": c.Rejected,
		"drill_started":       c.DrillStarted,
		"drill_finished":      c.DrillFinished,
		"word_recalled":       c.WordRecalled,
		"word_forgotten":      c.WordForgotten,
		"said_back_matched":   c.SaidBackMatched,
		"said_back_missed":    c.SaidBackMissed,
	}[event]
	if ok {
		record()
	}
	return ok
}

// Events are the outcomes a browser may report, in the order the web app's
// schema lists them. The order is part of the refusal message.
var Events = []string{
	"suggestion_accepted", "suggestion_rejected", "drill_started", "drill_finished",
	"word_recalled", "word_forgotten", "said_back_matched", "said_back_missed",
}
