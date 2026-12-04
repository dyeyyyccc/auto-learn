// Command eval-target lets the evals in /evals score this service's model
// calls.
//
// The evals score what the model wrote, and the API never sends that: the
// gate withholds a suggestion's wording, and edits that cannot be located are
// dropped. So the evals cannot be pointed at the API itself. This serves the
// two calls the API makes, with the same prompts, models, schemas, retries
// and deadlines, and answers with the model's output as it arrived.
//
// It is not part of the API and is never deployed: everything it returns is
// what the API exists to withhold.
//
//	go run ./cmd/eval-target            # http://localhost:3002, or $PORT
//	pnpm eval --target=http://localhost:3002
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/llm"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/text"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/wordnet"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "3002"
	}

	server := &http.Server{
		// Local only. This answers with withheld wording by design.
		Addr:              "127.0.0.1:" + port,
		Handler:           routes(&llm.Client{}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("[eval-target] listening on http://localhost:%s", port)
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("[eval-target] %v", err)
	}
}

// usage is a call's cost in the field names the evals already price.
type usage struct {
	InputTokens       int `json:"inputTokens"`
	CachedInputTokens int `json:"cachedInputTokens"`
	OutputTokens      int `json:"outputTokens"`
}

func spent(u llm.Usage) usage {
	return usage{InputTokens: u.InputTokens, CachedInputTokens: u.CachedInputTokens, OutputTokens: u.OutputTokens}
}

type proposeRequest struct {
	Text   string   `json:"text"`
	Option string   `json:"option"`
	Known  []string `json:"known"`
}

type proposeAnswer struct {
	// As this service split the text, which is what the model was shown.
	Sentences []string          `json:"sentences"`
	Proposal  llm.ModelProposal `json:"proposal"`
	Usage     usage             `json:"usage"`
}

type cardRequest struct {
	Word     string          `json:"word"`
	Sentence string          `json:"sentence"`
	Reason   *string         `json:"reason"`
	Senses   []wordnet.Sense `json:"senses"`
	Synonyms []string        `json:"synonyms"`
}

type cardAnswer struct {
	Card  llm.ModelCard `json:"card"`
	Usage usage         `json:"usage"`
}

func routes(model *llm.Client) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("POST /propose", handle(func(ctx context.Context, request proposeRequest) (any, error) {
		sentences := text.SplitSentences(request.Text)
		var proposal llm.ModelProposal
		used, err := model.GenerateObject(ctx, llm.ProposeCall,
			llm.ProposeSystem(request.Known),
			llm.ProposeUser(sentences, request.Option, request.Known),
			&proposal)
		if err != nil {
			return nil, err
		}
		return proposeAnswer{Sentences: sentences, Proposal: proposal, Usage: spent(used)}, nil
	}))

	mux.HandleFunc("POST /card", handle(func(ctx context.Context, request cardRequest) (any, error) {
		reason := ""
		if request.Reason != nil {
			reason = *request.Reason
		}
		var card llm.ModelCard
		used, err := model.GenerateObject(ctx, llm.CardCall, llm.CardSystemPrompt, llm.CardUser(llm.CardInput{
			Word:     request.Word,
			Sentence: request.Sentence,
			Senses:   request.Senses,
			Synonyms: request.Synonyms,
			Reason:   reason,
		}), &card)
		if err != nil {
			return nil, err
		}
		return cardAnswer{Card: card, Usage: spent(used)}, nil
	}))

	return mux
}

// handle reads a JSON request, runs the call, and writes its answer. A call
// that fails is a 502 carrying the reason: the evals record it against the
// case, and a failure with no reason cannot be told from a wrong answer.
func handle[T any](call func(context.Context, T) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request T
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&request); err != nil {
			write(w, http.StatusBadRequest, map[string]string{"message": "unreadable request: " + err.Error()})
			return
		}
		answer, err := call(r.Context(), request)
		if err != nil {
			log.Printf("[eval-target] %s failed: %v", r.URL.Path, err)
			write(w, http.StatusBadGateway, map[string]string{"message": err.Error()})
			return
		}
		write(w, http.StatusOK, answer)
	}
}

func write(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
