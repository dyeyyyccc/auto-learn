// Package feedback reviews an answer to a lesson prompt and picks a lesson's
// target word.
package feedback

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"unicode"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/converse"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/dictionary"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/httpx"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/lesson"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/llm"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/propose"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/schema"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/telemetry"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/text"
)

// The most filler notes shown for one answer. More than this stops being
// advice and starts being a transcript of someone's nerves.
const maxFillerNotes = 3

// Response is the review of one answer.
type Response struct {
	// Absent when the answer had no sentence in it.
	FirstSentence  *string          `json:"firstSentence,omitempty"`
	PointFirst     bool             `json:"pointFirst"`
	PointFirstNote string           `json:"pointFirstNote"`
	Parts          []llm.LessonPart `json:"parts"`
	StructureNote  string           `json:"structureNote"`
	// Nil in a unit with no target word.
	WordUse *string `json:"wordUse"`
	// The sentences the review is of, or nil when there is no review.
	ReviewedText *string           `json:"reviewedText"`
	Review       *propose.Response `json:"review"`
	FillerNotes  []llm.FillerNote  `json:"fillerNotes"`
}

// Service reviews lesson answers.
type Service struct {
	model      *llm.Client
	propose    *propose.Service
	converse   *converse.Service
	dictionary *dictionary.Service
	telemetry  *telemetry.Counters
}

// New builds the service.
func New(model *llm.Client, proposals *propose.Service, partner *converse.Service, words *dictionary.Service, counters *telemetry.Counters) *Service {
	return &Service{model: model, propose: proposals, converse: partner, dictionary: words, telemetry: counters}
}

// SuggestWord picks a target word for a lesson, checked the same way a
// conversation's word is, and adds how it is said: a lesson's word is spoken.
func (s *Service) SuggestWord(ctx context.Context, request *schema.LessonWord) *converse.WordResponse {
	unit, _ := lesson.Find(request.Unit)
	found := s.converse.SuggestCheckedWord(ctx, llm.LessonWordSystemPrompt,
		llm.LessonWordUser(unit, request.Known), request.Known)
	if found.Word == nil {
		return found
	}

	pronunciation := s.dictionary.Pronunciation(ctx, found.Word.Word)
	found.Word.Pronunciation = &pronunciation
	return found
}

// Feedback reviews one answer: a verdict on its structure from the model,
// and the usual gated review of the sentences most worth rewriting.
func (s *Service) Feedback(ctx context.Context, request *schema.LessonFeedback) (*Response, error) {
	unit, _ := lesson.Find(request.Unit)
	prompt, ok := unit.Prompt(request.PromptID)
	if !ok {
		return nil, httpx.Fail(http.StatusBadRequest, "invalid_prompt", "That question is not part of this lesson.")
	}

	sentences := text.SplitSentences(request.Answer)
	word := ""
	if request.Word != nil {
		word = *request.Word
	}

	var verdict llm.ModelLessonVerdict
	usage, err := s.model.GenerateObject(ctx, llm.LessonFeedbackCall, llm.LessonFeedbackSystemPrompt,
		llm.LessonFeedbackUser(unit, prompt.Text, sentences, word), &verdict)
	if err != nil {
		log.Printf("[LessonService] lesson feedback failed: %v", err)
		return nil, httpx.Fail(http.StatusBadGateway, "upstream_failed",
			"Couldn't review that answer. Try again in a moment.")
	}
	s.telemetry.Spend(llm.ConverseModel, &usage)

	response := &Response{
		PointFirst:     verdict.PointFirst,
		PointFirstNote: verdict.PointFirstNote,
		Parts:          onlyHeard(verdict.Parts, request.Answer),
		StructureNote:  verdict.StructureNote,
		FillerNotes:    onlyRemovals(verdict.FillerNotes, request.Answer),
	}
	if len(sentences) > 0 {
		response.FirstSentence = &sentences[0]
	}
	if request.Word != nil {
		response.WordUse = &verdict.WordUse
	}
	if target, ok := rewriteTarget(sentences, verdict.WeakestSentence, word); ok {
		if review := s.review(ctx, target, request.Known); review != nil {
			response.ReviewedText, response.Review = &target, review
		}
	}
	return response, nil
}

