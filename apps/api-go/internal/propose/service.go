// Package propose turns a model's edits into what a reader may see: silent
// fixes already applied, and gated suggestions with their wording withheld.
package propose

import (
	"context"
	"fmt"
	"iter"
	"log"
	"net/http"
	"slices"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/httpx"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/llm"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/schema"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/session"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/telemetry"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/text"
)

// Suggestion is a gated suggestion as the client is sent it. It has no
// replacement and no reason. That is the gate: the wording is not on the wire
// until a card releases it.
type Suggestion struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Original string `json:"original"`
	Start    int    `json:"start"`
	End      int    `json:"end"`
	Teaser   string `json:"teaser"`
}

// Sentence is one reviewed sentence.
type Sentence struct {
	Index    int    `json:"index"`
	Original string `json:"original"`
	// Silent fixes already applied. Every span is an offset into this.
	Text        string              `json:"text"`
	SilentFixes []session.SilentFix `json:"silentFixes"`
	Gated       []Suggestion        `json:"gated"`
}

// Response is a finished proposal.
type Response struct {
	SessionID string     `json:"sessionId"`
	Sentences []Sentence `json:"sentences"`
}

// DoneEvent closes a stream with the same payload the JSON route returns.
type DoneEvent struct {
	Kind     string    `json:"kind"` // "done"
	Response *Response `json:"response"`
}

// ErrorEvent closes a stream that failed after its status line was sent.
type ErrorEvent struct {
	Kind  string         `json:"kind"` // "error"
	Error httpx.APIError `json:"error"`
}

// Service reviews pastes.
type Service struct {
	model     *llm.Client
	sessions  session.Store
	telemetry *telemetry.Counters
}

// New builds the service.
func New(model *llm.Client, sessions session.Store, counters *telemetry.Counters) *Service {
	return &Service{model: model, sessions: sessions, telemetry: counters}
}

// Propose reviews one paste.
func (s *Service) Propose(ctx context.Context, request *schema.Propose) (*Response, error) {
	sentences, err := s.Prepare(request)
	if err != nil {
		return nil, err
	}

	var proposal llm.ModelProposal
	usage, err := s.model.GenerateObject(ctx, llm.ProposeCall,
		llm.ProposeSystem(request.Known),
		llm.ProposeUser(sentences, request.Option, request.Known),
		&proposal)
	if err != nil {
		log.Printf("[ProposeService] propose call failed: %v", err)
		return nil, upstreamFailed()
	}
	s.telemetry.Spend(llm.ProposeModel, &usage)

	return s.finish(ctx, sentences, &proposal, request.Option)
}

// Prepare is everything that can refuse a request, done before any work
// starts.
//
// Separate from Propose because the streaming route has to run these while it
// can still send a status line. Once the first byte of an NDJSON body is out,
// a 400 is no longer available and the refusal would have to be smuggled into
// the stream, where a client that stopped reading never sees it.
func (s *Service) Prepare(request *schema.Propose) ([]string, error) {
	sentences := text.SplitSentences(request.Text)

	if len(sentences) == 0 {
		return nil, httpx.Fail(http.StatusBadRequest, "empty_input", "Give me a sentence to work with.")
	}

	// The cap is enforced here, not in the UI. Refused, never truncated: a
	// silently truncated paste looks served and isn't.
	if count := len(sentences); count > text.MaxSentences {
		s.telemetry.Overflow()
		return nil, &httpx.Error{Status: http.StatusBadRequest, Body: httpx.APIError{
			Code:          "too_many_sentences",
			Message:       fmt.Sprintf("Bring me the one to three sentences you're unsure about — I found %d.", count),
			SentenceCount: &count,
		}}
	}

	return sentences, nil
}

// Stream sends the proposal as the model writes it. sentences is what
// Prepare returned.
//
// What crosses the wire early is a preview: no offsets, and nothing withheld
// is included. Offsets cannot be settled until every silent fix has been
// applied, and the gate's whole design is that the client never holds a
// tier-2 replacement, so the events carry neither, and "done" carries the
// same payload Propose returns. A bug here can make the wait less
// informative. It cannot change what the reader ends up reviewing.
//
// ctx ends when the reader goes away, so an abandoned tab stops billing.
func (s *Service) Stream(ctx context.Context, request *schema.Propose, sentences []string) iter.Seq[any] {
	return func(yield func(any) bool) {
		response, err := s.stream(ctx, request, sentences, yield)
		switch {
		case err == errStopped:
		case err == nil:
			yield(DoneEvent{Kind: "done", Response: response})
		case ctx.Err() != nil:
			// A reader who left is not a failure, and there is nobody to tell.
		default:
			// The status line is long gone, so the failure travels in the body.
			log.Printf("[ProposeService] propose stream failed: %v", err)
			yield(ErrorEvent{Kind: "error", Error: httpx.APIError{
				Code:    "upstream_failed",
				Message: "Could not reach the language model.",
			}})
		}
	}
}

