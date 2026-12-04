package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"
)

// Voice is a different provider from text, deliberately: OpenAI is where the
// reasoning happens, ElevenLabs is where the speaking happens.
const (
	elevenLabsURL = "https://api.elevenlabs.io"

	// TranscribeModel sits where propose sits: someone is watching a spinner
	// while their own speech turns into text, so it takes the fast tier.
	TranscribeModel = "scribe_v2"
	// OpenAITranscribeModel transcribes when ElevenLabs is not configured,
	// which is the free-tier deploy: dictation has to work on the OpenAI key
	// alone.
	OpenAITranscribeModel = "gpt-4o-mini-transcribe"
	// SpeechModel is the quality tier: speech fires on a click, for one word,
	// and a mispronounced word teaches a learner something false.
	SpeechModel = "eleven_v3"

	speechOutputFormat = "mp3_22050_32"
	// Fixed so that a word re-synthesised after falling out of the cache
	// comes back identical.
	speechSeed = 20260821

	speechTimeout        = 10 * time.Second
	partnerSpeechTimeout = 30 * time.Second
	// Sized for the longest recording, a three-minute lesson answer:
	// transcription time grows with the audio.
	transcribeTimeout = 45 * time.Second
)

// SpeechVoice is the ElevenLabs voice, from the environment because a voice
// id belongs to an account. Empty when none is configured.
func (c *Client) SpeechVoice() string { return c.env("ELEVENLABS_VOICE_ID") }

// VoiceStudioURL is a local speech engine for the partner's replies, or empty
// when the browser's own voice reads them.
func (c *Client) VoiceStudioURL() string { return c.env("VOICE_STUDIO_URL") }

// Audio is synthesised speech.
type Audio struct {
	Bytes     []byte
	MediaType string
}

// Speak says one word with ElevenLabs.
func (c *Client) Speak(ctx context.Context, word string) (Audio, error) {
	key := c.env("ELEVENLABS_API_KEY")
	if key == "" {
		return Audio{}, errors.New("ELEVENLABS_API_KEY is not set")
	}
	body, err := json.Marshal(map[string]any{
		"text":          word,
		"model_id":      SpeechModel,
		"language_code": "en",
		"seed":          speechSeed,
	})
	if err != nil {
		return Audio{}, err
	}
	return c.speech(ctx, speechTimeout, request{
		url:         elevenLabsURL + "/v1/text-to-speech/" + c.SpeechVoice() + "?output_format=" + speechOutputFormat,
		header:      http.Header{"Xi-Api-Key": {key}},
		contentType: "application/json",
		body:        body,
	})
}

// SpeakReply says the partner's reply with the local engine at
// VOICE_STUDIO_URL, which speaks OpenAI's audio API. The voice is the
// engine's own default, so a cloned one takes over there without a change
// here.
func (c *Client) SpeakReply(ctx context.Context, text string) (Audio, error) {
	body, err := json.Marshal(map[string]any{
		"model":           "tts-1",
		"input":           text,
		"voice":           "default",
		"response_format": "mp3",
	})
	if err != nil {
		return Audio{}, err
	}
	return c.speech(ctx, partnerSpeechTimeout, request{
		url:         strings.TrimRight(c.VoiceStudioURL(), "/") + "/audio/speech",
		header:      http.Header{"Authorization": {"Bearer voicestudio"}},
		contentType: "application/json",
		body:        body,
	})
}

func (c *Client) speech(ctx context.Context, timeout time.Duration, r request) (Audio, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	response, err := c.send(ctx, r, MaxRetriesVoice)
	if err != nil {
		return Audio{}, err
	}
	audio, err := readAll(response)
	if err != nil {
		return Audio{}, err
	}
	if len(audio) == 0 {
		return Audio{}, errors.New("the provider sent no audio")
	}
	mediaType := detectAudio(audio)
	if mediaType == "" {
		mediaType = "audio/mp3"
	}
	return Audio{Bytes: audio, MediaType: mediaType}, nil
}

// Transcript is a recording turned into text.
type Transcript struct {
	Text string
	// Seconds is how long the recording ran, when the provider says. It is
	// the unit ElevenLabs bills in; OpenAI's transcription models report none.
	Seconds float64
	// HasSeconds is false when the provider did not report a duration.
	HasSeconds bool
}

