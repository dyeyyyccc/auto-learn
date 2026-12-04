package llm

// What kind of audio a run of bytes is, told from how it starts. A -1 matches
// any byte.
var audioSignatures = []struct {
	mediaType string
	prefix    []int
}{
	{"audio/mpeg", []int{0xff, 0xfb}},
	{"audio/mpeg", []int{0xff, 0xfa}},
	{"audio/mpeg", []int{0xff, 0xf3}},
	{"audio/mpeg", []int{0xff, 0xf2}},
	{"audio/mpeg", []int{0xff, 0xe3}},
	{"audio/mpeg", []int{0xff, 0xe2}},
	{"audio/wav", []int{'R', 'I', 'F', 'F', -1, -1, -1, -1, 'W', 'A', 'V', 'E'}},
	{"audio/ogg", []int{'O', 'g', 'g', 'S'}},
	{"audio/flac", []int{'f', 'L', 'a', 'C'}},
	{"audio/aac", []int{0x40, 0x15, 0x00, 0x00}},
	{"audio/webm", []int{0x1a, 0x45, 0xdf, 0xa3}},
	{"audio/mp4", []int{0, 0, 0, -1, 'f', 't', 'y', 'p'}},
}

// detectAudio returns the media type of the audio, or "" when it starts like
// nothing known.
func detectAudio(audio []byte) string {
	// An MP3 may open with an ID3 tag; the audio starts after it.
	if len(audio) > 10 && audio[0] == 'I' && audio[1] == 'D' && audio[2] == '3' {
		size := int(audio[6]&0x7f)<<21 | int(audio[7]&0x7f)<<14 | int(audio[8]&0x7f)<<7 | int(audio[9]&0x7f)
		if skip := size + 10; skip < len(audio) {
			audio = audio[skip:]
		} else {
			audio = nil
		}
	}
	for _, signature := range audioSignatures {
		if len(audio) < len(signature.prefix) {
			continue
		}
		matches := true
		for i, want := range signature.prefix {
			if want >= 0 && int(audio[i]) != want {
				matches = false
				break
			}
		}
		if matches {
			return signature.mediaType
		}
	}
	return ""
}

// audioExtension is the file extension a provider expects for a media type.
func audioExtension(mediaType string) string {
	subtype := mediaType
	for i := 0; i < len(mediaType); i++ {
		if mediaType[i] == '/' {
			subtype = mediaType[i+1:]
			break
		}
	}
	switch subtype {
	case "mpeg":
		return "mp3"
	case "x-wav":
		return "wav"
	case "opus":
		return "ogg"
	case "mp4", "x-m4a":
		return "m4a"
	}
	return subtype
}
