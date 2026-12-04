// Package schema is the shape of every request the API takes.
//
// Each Parse function checks a decoded JSON body against one schema and
// returns either the request or the refusal to send. The web app builds its
// requests from the same schemas in packages/shared, and shows a refusal's
// message as it arrives, so fields are checked in the order those schemas
// declare them and refused in the same words. contract/shared.json holds
// what the originals answer for several hundred bodies; the tests replay it.
//
// Unknown keys are ignored, as they are there.
package schema

import (
	"regexp"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/text"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/validate"
)

// TransformOptions are the four transforms. Every one preserves or increases
// text volume, which is why there is no "summarize": text volume is card
// volume is vocabulary learned.
var TransformOptions = []string{"grammar", "natural", "academic", "clearer"}

// Scenarios are where a conversation happens: rooms a university student
// actually has to talk in, and one drill.
var Scenarios = []string{"office-hours", "seminar", "group-project", "free-talk", "word-drill"}

const (
	// MaxKnownWords is how many banked words travel with a request. Enough
	// to cover a term's worth of learning, capped because the bank grows
	// without limit and a request should not.
	MaxKnownWords = 200
	// MaxHistoryTurns is how much of a conversation travels with each turn:
	// six exchanges, which covers the follow-up a reply is usually answering.
	MaxHistoryTurns = 12
	// MaxTurnChars bounds what a single spoken turn can cost. A minute of
	// speech is well under it.
	MaxTurnChars = 1000
	// MaxAnswerChars is generous for a three-minute spoken answer and exists
	// to bound the prompt for someone who pastes instead.
	MaxAnswerChars = 3000
	// MaxReplyChars is a long partner reply, for the local voice.
	MaxReplyChars = 1500
	// MaxWordChars is the longest thing that is still one word.
	MaxWordChars = 48
	// Units are numbered from one to this.
	LastUnit = 7
)

// Propose is a paste to review.
type Propose struct {
	Text   string `json:"text"`
	Option string `json:"option"`
	// Words this writer has already been taught, so a word banked last week
	// is not offered as if it were new. Nil when the client sent none: an
	// older client, a cleared browser, or a reader who has banked nothing.
	Known []string `json:"known"`
}

func ParsePropose(body any) (*Propose, error) {
	object, err := validate.Object(body)
	if err != nil {
		return nil, err
	}
	var r Propose

	if r.Text, err = validate.String(validate.Field(object, "text")); err != nil {
		return nil, err
	}
	if err = validate.Length(r.Text, 1, 0); err != nil {
		return nil, err
	}
	if r.Option, err = validate.Enum(validate.Field(object, "option"), TransformOptions); err != nil {
		return nil, err
	}
	if r.Known, err = optionalKnown(object); err != nil {
		return nil, err
	}
	return &r, nil
}

// Card asks for what is behind a gate, or about any other word.
type Card struct {
	// "suggestion": opening the gate on a tier-2 suggestion.
	// "lookup": tapping any other word out of curiosity.
	Kind      string `json:"kind"`
	SessionID string `json:"sessionId"`

	// For a suggestion.
	SuggestionID string `json:"suggestionId"`

	// For a lookup.
	SentenceIndex int    `json:"sentenceIndex"`
	Word          string `json:"word"`
}

func ParseCard(body any) (*Card, error) {
	object, err := validate.Object(body)
	if err != nil {
		return nil, err
	}
	var r Card

	switch kind, _ := validate.Field(object, "kind").(string); kind {
	case "suggestion", "lookup":
		r.Kind = kind
	default:
		return nil, validate.Invalid("Invalid discriminator value. Expected 'suggestion' | 'lookup'")
	}

	if r.SessionID, err = validate.String(validate.Field(object, "sessionId")); err != nil {
		return nil, err
	}
	if r.Kind == "suggestion" {
		if r.SuggestionID, err = validate.String(validate.Field(object, "suggestionId")); err != nil {
			return nil, err
		}
		return &r, nil
	}

	if r.SentenceIndex, err = validate.Int(validate.Field(object, "sentenceIndex")); err != nil {
		return nil, err
	}
	if r.Word, err = validate.String(validate.Field(object, "word")); err != nil {
		return nil, err
	}
	return &r, nil
}

