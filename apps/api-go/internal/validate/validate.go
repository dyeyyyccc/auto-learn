// Package validate checks request bodies and refuses them in the words the
// web app already shows.
//
// The TypeScript API validated with Zod and sent the first issue's message.
// The web app renders that message, so the wording is part of the contract
// and is reproduced here: the same phrases, for the same mistakes, found in
// the same order.
package validate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/httpx"
)

// Missing stands for a value that is not there at all: a body that is not
// JSON, or a key an object does not have. JSON null is nil, which is a
// different mistake with a different message.
type missing struct{}

// Missing is the absent value. See Field.
var Missing any = missing{}

// Body reads the request's JSON.
//
// A body that is not JSON at all is the same mistake as one with the wrong
// fields and gets the same kind of answer, so it is returned as Missing and
// left for the schema to refuse. Only a body over the size limit is refused
// here, since nothing was read that a schema could look at.
func Body(r *http.Request) (any, error) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, &httpx.Error{
				Status: http.StatusRequestEntityTooLarge,
				Body:   map[string]any{"statusCode": http.StatusRequestEntityTooLarge, "message": "Payload Too Large"},
			}
		}
		return Missing, nil
	}

	var value any
	if json.Unmarshal(raw, &value) != nil {
		return Missing, nil
	}
	return value, nil
}

// Invalid is the refusal for a request that does not fit its schema.
func Invalid(message string) error {
	return httpx.Fail(http.StatusBadRequest, "invalid_request", message)
}

// Object checks that a value is a JSON object.
func Object(value any) (map[string]any, error) {
	if object, ok := value.(map[string]any); ok {
		return object, nil
	}
	return nil, Invalid("Invalid input: expected object, received " + received(value))
}

// Field reads one key of an object, or Missing.
func Field(object map[string]any, key string) any {
	if value, ok := object[key]; ok {
		return value
	}
	return Missing
}

// Enum checks that a value is one of the options. Any other value gets the
// same message, whatever its type.
func Enum(value any, options []string) (string, error) {
	if s, ok := value.(string); ok {
		for _, option := range options {
			if s == option {
				return s, nil
			}
		}
	}
	quoted := make([]string, len(options))
	for i, option := range options {
		quoted[i] = `"` + option + `"`
	}
	return "", Invalid("Invalid option: expected one of " + strings.Join(quoted, "|"))
}

// String checks that a value is a string.
func String(value any) (string, error) {
	if s, ok := value.(string); ok {
		return s, nil
	}
	return "", Invalid("Invalid input: expected string, received " + received(value))
}

// received names a value's type the way the refusal messages do.
func received(value any) string {
	switch v := value.(type) {
	case missing:
		return "undefined"
	case nil:
		return "null"
	case string:
		return "string"
	case bool:
		return "boolean"
	case float64:
		if math.IsNaN(v) {
			return "NaN"
		}
		return "number"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	default:
		return fmt.Sprintf("%T", value)
	}
}
