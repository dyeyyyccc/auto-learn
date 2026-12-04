// Package httpx is the plumbing every route shares: the error shapes, the
// JSON writer, CORS and the body limit. It mirrors what the Hono API in
// apps/api sends byte for byte where the contract fixtures look.
package httpx

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
)

// Error is a refusal with a status code and the JSON body to send with it.
// Handlers return one; Handle turns it into the response.
type Error struct {
	Status int
	Body   any
}

func (e *Error) Error() string {
	b, _ := json.Marshal(e.Body)
	return string(b)
}

// APIError is the body the web app parses every failure with.
type APIError struct {
	Code          string `json:"code"`
	Message       string `json:"message"`
	SentenceCount *int   `json:"sentenceCount,omitempty"`
}

// Fail builds a refusal in the shared error shape.
func Fail(status int, code, message string) *Error {
	return &Error{Status: status, Body: APIError{Code: code, Message: message}}
}

// HandlerFunc is a route that reports failure by returning it.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// Handle adapts a HandlerFunc. An *Error is sent as its status and body;
// anything else is logged and answered as a 500, as the Hono app does.
func Handle(h HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := h(w, r)
		if err == nil {
			return
		}
		var refusal *Error
		if errors.As(err, &refusal) {
			JSON(w, refusal.Status, refusal.Body)
			return
		}
		log.Printf("[App] unhandled: %v", err)
		JSON(w, http.StatusInternalServerError, map[string]any{
			"statusCode": http.StatusInternalServerError,
			"message":    "Internal server error",
		})
	})
}

// JSON writes v with the content type Hono sends: no charset parameter.
func JSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		log.Printf("[App] could not encode a response: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// NotFound is what an unknown route answers, in Hono's words.
func NotFound(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=UTF-8")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte("404 Not Found"))
}