// errStopped means the reader stopped taking events.
var errStopped = fmt.Errorf("the reader stopped")

func (s *Service) stream(ctx context.Context, request *schema.Propose, sentences []string, yield func(any) bool) (*Response, error) {
	answer, err := s.model.StreamObject(ctx, llm.ProposeCall,
		llm.ProposeSystem(request.Known),
		llm.ProposeUser(sentences, request.Option, request.Known))
	if err != nil {
		return nil, err
	}

	preview := NewPreview()
	for partial := range answer.Partials() {
		for _, event := range preview.Next(partial) {
			if !yield(event) {
				return nil, errStopped
			}
		}
	}

	var proposal llm.ModelProposal
	if err := answer.Decode(&proposal); err != nil {
		return nil, err
	}
	s.telemetry.Spend(llm.ProposeModel, answer.Usage())

	return s.finish(ctx, sentences, &proposal, request.Option)
}

// finish resolves offsets, opens the session, and drops what the gate
// withholds.
func (s *Service) finish(ctx context.Context, sentences []string, proposal *llm.ModelProposal, option string) (*Response, error) {
	stored := make([]session.Sentence, len(sentences))
	for index, sentence := range sentences {
		var edits []llm.ModelEdit
		if at := slices.IndexFunc(proposal.Sentences, func(m llm.ModelSentence) bool { return m.Index == index }); at >= 0 {
			edits = proposal.Sentences[at].Edits
		}
		stored[index] = s.resolveSentence(index, sentence, edits)
	}

	opened, err := s.sessions.Create(ctx, option, stored)
	if err != nil {
		return nil, err
	}
	s.telemetry.Proposal()

	response := &Response{SessionID: opened.ID, Sentences: make([]Sentence, len(stored))}
	for i, sentence := range stored {
		// Replacement and Reason are dropped here. This is the gate.
		gated := make([]Suggestion, len(sentence.Gated))
		for j, g := range sentence.Gated {
			gated[j] = Suggestion{ID: g.ID, Type: g.Type, Original: g.Original, Start: g.Start, End: g.End, Teaser: g.Teaser}
		}
		response.Sentences[i] = Sentence{
			Index:       sentence.Index,
			Original:    sentence.Original,
			Text:        sentence.Text,
			SilentFixes: sentence.SilentFixes,
			Gated:       gated,
		}
	}
	return response, nil
}

// resolveSentence turns model edits into a reviewable sentence.
//
// Silent fixes are applied first to produce the text; every span the client
// receives is an offset into that string. The model never reports offsets.
// Each edit is located by searching for its original, and an edit that cannot
// be found is dropped, not guessed at: a guess corrupts the sentence.
func (s *Service) resolveSentence(index int, original string, edits []llm.ModelEdit) session.Sentence {
	revised := original
	var applied []llm.ModelEdit
	for _, edit := range edits {
		if !slices.Contains(silentTypes, edit.Type) {
			continue
		}
		span, ok := text.LocateSpan(revised, edit.Original, 0)
		if !ok {
			continue
		}
		revised = text.Slice(revised, 0, span.Start) + edit.Replacement + text.Slice(revised, span.End, text.Len(revised))
		applied = append(applied, edit)
	}

	// Located again in the final text, so earlier replacements cannot leave
	// stale offsets behind.
	cursor := 0
	silentFixes := []session.SilentFix{}
	for _, edit := range applied {
		span, ok := text.LocateSpan(revised, edit.Replacement, cursor)
		if !ok {
			continue
		}
		cursor = span.End
		silentFixes = append(silentFixes, session.SilentFix{
			ID:          session.NewID(),
			Type:        edit.Type,
			Original:    edit.Original,
			Replacement: edit.Replacement,
			Start:       span.Start,
			End:         span.End,
			Note:        edit.Reason,
		})
	}

	gated := []session.Gated{}
	for _, edit := range edits {
		if slices.Contains(silentTypes, edit.Type) {
			continue
		}
		span, ok := text.LocateSpan(revised, edit.Original, 0)
		if !ok {
			continue
		}
		gated = append(gated, session.Gated{
			ID:       session.NewID(),
			Type:     edit.Type,
			Original: edit.Original,
			Start:    span.Start,
			End:      span.End,
			// Built from the type, never from the model's text: the model's
			// reason would give away the word being withheld.
			Teaser:      teasers[edit.Type],
			Replacement: edit.Replacement,
			Reason:      edit.Reason,
		})
	}

	// Counted by difference, not at each skip: what matters is how much of
	// the model's proposal never reached the reader, and that is the same
	// number however it went missing, whether an unlocatable span or a silent
	// fix applied to the text that could not then be reported.
	s.telemetry.EditsDropped(len(edits) - len(silentFixes) - len(gated))

	return session.Sentence{Index: index, Original: original, Text: revised, SilentFixes: silentFixes, Gated: gated}
}

func upstreamFailed() error {
	return httpx.Fail(http.StatusBadGateway, "upstream_failed", "Could not reach the language model.")
}