// rewriteTarget picks what goes through the gate: the sentence the model
// found weakest, and the first one that uses the target word. A whole answer
// is far past the three-sentence cap, and these are the two a rewrite teaches
// the most from.
func rewriteTarget(sentences []string, weakest int, word string) (string, bool) {
	var chosen []int
	if weakest >= 0 && weakest < len(sentences) {
		chosen = append(chosen, weakest)
	}
	if word != "" {
		used := slices.IndexFunc(sentences, func(sentence string) bool {
			_, ok := text.FindUsedForm(sentence, word)
			return ok
		})
		if used >= 0 && !slices.Contains(chosen, used) {
			chosen = append(chosen, used)
		}
	}
	if len(chosen) == 0 {
		return "", false
	}

	slices.Sort(chosen)
	picked := make([]string, len(chosen))
	for i, index := range chosen {
		picked[i] = sentences[index]
	}
	return strings.Join(picked, " "), true
}

// review never fails the feedback: the verdict stands without a rewrite.
func (s *Service) review(ctx context.Context, target string, known []string) *propose.Response {
	if known == nil {
		known = []string{}
	}
	review, err := s.propose.Propose(ctx, &schema.Propose{Text: target, Option: converse.SpokenTransform, Known: known})
	if err != nil {
		var refusal *httpx.Error
		if !errors.As(err, &refusal) {
			log.Printf("[LessonService] lesson review failed: %v", err)
		}
		return nil
	}
	return review
}

// onlyRemovals keeps the filler notes that are true of this answer: the
// quote was really said, and the version without it only takes words away. A
// model asked to trim sometimes rewrites instead, and a rewrite presented as
// "drop the filler" teaches the wrong lesson.
func onlyRemovals(notes []llm.FillerNote, answer string) []llm.FillerNote {
	said := squash(answer)
	kept := []llm.FillerNote{}
	for _, note := range notes {
		from, to := words(note.Quote), words(note.Without)
		if len(to) == 0 || len(to) >= len(from) || !strings.Contains(said, squash(note.Quote)) {
			continue
		}
		if slices.ContainsFunc(to, func(word string) bool { return !slices.Contains(from, word) }) {
			continue
		}
		if kept = append(kept, note); len(kept) == maxFillerNotes {
			break
		}
	}
	return kept
}

// onlyHeard drops a quote the learner did not say. A part of the structure
// may be credited only with their own words.
func onlyHeard(parts []llm.LessonPart, answer string) []llm.LessonPart {
	said := squash(answer)
	heard := make([]llm.LessonPart, len(parts))
	for i, part := range parts {
		heard[i] = llm.LessonPart{Label: part.Label}
		if part.Quote == nil {
			continue
		}
		if quote := squash(*part.Quote); quote != "" && strings.Contains(said, quote) {
			heard[i].Quote = part.Quote
		}
	}
	return heard
}

func words(s string) []string {
	return strings.FieldsFunc(squash(s), func(r rune) bool { return r == ' ' })
}

// squash reduces text to what was said: lower case, no punctuation, single
// spaces. A transcript and a model's quote of it differ in exactly those.
func squash(s string) string {
	var kept strings.Builder
	for _, r := range s {
		switch {
		case r == '‘' || r == '’' || r == 'ʼ':
			kept.WriteRune('\'')
		case unicode.IsLetter(r) || unicode.IsNumber(r) || text.IsSpace(r) || r == '\'':
			kept.WriteRune(r)
		}
	}
	return strings.Join(text.Fields(text.Lower(kept.String())), " ")
}
