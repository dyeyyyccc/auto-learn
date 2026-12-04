package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/lesson"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/wordnet"
)

// What the TypeScript API's SDK puts on the wire for each call, and what it
// makes of each answer, recorded by apps/api/src/contract/model.test.ts.
type recordedModel struct {
	Prompts recordedPrompts `json:"prompts"`
	Calls   []recordedCall  `json:"calls"`
}

type recordedCall struct {
	Name string            `json:"name"`
	Env  map[string]string `json:"env"`
	Call struct {
		Kind   string `json:"kind"`
		Use    string `json:"use"`
		System string `json:"system"`
		Prompt string `json:"prompt"`
		Text   string `json:"text"`
		Audio  string `json:"audio"`
	} `json:"call"`
	Replies []struct {
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
		JSON    json.RawMessage   `json:"json"`
		SSE     *string           `json:"sse"`
		Text    *string           `json:"text"`
		Base64  *string           `json:"base64"`
		Network bool              `json:"network"`
	} `json:"replies"`
	Requests []recordedRequest `json:"requests"`
	Waits    []float64         `json:"waits"`
	Result   struct {
		Failed            bool            `json:"failed"`
		Hung              bool            `json:"hung"`
		Object            json.RawMessage `json:"object"`
		Text              *string         `json:"text"`
		Usage             *recordedUsage  `json:"usage"`
		Audio             string          `json:"audio"`
		MediaType         string          `json:"mediaType"`
		DurationInSeconds *float64        `json:"durationInSeconds"`
	} `json:"result"`
}

type recordedUsage struct {
	InputTokens       int `json:"inputTokens"`
	CachedInputTokens int `json:"cachedInputTokens"`
	OutputTokens      int `json:"outputTokens"`
}

type recordedRequest struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	JSON    any               `json:"json,omitempty"`
	Form    []recordedField   `json:"form,omitempty"`
}

type recordedField struct {
	Name     string `json:"name"`
	Value    string `json:"value,omitempty"`
	Filename string `json:"filename,omitempty"`
	Type     string `json:"type,omitempty"`
	Base64   string `json:"base64,omitempty"`
}

func loadModelRecord(t *testing.T) recordedModel {
	t.Helper()
	raw, err := os.ReadFile("../../../../contract/model.json")
	if err != nil {
		t.Fatalf("reading the record: %v", err)
	}
	var record recordedModel
	if err := json.Unmarshal(raw, &record); err != nil {
		t.Fatalf("parsing the record: %v", err)
	}
	return record
}

// replay answers requests from a recorded case and keeps what was sent.
type replay struct {
	t        *testing.T
	recorded recordedCall
	sent     []recordedRequest
}

func (p *replay) RoundTrip(r *http.Request) (*http.Response, error) {
	p.sent = append(p.sent, describe(p.t, r))
	if len(p.sent) > len(p.recorded.Replies) {
		p.t.Errorf("request %d, but only %d replies were recorded", len(p.sent), len(p.recorded.Replies))
		return nil, errors.New("no reply recorded")
	}
	reply := p.recorded.Replies[len(p.sent)-1]
	if reply.Network {
		return nil, errors.New("connect: connection refused")
	}

	header := http.Header{}
	for name, value := range reply.Headers {
		header.Set(name, value)
	}
	var body []byte
	switch {
	case reply.JSON != nil:
		header.Set("Content-Type", "application/json")
		body = reply.JSON
	case reply.Base64 != nil:
		body, _ = base64.StdEncoding.DecodeString(*reply.Base64)
	case reply.SSE != nil:
		body = []byte(*reply.SSE)
	case reply.Text != nil:
		body = []byte(*reply.Text)
	}
	status := reply.Status
	if status == 0 {
		status = http.StatusOK
	}
	return &http.Response{
		StatusCode: status,
		Header:     header,
		Body:       io.NopCloser(bytes.NewReader(body)),
		Request:    r,
	}, nil
}

