package llm

import (
	"strconv"
	"strings"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/lesson"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/wordnet"
)

// The user half of each call. Everything that varies per request goes here, so
// the system prompts stay cacheable constants.

// ProposeSystem is the system prompt for /propose. A writer with an empty bank
// gets the prompt that has always existed, byte for byte; a writer with a bank
// gets one more rule. The rule is kept out of the constant because merely
// mentioning word preference was measured to shift how the model classifies
// unrelated edits.
func ProposeSystem(known []string) string {
	if len(known) > 0 {
		return ProposeSystemPrompt + preferUnmet
	}
	return ProposeSystemPrompt
}

// ProposeUser numbers the sentences from zero and names the transform. known
// is listed as words already learned rather than as words to avoid: the
// sentence comes first, and the preference only settles a tie.
func ProposeUser(sentences []string, option string, known []string) string {
	learned := ""
	if len(known) > 0 {
		learned = "\n\nAlready learned: " + strings.Join(known, ", ")
	}
	return "Transform: " + transformInstructions[option] + learned +
		"\n\nSentences:\n" + numbered(sentences)
}

// CardInput is what a card is written from.
type CardInput struct {
	Word     string
	Sentence string
	Senses   []wordnet.Sense
	Synonyms []string
	// Reason is the in-context reason from /propose; empty for a plain lookup.
	Reason string
}

// CardUser lists the candidate senses, each with its usage example: a gloss
// can be circular where its example is not.
func CardUser(in CardInput) string {
	senses := make([]string, len(in.Senses))
	for i, s := range in.Senses {
		senses[i] = "- " + s.SenseID + " (" + s.PartOfSpeech + "): " + s.Definition
		if s.Example != "" {
			senses[i] += " — used as: \"" + s.Example + "\""
		}
	}
	why := "No change was proposed."
	if in.Reason != "" {
		why = "Why it was proposed: " + in.Reason
	}
	synonyms := "No synonym candidates were found; supply your own."
	if len(in.Synonyms) > 0 {
		synonyms = "Candidate synonyms: " + strings.Join(in.Synonyms, ", ")
	}
	return strings.Join([]string{
		"Sentence: " + in.Sentence,
		"Target word: " + in.Word,
		why,
		"",
		"Candidate senses:",
		strings.Join(senses, "\n"),
		"",
		synonyms,
	}, "\n")
}

// Turn is one thing said in a conversation. Role is "partner" or "learner".
type Turn struct {
	Role string
	Text string
}

// ConverseUser says who the partner is, quotes the conversation so far and the
// turn to answer. Turns are labelled rather than sent as chat messages, which
// keeps an instruction-shaped sentence from the student clearly something
// that was said, not something to obey. word is the drill's target, or empty.
func ConverseUser(scenario string, history []Turn, utterance, word string) string {
	lines := []string{"Who you are: " + scenarioContext[scenario]}
	if word != "" {
		lines = append(lines, "The word the student was asked to use: "+word)
	}
	said := "(nothing yet)"
	if len(history) > 0 {
		turns := make([]string, len(history))
		for i, turn := range history {
			speaker := "Student"
			if turn.Role == "partner" {
				speaker = "You"
			}
			turns[i] = speaker + ": " + turn.Text
		}
		said = strings.Join(turns, "\n")
	}
	return strings.Join(append(lines,
		"",
		"Conversation so far:",
		said,
		"",
		"The student just said: "+utterance,
		"",
		"Your reply:",
	), "\n")
}

// SessionWordUser gives the situation and the learner's bank.
func SessionWordUser(scenario string, known []string) string {
	return strings.Join([]string{
		"The situation: " + scenarioContext[scenario],
		"Words the student already has: " + bank(known),
		"",
		"The word:",
	}, "\n")
}

// LessonWordUser gives the unit and the learner's bank.
func LessonWordUser(unit lesson.Unit, known []string) string {
	return strings.Join([]string{
		"The exercise: " + unit.Title + ". " + unit.Goal,
		"Words the student already has: " + bank(known),
		"",
		"The word:",
	}, "\n")
}

// LessonFeedbackUser gives the exercise, the question and the answer, its
// sentences numbered from zero because the model reports the weakest one by
// the number it was shown. word is the target word, or empty.
func LessonFeedbackUser(unit lesson.Unit, question string, sentences []string, word string) string {
	if word == "" {
		word = "(none)"
	}
	return strings.Join([]string{
		"Exercise: " + unit.Title + ". " + unit.Goal,
		"Parts an answer should have, in order: " + strings.Join(unit.Parts, ", "),
		"The question: " + question,
		"Target word: " + word,
		"",
		"What the student said:",
		numbered(sentences),
	}, "\n")
}

func numbered(sentences []string) string {
	lines := make([]string, len(sentences))
	for i, s := range sentences {
		lines[i] = strconv.Itoa(i) + ". " + s
	}
	return strings.Join(lines, "\n")
}

func bank(known []string) string {
	if len(known) == 0 {
		return "(none yet)"
	}
	return strings.Join(known, ", ")
}
