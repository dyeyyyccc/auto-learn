// Package wordnet reads dictionary senses out of the WordNet database on local
// disk. It answers what apps/api/src/dictionary/wordnet.ts answers, which in
// turn is what the wordpos package makes of the same files.
package wordnet

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/text"
)

// Sense is one meaning of a word, numbered the way the card prompt refers to it.
type Sense struct {
	SenseID      string `json:"senseId"`
	PartOfSpeech string `json:"partOfSpeech"`
	Definition   string `json:"definition"`
	Example      string `json:"example,omitempty"`
}

// Entry is what WordNet holds for a word.
type Entry struct {
	Word     string   `json:"word"`
	Senses   []Sense  `json:"senses"`
	Synonyms []string `json:"synonyms"`
}

const (
	// MaxSenses caps the list: a long tail of senses makes the model's choice
	// harder and the prompt dearer.
	MaxSenses   = 12
	maxSynonyms = 12
)

// The four files, in the order wordpos starts reading them.
var fileNames = [...]string{"adv", "adj", "verb", "noun"}

// 's' is an adjective satellite, an adjective that exists relative to a head
// adjective. The distinction means nothing to a learner.
var partsOfSpeech = map[string]string{
	"n": "noun",
	"v": "verb",
	"a": "adjective",
	"s": "adjective",
	"r": "adverb",
}

// DB is an open WordNet database. It is safe for concurrent use.
type DB struct {
	parts [len(fileNames)]part
}

type part struct {
	index []byte   // the whole index file
	lines []int    // where each line of it starts
	data  *os.File // read at the offsets the index gives
}

// Open reads the index files in dir into memory and opens the data files.
func Open(dir string) (*DB, error) {
	db := &DB{}
	for i, name := range fileNames {
		index, err := os.ReadFile(filepath.Join(dir, "index."+name))
		if err != nil {
			db.Close()
			return nil, fmt.Errorf("wordnet: %w", err)
		}
		data, err := os.Open(filepath.Join(dir, "data."+name))
		if err != nil {
			db.Close()
			return nil, fmt.Errorf("wordnet: %w", err)
		}
		lines := []int{0}
		for at, b := range index {
			if b == '\n' && at+1 < len(index) {
				lines = append(lines, at+1)
			}
		}
		db.parts[i] = part{index: index, lines: lines, data: data}
	}
	return db, nil
}

// Close releases the data files.
func (db *DB) Close() error {
	var first error
	for _, p := range db.parts {
		if p.data != nil {
			if err := p.data.Close(); err != nil && first == nil {
				first = err
			}
		}
	}
	return first
}

type synset struct {
	pos      string
	def      string
	examples []string
	lemmas   []string
}

// Lookup returns nil when WordNet has no entry for the word, which is a fact
// about the word. It returns an error only when the database cannot be read.
func (db *DB) Lookup(word string) (*Entry, error) {
	key := text.Lower(word)

	type found struct {
		synsets []synset
		reads   int
	}
	var groups []found
	for i := range db.parts {
		synsets, reads, err := db.parts[i].lookup(normalize(key))
		if err != nil {
			return nil, err
		}
		if len(synsets) > 0 {
			groups = append(groups, found{synsets, reads})
		}
	}
	// wordpos reads the four files at once and takes each one's senses as it
	// finishes, so the file that needs the fewest reads comes first. That is
	// the order the TypeScript API gives; a tie there is a race, and here it
	// goes to the file started first.
	sort.SliceStable(groups, func(a, b int) bool { return groups[a].reads < groups[b].reads })

	var synsets []synset
	for _, group := range groups {
		synsets = append(synsets, group.synsets...)
	}
	if len(synsets) == 0 {
		return nil, nil
	}

	entry := &Entry{Word: key, Senses: []Sense{}, Synonyms: []string{}}
	for i, s := range spreadAcrossParts(synsets) {
		sense := Sense{
			SenseID:      "s" + strconv.Itoa(i),
			PartOfSpeech: partOfSpeech(s.pos),
			Definition:   s.def,
		}
		// Usage examples are the strongest signal the model has for telling
		// two senses of one word apart.
		if len(s.examples) > 0 {
			sense.Example = s.examples[0]
		}
		entry.Senses = append(entry.Senses, sense)
	}

	// Every lemma sharing a sense with this word, minus the word.
	seen := map[string]bool{}
	for _, s := range synsets {
		for _, lemma := range s.lemmas {
			lemma = strings.ReplaceAll(lemma, "_", " ")
			if text.Lower(lemma) == key || seen[lemma] {
				continue
			}
			seen[lemma] = true
			if len(entry.Synonyms) < maxSynonyms {
				entry.Synonyms = append(entry.Synonyms, lemma)
			}
		}
	}
	return entry, nil
}

// normalize is how wordpos spells a search: lowercase, with whitespace as
// WordNet's word separator.
func normalize(word string) string {
	var b strings.Builder
	inSpace := false
	for _, r := range word {
		if text.IsSpace(r) {
			if !inSpace {
				b.WriteByte('_')
			}
			inSpace = true
			continue
		}
		inSpace = false
		b.WriteRune(r)
	}
	return b.String()
}

func partOfSpeech(pos string) string {
	if name, ok := partsOfSpeech[pos]; ok {
		return name
	}
	return "other"
}