// describe reduces a request to the parts the record holds.
func describe(t *testing.T, r *http.Request) recordedRequest {
	t.Helper()
	sent := recordedRequest{Method: r.Method, URL: r.URL.String(), Headers: map[string]string{}}
	for _, name := range []string{"authorization", "xi-api-key"} {
		if value := r.Header.Get(name); value != "" {
			sent.Headers[name] = value
		}
	}
	body, _ := io.ReadAll(r.Body)

	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		t.Fatalf("content type %q: %v", r.Header.Get("Content-Type"), err)
	}
	if mediaType != "multipart/form-data" {
		sent.Headers["content-type"] = r.Header.Get("Content-Type")
		if err := json.Unmarshal(body, &sent.JSON); err != nil {
			t.Fatalf("the request body is not JSON: %v", err)
		}
		return sent
	}

	form := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	for {
		part, err := form.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("reading the form: %v", err)
		}
		content, _ := io.ReadAll(part)
		field := recordedField{Name: part.FormName()}
		if part.FileName() == "" {
			field.Value = string(content)
		} else {
			field.Filename = part.FileName()
			field.Type = part.Header.Get("Content-Type")
			field.Base64 = base64.StdEncoding.EncodeToString(content)
		}
		sent.Form = append(sent.Form, field)
	}
	return sent
}

var textCalls = map[string]TextCall{
	"propose":        ProposeCall,
	"card":           CardCall,
	"lessonFeedback": LessonFeedbackCall,
	"converse":       ConverseCall,
	"sessionWord":    WordCall,
}

func TestCallsMatchTheRecord(t *testing.T) {
	record := loadModelRecord(t)
	if len(record.Calls) < 80 {
		t.Fatalf("only %d recorded calls", len(record.Calls))
	}

	for _, recorded := range record.Calls {
		t.Run(recorded.Name, func(t *testing.T) {
			env := map[string]string{"OPENAI_API_KEY": "test-openai-key"}
			for name, value := range recorded.Env {
				env[name] = value
			}
			transport := &replay{t: t, recorded: recorded}
			var waits []float64
			client := &Client{
				HTTP:   &http.Client{Transport: transport},
				Getenv: func(name string) string { return env[name] },
				Sleep: func(_ context.Context, d time.Duration) error {
					waits = append(waits, float64(d)/float64(time.Millisecond))
					return nil
				},
			}

			got, err := makeCall(client, recorded)
			want := recorded.Result

			// A call the SDK leaves hanging is one that failed; here it says so.
			if want.Failed || want.Hung {
				if err == nil {
					t.Errorf("succeeded with %+v, but the recorded call failed", got)
				}
			} else if err != nil {
				t.Errorf("failed: %v", err)
			} else {
				compareResult(t, got, recorded)
			}

			if len(transport.sent) != len(recorded.Requests) {
				t.Fatalf("made %d requests, recorded %d", len(transport.sent), len(recorded.Requests))
			}
			for i, sent := range transport.sent {
				compareRequest(t, i, sent, recorded.Requests[i])
			}
			if !reflect.DeepEqual(waits, recorded.Waits) && len(waits)+len(recorded.Waits) > 0 {
				t.Errorf("waited %v ms between attempts, recorded %v", waits, recorded.Waits)
			}
		})
	}
}

type callResult struct {
	object any
	text   string
	usage  Usage
	audio  Audio
	heard  Transcript
}

func makeCall(client *Client, recorded recordedCall) (callResult, error) {
	ctx := context.Background()
	call := recorded.Call
	var result callResult
	var err error

	switch call.Kind {
	case "object", "objectStream":
		config := textCalls[call.Use]
		var out any
		switch call.Use {
		case "propose":
			out = &ModelProposal{}
		case "card":
			out = &ModelCard{}
		default:
			out = &ModelLessonVerdict{}
		}
		if call.Kind == "object" {
			result.usage, err = client.GenerateObject(ctx, config, call.System, call.Prompt, out)
		} else {
			var stream *ObjectStream
			if stream, err = client.StreamObject(ctx, config, call.System, call.Prompt); err == nil {
				for range stream.Partials() {
				}
				if err = stream.Decode(out); err == nil && stream.Usage() != nil {
					result.usage = *stream.Usage()
				}
			}
		}
		result.object = out
	case "text":
		result.text, result.usage, err = client.GenerateText(ctx, textCalls[call.Use], call.System, call.Prompt)
	case "speech":
		result.audio, err = client.Speak(ctx, call.Text)
	case "partnerSpeech":
		result.audio, err = client.SpeakReply(ctx, call.Text)
	case "transcribe":
		audio, _ := base64.StdEncoding.DecodeString(call.Audio)
		result.heard, err = client.Transcribe(ctx, audio)
	}
	return result, err
}

