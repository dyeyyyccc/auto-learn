package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// TextCall is how one kind of text call is made: which model, how hard it
// thinks, how much it may write, and how long anyone will wait for it.
type TextCall struct {
	Model string
	// ReasoningEffort is "none" on the calls a reader waits for.
	ReasoningEffort string
	// PromptCacheKey groups requests that share a system prompt so the
	// provider can serve it from cache. Distinct per call type because the
	// prompts differ.
	PromptCacheKey string
	// MaxOutputTokens is part of the call, not a safety net: a truncated
	// generation is a different generation.
	MaxOutputTokens int
	MaxRetries      int
	// Timeout covers every attempt, and for a streamed call the stream too.
	Timeout time.Duration
	// Schema is the shape of the answer, for calls that return an object.
	Schema *Schema
}

// The calls the services make.
var (
	// ProposeCall runs on every submission with the reader watching a
	// spinner: the cheap model, reasoning off.
	ProposeCall = TextCall{
		Model:           ProposeModel,
		ReasoningEffort: "none",
		PromptCacheKey:  "auto-learn:propose:v1",
		MaxOutputTokens: 2000,
		MaxRetries:      MaxRetries,
		Timeout:         30 * time.Second,
		Schema:          ProposalSchema,
	}
	// CardCall fires after the reader has committed by opening a gate, so it
	// may think, and may take longer: they would rather wait than lose it.
	CardCall = TextCall{
		Model:           CardModel,
		ReasoningEffort: "low",
		PromptCacheKey:  "auto-learn:card:v1",
		MaxOutputTokens: 1200,
		MaxRetries:      MaxRetries,
		Timeout:         45 * time.Second,
		Schema:          CardSchema,
	}
	// ConverseCall answers someone who has just stopped talking. A reply is
	// one to three spoken sentences; anything near the cap is a monologue.
	ConverseCall = TextCall{
		Model:           ConverseModel,
		ReasoningEffort: "none",
		PromptCacheKey:  "auto-learn:converse:v1",
		MaxOutputTokens: 300,
		MaxRetries:      MaxRetriesVoice,
		Timeout:         20 * time.Second,
	}
	// WordCall asks for one word. The cap keeps a chatty answer from costing
	// a paragraph.
	WordCall = TextCall{
		Model:           ConverseModel,
		ReasoningEffort: "none",
		PromptCacheKey:  "auto-learn:session-word:v1",
		MaxOutputTokens: 16,
		MaxRetries:      MaxRetriesVoice,
		Timeout:         20 * time.Second,
	}
	// LessonFeedbackCall has room for a three-part unit and none for an essay
	// on someone's answer.
	LessonFeedbackCall = TextCall{
		Model:           ConverseModel,
		ReasoningEffort: "none",
		PromptCacheKey:  "auto-learn:lesson-feedback:v2",
		MaxOutputTokens: 900,
		MaxRetries:      MaxRetriesVoice,
		Timeout:         20 * time.Second,
		Schema:          LessonVerdictSchema,
	}
)

const (
	openAIURL        = "https://api.openai.com/v1"
	defaultOllamaURL = "http://localhost:11434/v1"
)

// openAIURL is where OpenAI is called: OPENAI_BASE_URL when set, as the
// TypeScript API's SDK reads it, for a proxy or a gateway in front of OpenAI.
func (c *Client) openAIURL() string {
	if base := strings.TrimRight(c.env("OPENAI_BASE_URL"), "/"); base != "" {
		return base
	}
	return openAIURL
}

// GenerateObject asks for a structured answer and stores it in out, which
// must match the call's schema. An answer that is not the shape asked for is
// an error, and is not asked for again.
func (c *Client) GenerateObject(ctx context.Context, call TextCall, system, prompt string, out any) (Usage, error) {
	text, usage, err := c.generate(ctx, call, system, prompt)
	if err != nil {
		return Usage{}, err
	}
	if err := call.Schema.decode(text, out); err != nil {
		return Usage{}, err
	}
	return usage, nil
}

// GenerateText asks for plain text. An empty answer is returned as it is; what
// to make of one is the caller's business.
func (c *Client) GenerateText(ctx context.Context, call TextCall, system, prompt string) (string, Usage, error) {
	call.Schema = nil
	return c.generate(ctx, call, system, prompt)
}

// StreamObject asks for a structured answer and returns it as it arrives.
// Only the opening of the stream is tried again; once the model has started
// writing, a failure is the stream's.
//
// The caller must read the stream to its end or break out of Partials: either
// releases the connection.
func (c *Client) StreamObject(ctx context.Context, call TextCall, system, prompt string) (*ObjectStream, error) {
	ctx, cancel := context.WithTimeout(ctx, call.Timeout)
	r, err := c.textRequest(call, system, prompt, true)
	if err != nil {
		cancel()
		return nil, err
	}
	response, err := c.send(ctx, r, call.MaxRetries)
	if err != nil {
		cancel()
		return nil, err
	}
	stream := ReadObjectStream(&cancelOnClose{ReadCloser: response.Body, cancel: cancel})
	stream.schema = call.Schema
	return stream, nil
}