// Turn is one thing said in a conversation.
type Turn struct {
	Role string `json:"role"` // "partner" or "learner"
	Text string `json:"text"`
}

// Converse is one spoken turn to answer and review.
type Converse struct {
	Scenario string `json:"scenario"`
	// Earlier turns, oldest first, the opener included. Not this one.
	History []Turn `json:"history"`
	// What the learner just said, after they had the chance to fix the
	// transcript.
	Utterance string   `json:"utterance"`
	Known     []string `json:"known"`
	// The word the learner was asked to use this turn. The drill sends it;
	// the rooms do not.
	Word *string `json:"word"`
}

func ParseConverse(body any) (*Converse, error) {
	object, err := validate.Object(body)
	if err != nil {
		return nil, err
	}
	var r Converse

	if r.Scenario, err = validate.Enum(validate.Field(object, "scenario"), Scenarios); err != nil {
		return nil, err
	}

	history, err := validate.List(validate.Field(object, "history"), MaxHistoryTurns)
	if err != nil {
		return nil, err
	}
	r.History = make([]Turn, len(history))
	for i, item := range history {
		turn, err := validate.Object(item)
		if err != nil {
			return nil, err
		}
		if r.History[i].Role, err = validate.Enum(validate.Field(turn, "role"), []string{"partner", "learner"}); err != nil {
			return nil, err
		}
		if r.History[i].Text, err = validate.String(validate.Field(turn, "text")); err != nil {
			return nil, err
		}
		if err = validate.Length(r.History[i].Text, 1, MaxTurnChars); err != nil {
			return nil, err
		}
	}

	if r.Utterance, err = trimmed(validate.Field(object, "utterance"), MaxTurnChars); err != nil {
		return nil, err
	}
	if r.Known, err = optionalKnown(object); err != nil {
		return nil, err
	}
	if word := validate.Field(object, "word"); word != validate.Missing {
		given, err := trimmed(word, MaxWordChars)
		if err != nil {
			return nil, err
		}
		r.Word = &given
	}
	return &r, nil
}

// SessionWord asks for a word to try using in a conversation.
type SessionWord struct {
	Scenario string `json:"scenario"`
	// The bank's lemmas, so the partner does not offer a word the learner
	// already has.
	Known []string `json:"known"`
}

func ParseSessionWord(body any) (*SessionWord, error) {
	object, err := validate.Object(body)
	if err != nil {
		return nil, err
	}
	var r SessionWord

	if r.Scenario, err = validate.Enum(validate.Field(object, "scenario"), Scenarios); err != nil {
		return nil, err
	}
	if r.Known, err = validate.Strings(validate.Field(object, "known"), MaxKnownWords); err != nil {
		return nil, err
	}
	return &r, nil
}

// LessonWord asks for a target word for a lesson.
type LessonWord struct {
	Unit  int      `json:"unit"`
	Known []string `json:"known"`
}

func ParseLessonWord(body any) (*LessonWord, error) {
	object, err := validate.Object(body)
	if err != nil {
		return nil, err
	}
	var r LessonWord

	if r.Unit, err = validate.IntBetween(validate.Field(object, "unit"), 1, LastUnit); err != nil {
		return nil, err
	}
	if r.Known, err = validate.Strings(validate.Field(object, "known"), MaxKnownWords); err != nil {
		return nil, err
	}
	return &r, nil
}

// LessonFeedback is an answer to a lesson prompt, typed or transcribed, to
// be reviewed.
type LessonFeedback struct {
	Unit int `json:"unit"`
	// Names the prompt, so the model is shown what was asked.
	PromptID string `json:"promptId"`
	Answer   string `json:"answer"`
	// The unit's target word, or nil in units that have none.
	Word  *string  `json:"word"`
	Known []string `json:"known"`
}

