package validate_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/httpx"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/validate"
)

func message(t *testing.T, err error) string {
	t.Helper()
	var refusal *httpx.Error
	if !errors.As(err, &refusal) {
		t.Fatalf("not a refusal: %v", err)
	}
	if refusal.Status != http.StatusBadRequest {
		t.Errorf("status %d, want 400", refusal.Status)
	}
	body, ok := refusal.Body.(httpx.APIError)
	if !ok || body.Code != "invalid_request" {
		t.Fatalf("body %#v", refusal.Body)
	}
	return body.Message
}

func body(t *testing.T, text string) any {
	t.Helper()
	value, err := validate.Body(httptest.NewRequest(http.MethodPost, "/", strings.NewReader(text)))
	if err != nil {
		t.Fatalf("Body: %v", err)
	}
	return value
}

// The messages on the right are what Zod, which the TypeScript API validates
// with, says for each of these. The first two are also in the recorded
// contract.
func TestObjectRefusesInTheRecordedWords(t *testing.T) {
	cases := map[string]string{
		"":          "Invalid input: expected object, received undefined",
		"{not json": "Invalid input: expected object, received undefined",
		"null":      "Invalid input: expected object, received null",
		"[1]":       "Invalid input: expected object, received array",
		`"text"`:    "Invalid input: expected object, received string",
		"7":         "Invalid input: expected object, received number",
		"true":      "Invalid input: expected object, received boolean",
	}
	for text, want := range cases {
		_, err := validate.Object(body(t, text))
		if got := message(t, err); got != want {
			t.Errorf("body %q: %q, want %q", text, got, want)
		}
	}

	if object, err := validate.Object(body(t, `{"a":1}`)); err != nil || object["a"] != 1.0 {
		t.Errorf("an object was refused: %v", err)
	}
}

func TestEnumRefusesAnythingElseWithTheSameMessage(t *testing.T) {
	options := []string{"grammar", "natural"}
	want := `Invalid option: expected one of "grammar"|"natural"`

	for _, value := range []any{"summarize", "", 5.0, nil, validate.Missing, []any{"grammar"}} {
		_, err := validate.Enum(value, options)
		if got := message(t, err); got != want {
			t.Errorf("%#v: %q", value, got)
		}
	}
	if got, err := validate.Enum("natural", options); err != nil || got != "natural" {
		t.Errorf("an option was refused: %v", err)
	}
}

func TestStringNamesWhatItReceived(t *testing.T) {
	object, _ := validate.Object(body(t, `{"n":1,"z":null}`))

	_, err := validate.String(validate.Field(object, "text"))
	if got := message(t, err); got != "Invalid input: expected string, received undefined" {
		t.Errorf("a missing key: %q", got)
	}
	_, err = validate.String(validate.Field(object, "n"))
	if got := message(t, err); got != "Invalid input: expected string, received number" {
		t.Errorf("a number: %q", got)
	}
	_, err = validate.String(validate.Field(object, "z"))
	if got := message(t, err); got != "Invalid input: expected string, received null" {
		t.Errorf("a null: %q", got)
	}
}

func TestBodyOverTheLimitIsRefusedAsTooLarge(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"filler":"aaaaaaaaaaaaaaaa"}`))
	request.Body = http.MaxBytesReader(recorder, request.Body, 8)

	_, err := validate.Body(request)
	var refusal *httpx.Error
	if !errors.As(err, &refusal) || refusal.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("got %v, want a 413", err)
	}
}