// Transcribe turns a recording into text: with ElevenLabs when its key is
// set, with OpenAI otherwise, so a deploy with one key can still dictate.
//
// Both are pinned to English. Left to detect the language, strongly accented
// English can be taken for another language and come back translated rather
// than transcribed, silently, and worst for the learners this is for.
func (c *Client) Transcribe(ctx context.Context, audio []byte) (Transcript, error) {
	mediaType := detectAudio(audio)
	if mediaType == "" {
		mediaType = "audio/wav"
	}
	file := formField{name: "file", filename: "audio." + audioExtension(mediaType), mediaType: mediaType, content: audio}

	var (
		r      request
		fields []formField
		eleven = c.env("ELEVENLABS_API_KEY")
	)
	if eleven != "" {
		r = request{url: elevenLabsURL + "/v1/speech-to-text", header: http.Header{"Xi-Api-Key": {eleven}}}
		fields = []formField{
			{name: "model_id", value: TranscribeModel},
			file,
			// The SDK the TypeScript API uses sends its default and then the
			// setting; both are sent here so the provider sees the same form.
			{name: "diarize", value: "true"},
			// One person dictating one sentence: no speakers to separate.
			{name: "diarize", value: "false"},
			{name: "language_code", value: "en"},
			// Off, or the transcript arrives with "[laughter]" in it.
			{name: "tag_audio_events", value: "false"},
			{name: "timestamps_granularity", value: "none"},
			{name: "file_format", value: "other"},
		}
	} else {
		key := c.env("OPENAI_API_KEY")
		if key == "" {
			return Transcript{}, errors.New("OPENAI_API_KEY is not set")
		}
		r = request{url: c.openAIURL() + "/audio/transcriptions", header: http.Header{"Authorization": {"Bearer " + key}}}
		fields = []formField{
			{name: "model", value: OpenAITranscribeModel},
			file,
			{name: "language", value: "en"},
			{name: "response_format", value: "json"},
			{name: "temperature", value: "0"},
			{name: "timestamp_granularities[]", value: "segment"},
		}
	}

	var err error
	if r.body, r.contentType, err = encodeForm(fields); err != nil {
		return Transcript{}, err
	}

	ctx, cancel := context.WithTimeout(ctx, transcribeTimeout)
	defer cancel()
	response, err := c.send(ctx, r, MaxRetriesVoice)
	if err != nil {
		return Transcript{}, err
	}
	body, err := readAll(response)
	if err != nil {
		return Transcript{}, err
	}

	var answer struct {
		Text *string `json:"text"`
		// OpenAI, on the models that report it.
		Duration *float64 `json:"duration"`
		// ElevenLabs: the last word's end is where the speech stopped.
		Words []struct {
			End *float64 `json:"end"`
		} `json:"words"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return Transcript{}, fmt.Errorf("the provider's answer is unreadable: %w", err)
	}
	if answer.Text == nil || *answer.Text == "" {
		return Transcript{}, errors.New("the provider sent no transcript")
	}

	transcript := Transcript{Text: *answer.Text}
	switch {
	case eleven != "" && len(answer.Words) > 0 && answer.Words[len(answer.Words)-1].End != nil:
		transcript.Seconds, transcript.HasSeconds = *answer.Words[len(answer.Words)-1].End, true
	case eleven == "" && answer.Duration != nil:
		transcript.Seconds, transcript.HasSeconds = *answer.Duration, true
	}
	return transcript, nil
}

// formField is one part of a multipart form: a value, or a file.
type formField struct {
	name, value         string
	filename, mediaType string
	content             []byte
}

func encodeForm(fields []formField) (body []byte, contentType string, err error) {
	var buffer bytes.Buffer
	form := multipart.NewWriter(&buffer)
	for _, field := range fields {
		if field.filename == "" {
			if err := form.WriteField(field.name, field.value); err != nil {
				return nil, "", err
			}
			continue
		}
		header := textproto.MIMEHeader{}
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, field.name, field.filename))
		header.Set("Content-Type", field.mediaType)
		part, err := form.CreatePart(header)
		if err != nil {
			return nil, "", err
		}
		if _, err := part.Write(field.content); err != nil {
			return nil, "", err
		}
	}
	if err := form.Close(); err != nil {
		return nil, "", err
	}
	return buffer.Bytes(), form.FormDataContentType(), nil
}