// spreadAcrossParts takes the cap evenly across parts of speech instead of off
// the top, so a word with many noun senses still shows its verb ones. Within a
// part of speech WordNet's order, roughly frequency, is kept.
func spreadAcrossParts(synsets []synset) []synset {
	var order []string
	byPart := map[string][]synset{}
	for _, s := range synsets {
		name := partOfSpeech(s.pos)
		if _, ok := byPart[name]; !ok {
			order = append(order, name)
		}
		byPart[name] = append(byPart[name], s)
	}

	var taken []synset
	for round := 0; len(taken) < MaxSenses; round++ {
		before := len(taken)
		for _, name := range order {
			if group := byPart[name]; round < len(group) && len(taken) < MaxSenses {
				taken = append(taken, group[round])
			}
		}
		if len(taken) == before {
			break
		}
	}
	return taken
}

// lookup finds the word in this file's index and reads each of its synsets.
// reads is how many reads wordpos makes to do the same.
func (p *part) lookup(word string) (synsets []synset, reads int, err error) {
	if word == "" {
		return nil, 0, nil
	}
	line, ok := p.find(word)
	if !ok {
		return nil, 0, nil
	}
	reads = 1

	// lemma pos synset_cnt p_cnt [ptr_symbol...] sense_cnt tagsense_cnt offset...
	tokens := fields(line)
	if len(tokens) < 4 {
		return nil, 0, fmt.Errorf("wordnet: malformed index line for %q", word)
	}
	count, err1 := strconv.Atoi(tokens[2])
	pointers, err2 := strconv.Atoi(tokens[3])
	first := pointers + 6
	if err1 != nil || err2 != nil || first+count > len(tokens) {
		return nil, 0, fmt.Errorf("wordnet: malformed index line for %q", word)
	}

	for _, token := range tokens[first : first+count] {
		offset, err := strconv.ParseInt(token, 10, 64)
		if err != nil {
			return nil, 0, fmt.Errorf("wordnet: bad offset %q for %q", token, word)
		}
		raw, err := p.readLine(offset)
		if err != nil {
			return nil, 0, err
		}
		if !strings.HasPrefix(raw, fmt.Sprintf("%08d", offset)) {
			return nil, 0, fmt.Errorf("wordnet: no data at offset %d", offset)
		}
		s, err := parseSynset(raw)
		if err != nil {
			return nil, 0, err
		}
		synsets = append(synsets, s)
		reads += len(raw)/chunk + 1
	}
	return synsets, reads, nil
}

// find is a binary search for the index line that begins with the word.
func (p *part) find(word string) (string, bool) {
	lineAt := func(i int) []byte {
		end := len(p.index)
		if i+1 < len(p.lines) {
			end = p.lines[i+1] - 1
		}
		return p.index[p.lines[i]:end]
	}
	lemmaOf := func(line []byte) []byte {
		if space := bytes.IndexByte(line, ' '); space >= 0 {
			return line[:space]
		}
		return line
	}
	target := []byte(word)
	i := sort.Search(len(p.lines), func(i int) bool {
		return bytes.Compare(lemmaOf(lineAt(i)), target) >= 0
	})
	if i == len(p.lines) || !bytes.Equal(lemmaOf(lineAt(i)), target) {
		return "", false
	}
	return string(lineAt(i)), true
}

// chunk is how much wordpos reads of a data file at a time.
const chunk = 512

// readLine returns the line of the data file that starts at offset, without
// its newline.
func (p *part) readLine(offset int64) (string, error) {
	var line []byte
	buffer := make([]byte, chunk)
	for {
		n, err := p.data.ReadAt(buffer, offset+int64(len(line)))
		if end := bytes.IndexByte(buffer[:n], '\n'); end >= 0 {
			return string(append(line, buffer[:end]...)), nil
		}
		line = append(line, buffer[:n]...)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return "", fmt.Errorf("wordnet: no data at offset %d", offset)
			}
			return "", fmt.Errorf("wordnet: %w", err)
		}
	}
}

// parseSynset reads one data line:
//
//	offset lex_filenum ss_type w_cnt word lex_id [word lex_id...] p_cnt ... | gloss
func parseSynset(line string) (synset, error) {
	sections := strings.Split(line, "| ")
	tokens := fields(sections[0])
	if len(sections) < 2 || len(tokens) < 4 {
		return synset{}, fmt.Errorf("wordnet: malformed data line %.20q", line)
	}
	words, err := strconv.ParseInt(tokens[3], 16, 32)
	if err != nil || 4+int(words)*2 > len(tokens) {
		return synset{}, fmt.Errorf("wordnet: malformed data line %.20q", line)
	}

	s := synset{pos: tokens[2]}
	for i := 0; i < int(words); i++ {
		s.lemmas = append(s.lemmas, tokens[4+i*2])
	}

	// The gloss is the definition, then usage examples, split on "; ". A
	// definition that itself holds a semicolon is cut there, as wordpos cuts it.
	gloss := strings.Split(sections[1], "; ")
	s.def = gloss[0]
	for _, example := range gloss[1:] {
		s.examples = append(s.examples, tidyExample(example))
	}
	return s, nil
}

// tidyExample drops the quotation marks and any run of two or more spaces.
func tidyExample(example string) string {
	example = strings.ReplaceAll(example, `"`, "")
	var b strings.Builder
	for i := 0; i < len(example); {
		j := i
		for j < len(example) && isSpace(example[j]) {
			j++
		}
		switch {
		case j-i >= 2:
			i = j
		default:
			b.WriteByte(example[i])
			i++
		}
	}
	return b.String()
}

func isSpace(b byte) bool {
	return b == ' ' || (b >= '\t' && b <= '\r')
}

// fields splits on runs of whitespace. The files are ASCII.
func fields(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r < 0x80 && isSpace(byte(r)) })
}
