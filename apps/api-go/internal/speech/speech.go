// Package speech says things out loud: one word through a paid voice, or a
// whole reply through a local one.
package speech

import (
	"context"
	"encoding/base64"
	"log"
	"net/http"
	"time"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/cache"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/httpx"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/llm"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/telemetry"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/text"
)

const (
	// A word sounds the same every time, so its audio is kept. Bounded by
	// size, not count: a count says nothing about how much memory audio takes.
	cacheBytes = 32 * 1024 * 1024
	cacheFor   = 7 * 24 * time.Hour
)

// Word is one word, spoken.
type Word struct {
	Word string `json:"word"`
	// Base64, so the audio travels in the same JSON as everything else.
	Audio     string `json:"audio"`
	MediaType string `json:"mediaType"`
}

// Reply is a partner's reply, spoken.
type Reply struct {
	Audio     string `json:"audio"`
	MediaType string `json:"mediaType"`
}

// Service turns text into audio.
type Service struct {
	model     *llm.Client
	telemetry *telemetry.Counters
	words     *cache.Cache[Word]
}

// New builds the service.
func New(model *llm.Client, counters *telemetry.Counters) *Service {
	return &Service{
		model:     model,
		telemetry: counters,
		words:     cache.NewWeighed(cacheBytes, cacheFor, func(w Word) int { return len(w.Audio) }),
	}
}

// Speak says one word. The same word is synthesised once and then served
// from memory, whatever its capitalisation.
func (s *Service) Speak(ctx context.Context, word string) (*Word, error) {
	// Counted before anything can fail: this is "does anyone use the button".
	s.telemetry.Pronunciation()

	voice := s.model.SpeechVoice()
	if voice == "" {
		return nil, fail("I can't say words out loud right now.")
	}

	key := llm.SpeechModel + ":" + voice + ":" + text.Lower(word)
	if cached, ok := s.words.Get(key); ok {
		return &cached, nil
	}

	audio, err := s.model.Speak(ctx, word)
	if err != nil {
		log.Printf("[SpeechService] speech failed for %q: %v", word, err)
		return nil, fail("I couldn't say that one out loud just now.")
	}

	spoken := Word{
		Word:      word,
		Audio:     base64.StdEncoding.EncodeToString(audio.Bytes),
		MediaType: audio.MediaType,
	}
	s.telemetry.Spoke(text.Len(word))
	s.words.Set(key, spoken)
	return &spoken, nil
}

// SpeakReply says a partner's reply through the local voice. Not cached: a
// reply is said once.
func (s *Service) SpeakReply(ctx context.Context, reply string) (*Reply, error) {
	if s.model.VoiceStudioURL() == "" {
		return nil, fail("No local voice is configured.")
	}

	audio, err := s.model.SpeakReply(ctx, reply)
	if err != nil {
		log.Printf("[SpeechService] partner speech failed: %v", err)
		return nil, fail("The partner's voice isn't answering.")
	}
	return &Reply{
		Audio:     base64.StdEncoding.EncodeToString(audio.Bytes),
		MediaType: audio.MediaType,
	}, nil
}

func fail(message string) error {
	return httpx.Fail(http.StatusBadGateway, "upstream_failed", message)
}