func ParseLessonFeedback(body any) (*LessonFeedback, error) {
	object, err := validate.Object(body)
	if err != nil {
		return nil, err
	}
	var r LessonFeedback

	if r.Unit, err = validate.IntBetween(validate.Field(object, "unit"), 1, LastUnit); err != nil {
		return nil, err
	}
	if r.PromptID, err = validate.String(validate.Field(object, "promptId")); err != nil {
		return nil, err
	}
	if r.Answer, err = trimmed(validate.Field(object, "answer"), MaxAnswerChars); err != nil {
		return nil, err
	}
	// Required, and may be null: "no target word" has to be said, not implied.
	if word := validate.Field(object, "word"); word != nil {
		given, err := validate.String(word)
		if err != nil {
			return nil, err
		}
		r.Word = &given
	}
	if r.Known, err = optionalKnown(object); err != nil {
		return nil, err
	}
	return &r, nil
}

// Letters, combining marks, apostrophes and hyphens: one word, in any script.
var oneWord = regexp.MustCompile(`^[\p{L}\p{M}'’-]+$`)

// ParseSpeakWord checks what /speak will pronounce.
//
// The route is unauthenticated and spends a provider key, so left open it is
// free text-to-speech for anyone who finds it. A rate limit only bounds how
// often someone can abuse it, not how expensively: one request could carry an
// essay. Constraining the input to a single word caps the cost of any single
// call, which is what makes the route safe to expose.
func ParseSpeakWord(word string) (string, error) {
	if err := validate.Length(word, 1, MaxWordChars); err != nil {
		return "", err
	}
	if !oneWord.MatchString(word) {
		return "", validate.Invalid("Ask for a single word.")
	}
	return word, nil
}

// SpeakReply is a whole reply, for the partner's voice. More than a word on
// purpose: it is only ever served by a local engine, so there is no provider
// key for a sentence to spend.
type SpeakReply struct {
	Text string `json:"text"`
}

func ParseSpeakReply(body any) (*SpeakReply, error) {
	object, err := validate.Object(body)
	if err != nil {
		return nil, err
	}
	var r SpeakReply
	if r.Text, err = trimmed(validate.Field(object, "text"), MaxReplyChars); err != nil {
		return nil, err
	}
	return &r, nil
}

// TelemetryEvents are the outcomes a browser may report.
var TelemetryEvents = []string{
	"suggestion_accepted", "suggestion_rejected", "drill_started", "drill_finished",
	"word_recalled", "word_forgotten", "said_back_matched", "said_back_missed",
}

// TelemetryEvent is one outcome only the browser saw.
type TelemetryEvent struct {
	Event string `json:"event"`
}

func ParseTelemetryEvent(body any) (*TelemetryEvent, error) {
	object, err := validate.Object(body)
	if err != nil {
		return nil, err
	}
	var r TelemetryEvent
	if r.Event, err = validate.Enum(validate.Field(object, "event"), TelemetryEvents); err != nil {
		return nil, err
	}
	return &r, nil
}

// trimmed reads a string that is trimmed before it is measured: one to max
// characters once the space around it is gone.
func trimmed(value any, max int) (string, error) {
	s, err := validate.String(value)
	if err != nil {
		return "", err
	}
	s = text.Trim(s)
	return s, validate.Length(s, 1, max)
}

// optionalKnown reads the banked words, which a request may leave out.
func optionalKnown(object map[string]any) ([]string, error) {
	known := validate.Field(object, "known")
	if known == validate.Missing {
		return nil, nil
	}
	return validate.Strings(known, MaxKnownWords)
}

// RecentTurns is the turns a request should carry on to the model: the most
// recent, oldest first.
//
// The oldest are dropped, not the newest, because the reply is to what was
// said last, and losing the opener matters less than losing the question the
// learner is answering.
func RecentTurns(turns []Turn) []Turn {
	return turns[max(0, len(turns)-MaxHistoryTurns):]
}
