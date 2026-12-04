// Package converse is the speaking partner: it answers a spoken turn, reviews
// what the learner said, and offers words to try.
package converse

import (
	"context"
	"errors"
	"log"
	"net/http"
	"regexp"
	"slices"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/dictionary"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/httpx"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/llm"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/propose"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/schema"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/telemetry"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/text"
)

// SpokenTransform is the option speech is reviewed with. Someone talking
// wants to sound natural, not academic.
const SpokenTransform = "natural"

// Response is one answered turn.
type Response struct {
	Reply string `json:"reply"`
	// The review of what the learner said, or nil when there is none.
	Review *propose.Response `json:"review"`
	// Why there is no review: "too_many_sentences" or "unavailable".
	Skipped *string `json:"skipped"`
}

// Word is a word to try, with the meaning the dictionary gives it.
type Word struct {
	Word       string `json:"word"`
	Definition string `json:"definition"`
	// Set for a lesson's word only.
	Pronunciation *dictionary.Pronunciation `json:"pronunciation,omitempty"`
}

// WordResponse is a word to try, or none.
type WordResponse struct {
	Word *Word `json:"word"`
}

// Service is the speaking partner.
type Service struct {
	model      *llm.Client
	propose    *propose.Service
	dictionary *dictionary.Service
	telemetry  *telemetry.Counters
}

// New builds the service.
func New(model *llm.Client, proposals *propose.Service, words *dictionary.Service, counters *telemetry.Counters) *Service {
	return &Service{model: model, propose: proposals, dictionary: words, telemetry: counters}
}

// Converse answers one turn and reviews it, both at once: the reply is what
// the learner is waiting for, and the review must not hold it up.
func (s *Service) Converse(ctx context.Context, request *schema.Converse) (*Response, error) {
	type reviewed struct {
		review  *propose.Response
		skipped *string
	}
	feedback := make(chan reviewed, 1)
	go func() {
		review, skipped := s.review(ctx, request)
		feedback <- reviewed{review, skipped}
	}()

	reply, err := s.reply(ctx, request)
	result := <-feedback
	if err != nil {
		return nil, err
	}

	s.telemetry.Turn(result.review != nil)
	return &Response{Reply: reply, Review: result.review, Skipped: result.skipped}, nil
}

func (s *Service) reply(ctx context.Context, request *schema.Converse) (string, error) {
	system := llm.ConverseSystemPrompt
	if request.Scenario == "word-drill" {
		system = llm.WordDrillSystemPrompt
	}
	history := schema.RecentTurns(request.History)
	turns := make([]llm.Turn, len(history))
	for i, turn := range history {
		turns[i] = llm.Turn{Role: turn.Role, Text: turn.Text}
	}
	word := ""
	if request.Word != nil {
		word = *request.Word
	}

	answer, usage, err := s.model.GenerateText(ctx, llm.ConverseCall, system,
		llm.ConverseUser(request.Scenario, turns, request.Utterance, word))
	if err == nil {
		s.telemetry.Spend(llm.ConverseModel, &usage)
		if answer = text.Trim(answer); answer == "" {
			err = errors.New("empty reply")
		}
	}
	if err != nil {
		log.Printf("[ConverseService] converse reply failed: %v", err)
		return "", httpx.Fail(http.StatusBadGateway, "upstream_failed",
			"Your partner didn't answer. Try saying that again.")
	}
	return answer, nil
}

// review runs what was said through the same gate as a paste. It never
// fails the turn: a conversation with no review is still a conversation.
func (s *Service) review(ctx context.Context, request *schema.Converse) (*propose.Response, *string) {
	skipped := func(why string) (*propose.Response, *string) { return nil, &why }

	// Someone talking does not count their sentences. A long turn is
	// answered and simply not reviewed.
	if len(text.SplitSentences(request.Utterance)) > text.MaxSentences {
		return skipped("too_many_sentences")
	}

	review, err := s.propose.Propose(ctx, &schema.Propose{
		Text:   request.Utterance,
		Option: SpokenTransform,
		Known:  request.Known,
	})
	if err != nil {
		var refusal *httpx.Error
		if !errors.As(err, &refusal) {
			log.Printf("[ConverseService] converse review failed: %v", err)
		}
		return skipped("unavailable")
	}
	return review, nil
}

// SuggestWord offers a word to try using in a conversation.
func (s *Service) SuggestWord(ctx context.Context, request *schema.SessionWord) *WordResponse {
	return s.SuggestCheckedWord(ctx, llm.SessionWordSystemPrompt,
		llm.SessionWordUser(request.Scenario, request.Known), request.Known)
}

// Everything that is not part of a word: the model is asked for one word and
// sometimes adds a full stop or quotes.
var notWord = regexp.MustCompile(`[^\p{L}'-]`)

// SuggestCheckedWord asks the model for one word and offers it only if the
// dictionary knows it and the learner does not already have it. The meaning
// shown is the dictionary's, never the model's.
//
// It never fails. A word is an invitation, and a session with no word to try
// is still a session.
func (s *Service) SuggestCheckedWord(ctx context.Context, system, prompt string, known []string) *WordResponse {
	none := &WordResponse{}

	answer, usage, err := s.model.GenerateText(ctx, llm.WordCall, system, prompt)
	if err != nil {
		log.Printf("[ConverseService] session word failed: %v", err)
		return none
	}
	s.telemetry.Spend(llm.ConverseModel, &usage)

	fields := text.Fields(answer)
	if len(fields) == 0 {
		return none
	}
	word := text.Lower(notWord.ReplaceAllString(fields[0], ""))
	if word == "" {
		return none
	}
	if slices.ContainsFunc(known, func(have string) bool { return text.Lower(have) == word }) {
		return none
	}

	found := s.dictionary.Lookup(word)
	if found.Status != dictionary.Found || len(found.Entry.Senses) == 0 || found.Entry.Senses[0].Definition == "" {
		return none
	}
	return &WordResponse{Word: &Word{Word: word, Definition: found.Entry.Senses[0].Definition}}
}
