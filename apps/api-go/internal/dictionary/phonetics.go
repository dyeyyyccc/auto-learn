package dictionary

import (
	"strings"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/text"
)

// Pronunciation is how a word sounds: written, and recorded. Either may be
// missing, and the card handles that by synthesising the word.
type Pronunciation struct {
	IPA      *string `json:"ipa"`
	AudioURL *string `json:"audioUrl"`
}

// PhoneticSource is the part of a Free Dictionary entry that describes sound.
type PhoneticSource struct {
	Phonetic  *string           `json:"phonetic,omitempty"`
	Phonetics []PhoneticVariant `json:"phonetics,omitempty"`
}

// PhoneticVariant is one accent's pronunciation.
type PhoneticVariant struct {
	Text  *string `json:"text,omitempty"`
	Audio *string `json:"audio,omitempty"`
}

// Accent is whatever Wikimedia happened to have. Preferring one consistently
// when there is a choice stops it being arbitrary.
var accentPreference = []string{"-us.", "-uk.", "-au."}

// normaliseAudioURL makes an address a deployed https page can play: some
// entries give `//host/...` and some plain `http:`, which a browser blocks as
// mixed content. Anything that still is not https is dropped.
func normaliseAudioURL(raw *string) *string {
	if raw == nil {
		return nil
	}
	url := text.Trim(*raw)
	if url == "" {
		return nil
	}
	switch {
	case strings.HasPrefix(url, "//"):
		url = "https:" + url
	case len(url) >= 7 && strings.EqualFold(url[:7], "http://"):
		url = "https://" + url[7:]
	}
	if !strings.HasPrefix(url, "https://") {
		return nil
	}
	return &url
}

// trimmed is the text with its surrounding whitespace gone, or nil when
// nothing is left.
func trimmed(raw *string) *string {
	if raw == nil {
		return nil
	}
	if value := text.Trim(*raw); value != "" {
		return &value
	}
	return nil
}

// PickPronunciation picks the recording and the written pronunciation
// together, so that when a word has several accents the IPA describes the clip
// that will be heard.
func PickPronunciation(entries []PhoneticSource) Pronunciation {
	type playable struct {
		text     *string
		audioURL string
	}
	var variants []PhoneticVariant
	for _, entry := range entries {
		variants = append(variants, entry.Phonetics...)
	}

	// `audio` is often present but empty, so presence is not enough.
	var clips []playable
	for _, variant := range variants {
		if url := normaliseAudioURL(variant.Audio); url != nil {
			clips = append(clips, playable{trimmed(variant.Text), *url})
		}
	}

	var chosen *playable
	for _, accent := range accentPreference {
		for i := range clips {
			if strings.Contains(clips[i].audioURL, accent) {
				chosen = &clips[i]
				break
			}
		}
		if chosen != nil {
			break
		}
	}
	if chosen == nil && len(clips) > 0 {
		chosen = &clips[0]
	}

	var picked Pronunciation
	if chosen != nil {
		picked.AudioURL = &chosen.audioURL
		picked.IPA = chosen.text
	}
	// Past the chosen clip's own text: some entries carry the IPA only at the
	// top level, and some only inside the variants.
	if picked.IPA == nil {
		for _, entry := range entries {
			if picked.IPA = trimmed(entry.Phonetic); picked.IPA != nil {
				break
			}
		}
	}
	if picked.IPA == nil {
		for _, variant := range variants {
			if picked.IPA = trimmed(variant.Text); picked.IPA != nil {
				break
			}
		}
	}
	return picked
}
