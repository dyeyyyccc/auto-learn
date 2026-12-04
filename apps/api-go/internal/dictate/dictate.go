// Package dictate turns a recording into the words that were said.
package dictate

import (
	"context"
	"log"
	"net/http"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/httpx"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/llm"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/telemetry"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/text"
)

const (
	// MaxRecordingBytes is the largest recording taken.
	MaxRecordingBytes = 3 * 1024 * 1024
	// What a multipart upload adds around the recording itself.
	MultipartOverheadBytes = 64 * 1024
)

// TooLong is the refusal for a recording over the limit: 60 seconds at a
// time, or 3 minutes for a lesson answer.
var TooLong = httpx.APIError{
	Code:    "recording_too_long",
	Message: "That recording is too long. I take up to 60 seconds at a time, or 3 minutes for a lesson answer.",
}

// Unreadable is the refusal for anything that is not a recording.
func Unreadable() error {
	return httpx.Fail(http.StatusBadRequest, "invalid_request", "That doesn't look like a recording I can read.")
}

// Response is what was heard.
type Response struct {
	Transcript string `json:"transcript"`
}

// Service transcribes recordings.
type Service struct {
	model     *llm.Client
	telemetry *telemetry.Counters
}

// New builds the service.
func New(model *llm.Client, counters *telemetry.Counters) *Service {
	return &Service{model: model, telemetry: counters}
}

// Dictate transcribes one recording.
func (s *Service) Dictate(ctx context.Context, audio []byte) (*Response, error) {
	heard, err := s.model.Transcribe(ctx, audio)
	if err != nil {
		s.telemetry.DictationFailed()
		log.Printf("[DictateService] transcription failed: %v", err)
		return nil, httpx.Fail(http.StatusBadGateway, "upstream_failed",
			"I couldn't make out that recording. Try again in a moment.")
	}
	// Billed whether or not anything was said.
	s.telemetry.Transcribed(heard.Seconds)

	transcript := text.Trim(heard.Text)
	if transcript == "" {
		// Silence is not an upstream failure: the provider worked, and the
		// reader needs to be told to speak, not to wait.
		s.telemetry.DictationFailed()
		return nil, httpx.Fail(http.StatusUnprocessableEntity, "no_speech_detected",
			"I didn't hear anything in that recording.")
	}

	s.telemetry.Dictation()
	return &Response{Transcript: transcript}, nil
}