func compareResult(t *testing.T, got callResult, recorded recordedCall) {
	t.Helper()
	want := recorded.Result

	if want.Object != nil {
		encoded, _ := json.Marshal(got.object)
		if !sameJSON(encoded, want.Object) {
			t.Errorf("object:\n got %s\nwant %s", encoded, want.Object)
		}
	}
	if want.Usage != nil {
		if got.usage != (Usage{want.Usage.InputTokens, want.Usage.CachedInputTokens, want.Usage.OutputTokens}) {
			t.Errorf("usage: got %+v, want %+v", got.usage, *want.Usage)
		}
	}
	switch recorded.Call.Kind {
	case "text":
		if got.text != *want.Text {
			t.Errorf("text: got %q, want %q", got.text, *want.Text)
		}
	case "speech", "partnerSpeech":
		if audio := base64.StdEncoding.EncodeToString(got.audio.Bytes); audio != want.Audio || got.audio.MediaType != want.MediaType {
			t.Errorf("audio: got %s %s, want %s %s", got.audio.MediaType, audio, want.MediaType, want.Audio)
		}
	case "transcribe":
		if got.heard.Text != *want.Text {
			t.Errorf("transcript: got %q, want %q", got.heard.Text, *want.Text)
		}
		switch {
		case want.DurationInSeconds == nil && got.heard.HasSeconds:
			t.Errorf("duration: got %v, want none", got.heard.Seconds)
		case want.DurationInSeconds != nil && (!got.heard.HasSeconds || got.heard.Seconds != *want.DurationInSeconds):
			t.Errorf("duration: got %v (%v), want %v", got.heard.Seconds, got.heard.HasSeconds, *want.DurationInSeconds)
		}
	}
}

func compareRequest(t *testing.T, i int, got, want recordedRequest) {
	t.Helper()
	// The record holds the address as written; a client sends it escaped.
	if parsed, err := url.Parse(want.URL); err == nil {
		want.URL = parsed.String()
	}
	if got.Method != want.Method || got.URL != want.URL {
		t.Errorf("request %d: %s %s, recorded %s %s", i, got.Method, got.URL, want.Method, want.URL)
	}
	if !reflect.DeepEqual(got.Headers, want.Headers) {
		t.Errorf("request %d headers: %v, recorded %v", i, got.Headers, want.Headers)
	}
	if !reflect.DeepEqual(got.JSON, want.JSON) {
		gotJSON, _ := json.Marshal(got.JSON)
		wantJSON, _ := json.Marshal(want.JSON)
		t.Errorf("request %d body:\n got %s\nwant %s", i, gotJSON, wantJSON)
	}
	if !reflect.DeepEqual(got.Form, want.Form) {
		t.Errorf("request %d form:\n got %+v\nwant %+v", i, got.Form, want.Form)
	}
}

func sameJSON(a, b []byte) bool {
	var left, right any
	if json.Unmarshal(a, &left) != nil || json.Unmarshal(b, &right) != nil {
		return false
	}
	return reflect.DeepEqual(left, right)
}

type recordedPrompts struct {
	System                map[string]string `json:"system"`
	TransformInstructions map[string]string `json:"transformInstructions"`
	ScenarioContext       map[string]string `json:"scenarioContext"`
	ProposeUser           []struct {
		Sentences []string `json:"sentences"`
		Option    string   `json:"option"`
		Known     []string `json:"known"`
		Prompt    string   `json:"prompt"`
	} `json:"proposeUser"`
	CardUser []struct {
		Input struct {
			Word     string          `json:"word"`
			Sentence string          `json:"sentence"`
			Senses   []wordnet.Sense `json:"senses"`
			Synonyms []string        `json:"synonyms"`
			Reason   *string         `json:"reason"`
		} `json:"input"`
		Prompt string `json:"prompt"`
	} `json:"cardUser"`
	ConverseUser []struct {
		Input struct {
			Scenario string `json:"scenario"`
			History  []struct {
				Role string `json:"role"`
				Text string `json:"text"`
			} `json:"history"`
			Utterance string `json:"utterance"`
			Word      string `json:"word"`
		} `json:"input"`
		Prompt string `json:"prompt"`
	} `json:"converseUser"`
	SessionWordUser []struct {
		Scenario string   `json:"scenario"`
		Known    []string `json:"known"`
		Prompt   string   `json:"prompt"`
	} `json:"sessionWordUser"`
	LessonWordUser []struct {
		Unit   int      `json:"unit"`
		Known  []string `json:"known"`
		Prompt string   `json:"prompt"`
	} `json:"lessonWordUser"`
	LessonFeedbackUser []struct {
		Unit      int      `json:"unit"`
		Question  string   `json:"question"`
		Sentences []string `json:"sentences"`
		Word      *string  `json:"word"`
		Prompt    string   `json:"prompt"`
	} `json:"lessonFeedbackUser"`
}

