package llm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// What the model itself returns. Deliberately narrower than what the API
// sends: the model never invents ids and never reports character offsets.

// ModelEdit is one change to a sentence.
type ModelEdit struct {
	// Type is one of typo, spacing, punctuation, grammar, word-choice,
	// register, wordiness.
	Type string `json:"type"`
	// Original is meant to be an exact substring of the sentence.
	Original    string `json:"original"`
	Replacement string `json:"replacement"`
	Reason      string `json:"reason"`
}

// ModelSentence is the edits for one numbered sentence.
type ModelSentence struct {
	Index int         `json:"index"`
	Edits []ModelEdit `json:"edits"`
}

// ModelProposal is the answer to a propose call.
type ModelProposal struct {
	Sentences []ModelSentence `json:"sentences"`
}

// SynonymNuance is a synonym and how it differs from the headword.
type SynonymNuance struct {
	Word   string `json:"word"`
	Nuance string `json:"nuance"`
}

// ModelCard is the answer to a card call. Pronunciation is absent on purpose:
// it is retrieved, never generated.
type ModelCard struct {
	// SenseID must be one of the senses supplied in the prompt.
	SenseID      string          `json:"senseId"`
	PartOfSpeech string          `json:"partOfSpeech"`
	Definition   string          `json:"definition"`
	Synonyms     []SynonymNuance `json:"synonyms"`
	UseCases     []string        `json:"useCases"`
	Register     string          `json:"register"`
	WhyHere      *string         `json:"whyHere"`
	Alternative  *string         `json:"alternative"`
}

// LessonPart is one part the unit asks for and the learner's words that did
// it, or nil when the part is missing.
type LessonPart struct {
	Label string  `json:"label"`
	Quote *string `json:"quote"`
}

// FillerNote is one place the learner leaned on a filler.
type FillerNote struct {
	Quote   string `json:"quote"`
	Without string `json:"without"`
	Tip     string `json:"tip"`
}

// ModelLessonVerdict is the answer to a lesson feedback call.
type ModelLessonVerdict struct {
	PointFirst     bool         `json:"pointFirst"`
	PointFirstNote string       `json:"pointFirstNote"`
	Parts          []LessonPart `json:"parts"`
	StructureNote  string       `json:"structureNote"`
	// WordUse is correct, incorrect or unused.
	WordUse string `json:"wordUse"`
	// WeakestSentence is a 0-based index into the answer's sentences.
	WeakestSentence int          `json:"weakestSentence"`
	FillerNotes     []FillerNote `json:"fillerNotes"`
}

// Schema is the shape of a structured answer: sent to the provider to
// constrain what it writes, and used here to check what came back.
type Schema struct {
	raw  json.RawMessage
	root *node
}

// node is the part of JSON Schema these answers use.
type node struct {
	Type       string           `json:"type"`
	Properties map[string]*node `json:"properties"`
	Required   []string         `json:"required"`
	Items      *node            `json:"items"`
	Enum       []string         `json:"enum"`
	AnyOf      []*node          `json:"anyOf"`
	MinItems   *int             `json:"minItems"`
	MaxItems   *int             `json:"maxItems"`
}

func mustSchema(source string) *Schema {
	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(source)); err != nil {
		panic(err)
	}
	s := &Schema{raw: compact.Bytes(), root: &node{}}
	if err := json.Unmarshal(s.raw, s.root); err != nil {
		panic(err)
	}
	return s
}

// The three structured answers.
var (
	ProposalSchema      = mustSchema(proposalSchema)
	CardSchema          = mustSchema(cardSchema)
	LessonVerdictSchema = mustSchema(lessonVerdictSchema)
)

var errNoAnswer = errors.New("the model answered with nothing")

// decode reads the model's text as the JSON the schema describes and stores
// it in v. Text that is not JSON, or JSON of another shape, is an error:
// nothing downstream has to wonder whether a field is there.
func (s *Schema) decode(text string, v any) error {
	if text == "" {
		return errNoAnswer
	}
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return fmt.Errorf("the model's answer is not JSON: %w", err)
	}
	if decoder.More() {
		return errors.New("the model's answer is not JSON: text after the document")
	}
	if s != nil {
		checked, err := s.root.check(value, "answer")
		if err != nil {
			return fmt.Errorf("the model's answer does not fit: %w", err)
		}
		value = checked
	}
	clean, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(clean, v)
}

// check returns the value with anything the schema does not name dropped, or
// an error saying where it stops fitting.
func (n *node) check(value any, path string) (any, error) {
	if len(n.AnyOf) > 0 {
		for _, option := range n.AnyOf {
			if checked, err := option.check(value, path); err == nil {
				return checked, nil
			}
		}
		return nil, fmt.Errorf("%s is none of the things it may be", path)
	}

	switch n.Type {
	case "null":
		if value != nil {
			return nil, fmt.Errorf("%s should be null", path)
		}
		return nil, nil

	case "string":
		text, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("%s should be a string", path)
		}
		if len(n.Enum) > 0 {
			for _, allowed := range n.Enum {
				if text == allowed {
					return text, nil
				}
			}
			return nil, fmt.Errorf("%s is %q, which is not one of the choices", path, text)
		}
		return text, nil

	case "boolean":
		if _, ok := value.(bool); !ok {
			return nil, fmt.Errorf("%s should be true or false", path)
		}
		return value, nil

	case "integer":
		number, ok := value.(json.Number)
		if !ok {
			return nil, fmt.Errorf("%s should be a number", path)
		}
		// A whole number however it is spelled: 2, 2.0 and 2e0 all count.
		float, err := number.Float64()
		const maxSafe = 1<<53 - 1
		if err != nil || float != math.Trunc(float) || math.Abs(float) > maxSafe {
			return nil, fmt.Errorf("%s should be a whole number", path)
		}
		return json.Number(strconv.FormatInt(int64(float), 10)), nil

	case "array":
		list, ok := value.([]any)
		if !ok {
			return nil, fmt.Errorf("%s should be a list", path)
		}
		if n.MinItems != nil && len(list) < *n.MinItems {
			return nil, fmt.Errorf("%s has %d items, fewer than %d", path, len(list), *n.MinItems)
		}
		if n.MaxItems != nil && len(list) > *n.MaxItems {
			return nil, fmt.Errorf("%s has %d items, more than %d", path, len(list), *n.MaxItems)
		}
		checked := make([]any, len(list))
		for i, item := range list {
			var err error
			if checked[i], err = n.Items.check(item, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return nil, err
			}
		}
		return checked, nil

	case "object":
		fields, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s should be an object", path)
		}
		checked := make(map[string]any, len(n.Properties))
		for _, name := range n.Required {
			if _, present := fields[name]; !present {
				return nil, fmt.Errorf("%s.%s is missing", path, name)
			}
		}
		for name, property := range n.Properties {
			field, present := fields[name]
			if !present {
				continue
			}
			var err error
			if checked[name], err = property.check(field, path+"."+name); err != nil {
				return nil, err
			}
		}
		return checked, nil
	}
	return nil, fmt.Errorf("%s has a type this reader does not know: %q", path, n.Type)
}
