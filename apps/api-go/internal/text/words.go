package text

import (
	"slices"
	"strings"
	"unicode"
)

// InflectionsOf is a small, closed set of regular English inflections.
//
// Not a stemmer on purpose: an aggressive stemmer matches "substance" to
// "substantial" and claims a reuse that never happened. These forms only add
// to the base, so they cannot collapse two distinct words together.
func InflectionsOf(base string) []string {
	forms := []string{base + "s", base + "es", base + "ed", base + "ing"}

	// consonant + y -> ies / ied  (study -> studies, studied)
	if n := len(base); n >= 2 && base[n-1] == 'y' && !strings.ContainsRune("aeiou", rune(base[n-2])) {
		// Any character but a vowel counts as a consonant, as it does in the
		// original's pattern.
		forms = append(forms, base[:n-1]+"ies", base[:n-1]+"ied")
	}

	// silent e -> ed / ing  (argue -> argued, arguing)
	if stem, ok := strings.CutSuffix(base, "e"); ok {
		forms = append(forms, stem+"ed", stem+"ing")
	}
	return forms
}

// FindUsedForm returns the token a sentence used for a lemma, exactly as
// written.
//
// A card lookup checks that the word it is given appears in the sentence, so
// the speaking partner has to send "mitigated" for a turn that said
// "mitigated", not the lemma.
func FindUsedForm(sentence, lemma string) (form string, ok bool) {
	base := lower(lemma)
	forms := append([]string{base}, InflectionsOf(base)...)

	for _, token := range Fields(sentence) {
		if bare := BareWord(token); bare != "" && slices.Contains(forms, lower(bare)) {
			return bare, true
		}
	}
	return "", false
}

// The audio containers accepted from a microphone. The browser picks its
// recording container from the same list, so the two cannot drift into a
// recording that uploads fine and is refused on arrival.
var audioMediaTypes = []string{"audio/webm", "audio/ogg", "audio/mp4", "audio/mpeg", "audio/wav"}

// IsAudioMediaType reports whether a content type is one of those.
//
// A recorder reports what it produced as "audio/webm;codecs=opus": the codec
// parameter is part of the value. Comparing the raw string against the list
// rejects every real recording Chrome makes.
func IsAudioMediaType(value string) bool {
	base, _, _ := strings.Cut(value, ";")
	return slices.Contains(audioMediaTypes, lower(Trim(base)))
}

// WordsToTeach returns every word in a replacement that could be the lesson,
// best first.
//
// A gate can cover a phrase, and the card behind it is looked up in a
// dictionary, which has entries for words and not for phrases. The word being
// taught is the word the change adds: "big effect" becomes "significant
// effect" by adding one word, and that word is the lesson.
//
// A rewrite often adds more than one, and only the caller, holding a
// dictionary, can say which of them is a word at all. So this narrows and
// does not decide: function words are dropped because they are never the
// lesson, and what remains is handed back in the order it appears. An empty
// result means there is nothing here to teach, which is an answer and not a
// failure: the card route turns it into a note.
func WordsToTeach(original, replacement string) []string {
	content := []string{}
	for _, part := range diffWords(original, replacement) {
		if part.kind != added {
			continue
		}
		for _, token := range Fields(part.value) {
			// Punctuation moves around inside a span without being the lesson.
			token = BareWord(token)
			if strings.ContainsFunc(token, unicode.IsLetter) && !IsFunctionWord(token) {
				content = append(content, token)
			}
		}
	}
	if len(content) > 0 {
		return content
	}

	// Nothing was added, so the change removed words: "because of the fact
	// that" -> "because". The replacement itself is then the only candidate,
	// and only when it is a single teachable word. A multi-word remainder is
	// a construction, and "in order to" -> "to" is a preposition.
	remainder := Trim(replacement)
	if remainder == "" || strings.ContainsFunc(remainder, IsSpace) || IsFunctionWord(remainder) {
		return content
	}
	return []string{remainder}
}

// The closed classes: determiners, pronouns, prepositions, conjunctions,
// auxiliaries and modals.
//
// English stops adding these. Nobody learns one from a card. Leaving them out
// is not tidiness, it is correctness, because two failures were reachable
// through this list. The visible one: the word is absent from the dictionary
// and the reader is told so where a card should be. The quiet one, which is
// worse: "can", "will", "may", "might", "must", "have" and "do" all have
// open-class entries unrelated to their function, so "is able to run" ->
// "can run" opened a confident, well-formed card teaching that "can" means to
// put food in a tin.
//
// Deliberately narrower than "closed class" as a linguist would draw it.
// Quantifiers and subordinators are left out because this product really does
// teach them: "lots of people" -> "many people" is a register lesson with a
// word worth keeping.
var functionWords = set(
	// articles and demonstratives
	"a", "an", "the", "this", "that", "these", "those",
	// pronouns and possessives
	"i", "you", "he", "she", "it", "we", "they", "me", "him", "her", "us",
	"them", "my", "your", "his", "its", "our", "their", "mine", "yours",
	"hers", "ours", "theirs", "who", "whom", "whose", "myself", "yourself",
	"himself", "herself", "itself", "ourselves", "themselves",
	// core prepositions
	"of", "in", "on", "at", "to", "for", "with", "from", "by", "into",
	"onto", "upon",
	// coordinating conjunctions
	"and", "or", "but", "nor",
	// auxiliaries, modals and copula: the quiet failures described above
	"be", "am", "is", "are", "was", "were", "been", "being", "have", "has",
	"had", "having", "do", "does", "did", "doing", "will", "would", "shall",
	"should", "can", "could", "may", "might", "must",
	// negation
	"not",
	// degree, comparison and discourse particles: never the lesson, and
	// several of them do have dictionary entries, so a candidate walk would
	// otherwise stop on one. "bigger" -> "more substantial" teaches
	// "substantial".
	"very", "too", "quite", "so", "just", "only", "even", "also", "rather",
	"far", "really",
	"more", "most", "less", "least", "enough", "such", "as", "than", "then",
	"there", "here",
)

func set(words ...string) map[string]bool {
	s := make(map[string]bool, len(words))
	for _, word := range words {
		s[word] = true
	}
	return s
}

// IsFunctionWord is case-folded, because a span can start a sentence.
func IsFunctionWord(word string) bool {
	return functionWords[lower(Trim(word))]
}