func TestPromptsMatchTheRecord(t *testing.T) {
	prompts := loadModelRecord(t).Prompts
	bank := []string{"robust", "salient"}

	system := map[string]string{
		"propose":         ProposeSystem(nil),
		"proposeWithBank": ProposeSystem(bank),
		"card":            CardSystemPrompt,
		"converse":        ConverseSystemPrompt,
		"wordDrill":       WordDrillSystemPrompt,
		"sessionWord":     SessionWordSystemPrompt,
		"lessonWord":      LessonWordSystemPrompt,
		"lessonFeedback":  LessonFeedbackSystemPrompt,
	}
	if !reflect.DeepEqual(system, prompts.System) {
		for name, want := range prompts.System {
			if system[name] != want {
				t.Errorf("system prompt %q differs from the record", name)
			}
		}
		t.Errorf("%d system prompts here, %d recorded", len(system), len(prompts.System))
	}
	if !reflect.DeepEqual(transformInstructions, prompts.TransformInstructions) {
		t.Error("the transform instructions differ from the record")
	}
	if !reflect.DeepEqual(scenarioContext, prompts.ScenarioContext) {
		t.Error("the scenario contexts differ from the record")
	}

	same := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s:\n got %q\nwant %q", what, got, want)
		}
	}
	checked := 0
	for _, c := range prompts.ProposeUser {
		same("propose "+c.Option, ProposeUser(c.Sentences, c.Option, c.Known), c.Prompt)
		checked++
	}
	for _, c := range prompts.CardUser {
		reason := ""
		if c.Input.Reason != nil {
			reason = *c.Input.Reason
		}
		same("card "+c.Input.Word, CardUser(CardInput{
			Word: c.Input.Word, Sentence: c.Input.Sentence, Senses: c.Input.Senses,
			Synonyms: c.Input.Synonyms, Reason: reason,
		}), c.Prompt)
		checked++
	}
	for _, c := range prompts.ConverseUser {
		var history []Turn
		for _, turn := range c.Input.History {
			history = append(history, Turn{Role: turn.Role, Text: turn.Text})
		}
		same("converse "+c.Input.Scenario, ConverseUser(c.Input.Scenario, history, c.Input.Utterance, c.Input.Word), c.Prompt)
		checked++
	}
	for _, c := range prompts.SessionWordUser {
		same("session word "+c.Scenario, SessionWordUser(c.Scenario, c.Known), c.Prompt)
		checked++
	}
	for _, c := range prompts.LessonWordUser {
		unit, ok := lesson.Find(c.Unit)
		if !ok {
			t.Fatalf("no unit %d", c.Unit)
		}
		same("lesson word", LessonWordUser(unit, c.Known), c.Prompt)
		checked++
	}
	for _, c := range prompts.LessonFeedbackUser {
		unit, _ := lesson.Find(c.Unit)
		word := ""
		if c.Word != nil {
			word = *c.Word
		}
		same("lesson feedback", LessonFeedbackUser(unit, c.Question, c.Sentences, word), c.Prompt)
		checked++
	}
	if checked < 50 {
		t.Errorf("only %d prompts checked", checked)
	}
}

func TestTheSchemasSentAreTheOnesRecorded(t *testing.T) {
	// The schema text in this package was generated from the record; this
	// catches the record moving on without it.
	record := loadModelRecord(t)
	for _, recorded := range record.Calls {
		if recorded.Call.Kind != "object" || len(recorded.Requests) == 0 || recorded.Env["OLLAMA_MODEL"] != "" {
			continue
		}
		body, _ := recorded.Requests[0].JSON.(map[string]any)
		format, _ := body["text"].(map[string]any)["format"].(map[string]any)
		want, _ := json.Marshal(format["schema"])
		if got := textCalls[recorded.Call.Use].Schema.raw; !sameJSON(got, want) {
			t.Errorf("%s: the schema here is not the one recorded", recorded.Name)
		}
	}
	if !strings.Contains(string(CardSchema.raw), `"minItems":2`) {
		t.Error("the card schema lost its synonym bounds")
	}
}
