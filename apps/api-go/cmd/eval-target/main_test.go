package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/llm"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// provider answers every call with one document, and keeps what it was sent.
func provider(status int, document string, sent *[]map[string]any) *llm.Client {
	return &llm.Client{
		Getenv: func(name string) string {
			if name == "OPENAI_API_KEY" {
				return "test-key"
			}
			return ""
		},
		HTTP: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			*sent = append(*sent, body)
			answer, _ := json.Marshal(map[string]any{
				"output": []any{map[string]any{"type": "message", "content": []any{
					map[string]any{"type": "output_text", "text": document},
				}}},
				"usage": map[string]any{
					"input_tokens": 1200, "output_tokens": 150,
					"input_tokens_details": map[string]any{"cached_tokens": 1000},
				},
			})
			return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(answer))}, nil
		})},
	}
}

func post(t *testing.T, handler http.Handler, path, body string) (int, map[string]any) {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
	var answer map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &answer); err != nil {
		t.Fatalf("%s answered something unreadable: %s", path, recorder.Body)
	}
	return recorder.Code, answer
}

func TestProposeReturnsTheModelsOwnEditsAndTheSplitItWasShown(t *testing.T) {
	var sent []map[string]any
	proposal := `{"sentences":[{"index":0,"edits":[{"type":"word-choice","original":"big","replacement":"substantial","reason":"More precise."}]},{"index":1,"edits":[]}]}`
	handler := routes(provider(http.StatusOK, proposal, &sent))

	status, answer := post(t, handler, "/propose", `{"text":"It had a big effect. We saw it.","option":"academic","known":["robust"]}`)
	if status != http.StatusOK {
		t.Fatalf("status %d: %v", status, answer)
	}

	want := `{"proposal":` + proposal + `,"sentences":["It had a big effect.","We saw it."],"usage":{"cachedInputTokens":1000,"inputTokens":1200,"outputTokens":150}}`
	got, _ := json.Marshal(answer)
	var w any
	_ = json.Unmarshal([]byte(want), &w)
	normal, _ := json.Marshal(w)
	if string(got) != string(normal) {
		t.Errorf("answered\n%s\nwant\n%s", got, normal)
	}

	// The call is the API's own: same model, and the bank is in the prompt.
	if len(sent) != 1 || sent[0]["model"] != llm.ProposeModel {
		t.Fatalf("sent %v", sent)
	}
	if asked, _ := json.Marshal(sent[0]["input"]); !strings.Contains(string(asked), "robust") {
		t.Error("the known words did not reach the prompt")
	}
}

func TestCardIsWrittenFromTheSensesItIsGiven(t *testing.T) {
	var sent []map[string]any
	card := `{"senseId":"s1","partOfSpeech":"adjective","definition":"Large enough to matter.","synonyms":[{"word":"considerable","nuance":"stresses amount"},{"word":"significant","nuance":"stresses importance"}],"useCases":["A substantial effect.","A substantial body of work."],"register":"formal","whyHere":"It says how large.","alternative":null}`
	handler := routes(provider(http.StatusOK, card, &sent))

	status, answer := post(t, handler, "/card", `{"word":"substantial","sentence":"It had a substantial effect.","reason":null,
		"senses":[{"senseId":"s0","partOfSpeech":"adjective","definition":"fairly large"},{"senseId":"s1","partOfSpeech":"adjective","definition":"of real importance","example":"a substantial gain"}],
		"synonyms":["considerable"]}`)
	if status != http.StatusOK {
		t.Fatalf("status %d: %v", status, answer)
	}
	if got, _ := answer["card"].(map[string]any); got["senseId"] != "s1" || got["alternative"] != nil {
		t.Errorf("card %v", answer["card"])
	}

	asked, _ := json.Marshal(sent[0]["input"])
	for _, part := range []string{"s1 (adjective): of real importance", "a substantial gain", "No change was proposed."} {
		if !strings.Contains(string(asked), part) {
			t.Errorf("the prompt is missing %q", part)
		}
	}
	if sent[0]["model"] != llm.CardModel {
		t.Errorf("called %v", sent[0]["model"])
	}
}

func TestAFailedCallSaysWhy(t *testing.T) {
	var sent []map[string]any
	handler := routes(provider(http.StatusBadRequest, "", &sent))

	status, answer := post(t, handler, "/propose", `{"text":"One sentence.","option":"academic"}`)
	if status != http.StatusBadGateway {
		t.Errorf("status %d, want 502", status)
	}
	if message, _ := answer["message"].(string); !strings.Contains(message, "400") {
		t.Errorf("message %q does not carry the provider's refusal", message)
	}
}
