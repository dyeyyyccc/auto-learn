package app

import (
	"context"
	"errors"
	"io"
	"iter"
	"net/http"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/dictate"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/httpx"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/schema"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/text"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/validate"
)

// parse reads a JSON body into the request type a route takes.
func parse[T any](r *http.Request, into func(any) (*T, error)) (*T, error) {
	body, err := validate.Body(r)
	if err != nil {
		return nil, err
	}
	return into(body)
}

func (a *app) proposeJSON(w http.ResponseWriter, r *http.Request) error {
	request, err := parse(r, schema.ParsePropose)
	if err != nil {
		return err
	}
	response, err := a.propose.Propose(r.Context(), request)
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusCreated, response)
	return nil
}

// proposeStream refuses with a status code while it still can. Everything
// after Prepare travels in the body.
func (a *app) proposeStream(w http.ResponseWriter, r *http.Request) error {
	request, err := parse(r, schema.ParsePropose)
	if err != nil {
		return err
	}
	sentences, err := a.propose.Prepare(request)
	if err != nil {
		return err
	}
	httpx.NDJSON(w, r, func(ctx context.Context) iter.Seq[any] {
		return a.propose.Stream(ctx, request, sentences)
	})
	return nil
}

func (a *app) cardJSON(w http.ResponseWriter, r *http.Request) error {
	request, err := parse(r, schema.ParseCard)
	if err != nil {
		return err
	}
	response, err := a.card.Build(r.Context(), request)
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusCreated, response)
	return nil
}

func (a *app) cardStream(w http.ResponseWriter, r *http.Request) error {
	request, err := parse(r, schema.ParseCard)
	if err != nil {
		return err
	}
	prepared, err := a.card.Prepare(r.Context(), request)
	if err != nil {
		return err
	}
	httpx.NDJSON(w, r, func(ctx context.Context) iter.Seq[any] {
		return a.card.Stream(ctx, prepared)
	})
	return nil
}

func (a *app) speakWord(w http.ResponseWriter, r *http.Request) error {
	word, err := schema.ParseSpeakWord(r.PathValue("word"))
	if err != nil {
		return err
	}
	spoken, err := a.speech.Speak(r.Context(), word)
	if err != nil {
		return err
	}
	// A word sounds the same tomorrow. Set only on success, so a browser
	// never keeps a failure for a day.
	w.Header().Set("Cache-Control", "public, max-age=86400")
	httpx.JSON(w, http.StatusOK, spoken)
	return nil
}

func (a *app) speakReply(w http.ResponseWriter, r *http.Request) error {
	request, err := parse(r, schema.ParseSpeakReply)
	if err != nil {
		return err
	}
	spoken, err := a.speech.SpeakReply(r.Context(), request.Text)
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusOK, spoken)
	return nil
}

// dictateRecording takes one recording as a multipart upload, in a field
// named "audio".
//
// Everything that can be refused is refused before the provider is called:
// transcription is billed by the second, and a file that is not audio, or is
// too long, is not worth a cent of it.
func (a *app) dictateRecording(w http.ResponseWriter, r *http.Request) error {
	tooLong := &httpx.Error{Status: http.StatusRequestEntityTooLarge, Body: dictate.TooLong}

	limit := int64(dictate.MaxRecordingBytes + dictate.MultipartOverheadBytes)
	if r.ContentLength > limit {
		// Refused unread, apart from a bounded amount: a client that is cut
		// off mid-upload sees a broken connection instead of this answer.
		_, _ = io.CopyN(io.Discard, r.Body, 2*limit)
		return tooLong
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)

	audio, err := recording(r)
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge), len(audio) > dictate.MaxRecordingBytes:
		return tooLong
	case err != nil, len(audio) == 0:
		return dictate.Unreadable()
	}

	response, err := a.dictate.Dictate(r.Context(), audio)
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusCreated, response)
	return nil
}

var errNoRecording = errors.New("no recording in the upload")

// recording reads the uploaded file out of a multipart body. Anything else,
// a JSON body or a text field or a file that is not audio, is an error.
func recording(r *http.Request) ([]byte, error) {
	form, err := r.MultipartReader()
	if err != nil {
		return nil, errNoRecording
	}

	var audio []byte
	found := false
	for {
		part, err := form.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if part.FormName() != "audio" {
			continue
		}
		// As a browser's FormData reads it: the last value of a name wins.
		audio, found = nil, false
		if part.FileName() == "" {
			continue
		}
		if !text.IsAudioMediaType(part.Header.Get("Content-Type")) {
			continue
		}
		if audio, err = io.ReadAll(part); err != nil {
			return nil, err
		}
		found = true
	}
	if !found {
		return nil, errNoRecording
	}
	return audio, nil
}

func (a *app) converseTurn(w http.ResponseWriter, r *http.Request) error {
	request, err := parse(r, schema.ParseConverse)
	if err != nil {
		return err
	}
	response, err := a.converse.Converse(r.Context(), request)
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusOK, response)
	return nil
}

func (a *app) sessionWord(w http.ResponseWriter, r *http.Request) error {
	request, err := parse(r, schema.ParseSessionWord)
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusOK, a.converse.SuggestWord(r.Context(), request))
	return nil
}

func (a *app) lessonWord(w http.ResponseWriter, r *http.Request) error {
	request, err := parse(r, schema.ParseLessonWord)
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusOK, a.feedback.SuggestWord(r.Context(), request))
	return nil
}

func (a *app) lessonFeedback(w http.ResponseWriter, r *http.Request) error {
	request, err := parse(r, schema.ParseLessonFeedback)
	if err != nil {
		return err
	}
	response, err := a.feedback.Feedback(r.Context(), request)
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusOK, response)
	return nil
}