func (c *Client) generate(ctx context.Context, call TextCall, system, prompt string) (string, Usage, error) {
	ctx, cancel := context.WithTimeout(ctx, call.Timeout)
	defer cancel()

	r, err := c.textRequest(call, system, prompt, false)
	if err != nil {
		return "", Usage{}, err
	}
	response, err := c.send(ctx, r, call.MaxRetries)
	if err != nil {
		return "", Usage{}, err
	}
	body, err := readAll(response)
	if err != nil {
		return "", Usage{}, err
	}
	if c.env("OLLAMA_MODEL") != "" {
		return readChatAnswer(body)
	}
	return readResponsesAnswer(body)
}

// textRequest writes the call for whichever provider is configured: OpenAI's
// Responses API, or, when OLLAMA_MODEL is set, a local Ollama model through
// the Chat Completions API it speaks. Ollama is free and offline, for running
// the app without a key.
func (c *Client) textRequest(call TextCall, system, prompt string, stream bool) (request, error) {
	var (
		url    string
		key    string
		fields map[string]any
	)

	if local := c.env("OLLAMA_MODEL"); local != "" {
		base := c.env("OLLAMA_BASE_URL")
		if base == "" {
			base = defaultOllamaURL
		}
		url, key = strings.TrimRight(base, "/")+"/chat/completions", "ollama"
		fields = map[string]any{
			"model":            local,
			"max_tokens":       call.MaxOutputTokens,
			"reasoning_effort": call.ReasoningEffort,
			"prompt_cache_key": call.PromptCacheKey,
			"messages": []any{
				map[string]any{"role": "system", "content": system},
				map[string]any{"role": "user", "content": prompt},
			},
		}
		if call.Schema != nil {
			fields["response_format"] = map[string]any{
				"type": "json_schema",
				"json_schema": map[string]any{
					"name":   "response",
					"strict": true,
					"schema": call.Schema.raw,
				},
			}
		}
		if stream {
			fields["stream"] = true
			fields["stream_options"] = map[string]any{"include_usage": true}
		}
	} else {
		url, key = c.openAIURL()+"/responses", c.env("OPENAI_API_KEY")
		if key == "" {
			return request{}, errors.New("OPENAI_API_KEY is not set")
		}
		reasoning := map[string]any{"effort": call.ReasoningEffort}
		if call.ReasoningEffort != "none" {
			reasoning["summary"] = "detailed"
		}
		fields = map[string]any{
			"model": call.Model,
			"input": []any{
				map[string]any{"role": "developer", "content": system},
				map[string]any{"role": "user", "content": []any{
					map[string]any{"type": "input_text", "text": prompt},
				}},
			},
			"max_output_tokens": call.MaxOutputTokens,
			"prompt_cache_key":  call.PromptCacheKey,
			"reasoning":         reasoning,
		}
		if call.Schema != nil {
			fields["text"] = map[string]any{"format": map[string]any{
				"type":   "json_schema",
				"name":   "response",
				"strict": true,
				"schema": call.Schema.raw,
			}}
		}
		if stream {
			fields["stream"] = true
		}
	}

	body, err := json.Marshal(fields)
	if err != nil {
		return request{}, err
	}
	return request{
		url:         url,
		header:      http.Header{"Authorization": {"Bearer " + key}},
		contentType: "application/json",
		body:        body,
	}, nil
}

// readResponsesAnswer takes the text and the cost out of a finished Responses
// API answer. A refusal carries no text, so it reads as an empty answer.
func readResponsesAnswer(body []byte) (string, Usage, error) {
	var answer struct {
		Output []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
		Usage *struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
			Details      struct {
				CachedTokens int `json:"cached_tokens"`
			} `json:"input_tokens_details"`
		} `json:"usage"`
		Error *providerError `json:"error"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return "", Usage{}, fmt.Errorf("the provider's answer is unreadable: %w", err)
	}
	if answer.Error != nil {
		return "", Usage{}, fmt.Errorf("the model failed: %s", answer.Error.Message)
	}

	var text strings.Builder
	for _, item := range answer.Output {
		if item.Type != "message" {
			continue
		}
		for _, part := range item.Content {
			if part.Type == "output_text" {
				text.WriteString(part.Text)
			}
		}
	}
	var usage Usage
	if u := answer.Usage; u != nil {
		usage = Usage{InputTokens: u.InputTokens, CachedInputTokens: u.Details.CachedTokens, OutputTokens: u.OutputTokens}
	}
	return text.String(), usage, nil
}

// readChatAnswer does the same for a Chat Completions answer.
func readChatAnswer(body []byte) (string, Usage, error) {
	var answer struct {
		Choices []struct {
			Message struct {
				Content *string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage *struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
			Details          struct {
				CachedTokens int `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
		Error *providerError `json:"error"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return "", Usage{}, fmt.Errorf("the provider's answer is unreadable: %w", err)
	}
	if answer.Error != nil {
		return "", Usage{}, fmt.Errorf("the model failed: %s", answer.Error.Message)
	}
	if len(answer.Choices) == 0 {
		return "", Usage{}, errors.New("the provider's answer has no choices in it")
	}

	text := ""
	if content := answer.Choices[0].Message.Content; content != nil {
		text = *content
	}
	var usage Usage
	if u := answer.Usage; u != nil {
		usage = Usage{InputTokens: u.PromptTokens, CachedInputTokens: u.Details.CachedTokens, OutputTokens: u.CompletionTokens}
	}
	return text, usage, nil
}
