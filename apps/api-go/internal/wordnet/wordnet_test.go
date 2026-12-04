package wordnet_test

import (
	"encoding/json"
	"os"
	"reflect"
	"sync"
	"testing"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/wordnet"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/wordnet/wordnettest"
)

func open(t *testing.T) *wordnet.DB {
	t.Helper()
	db, err := wordnet.Open(wordnettest.Dir(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func readJSON(t *testing.T, path string, into any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatalf("parsing %s: %v", path, err)
	}
}

func compare(t *testing.T, db *wordnet.DB, word string, want *wordnet.Entry) {
	t.Helper()
	got, err := db.Lookup(word)
	if err != nil {
		t.Errorf("%q: %v", word, err)
		return
	}
	if !reflect.DeepEqual(got, want) {
		gotJSON, _ := json.Marshal(got)
		wantJSON, _ := json.Marshal(want)
		t.Errorf("%q:\n got %s\nwant %s", word, gotJSON, wantJSON)
	}
}

// What the TypeScript lookup answers, recorded by
// apps/api/src/contract/dictionary.spec.ts.
func TestLookupMatchesTheRecord(t *testing.T) {
	db := open(t)
	var recorded struct {
		LookupWord []struct {
			Word  string         `json:"word"`
			Entry *wordnet.Entry `json:"entry"`
		} `json:"lookupWord"`
	}
	readJSON(t, "../../../../contract/dictionary.json", &recorded)
	if len(recorded.LookupWord) < 80 {
		t.Fatalf("only %d recorded words", len(recorded.LookupWord))
	}
	for _, c := range recorded.LookupWord {
		compare(t, db, c.Word, c.Entry)
	}
}

// The entries the card evals are scored against.
func TestLookupMatchesTheEvalDataset(t *testing.T) {
	db := open(t)
	var dataset map[string]*wordnet.Entry
	readJSON(t, "../../../../evals/datasets/dictionary.json", &dataset)
	if len(dataset) < 10 {
		t.Fatalf("only %d entries in the dataset", len(dataset))
	}
	for word, entry := range dataset {
		compare(t, db, word, entry)
	}
}

func TestLookupCapsTheSensesAndNumbersThem(t *testing.T) {
	db := open(t)
	entry, err := db.Lookup("run")
	if err != nil || entry == nil {
		t.Fatalf("run: %v, %v", entry, err)
	}
	if len(entry.Senses) != wordnet.MaxSenses {
		t.Fatalf("%d senses, want the cap of %d", len(entry.Senses), wordnet.MaxSenses)
	}
	if entry.Senses[0].SenseID != "s0" || entry.Senses[11].SenseID != "s11" {
		t.Errorf("sense ids run %s..%s", entry.Senses[0].SenseID, entry.Senses[11].SenseID)
	}
	for _, synonym := range entry.Synonyms {
		if synonym == "run" {
			t.Error("the word is listed as its own synonym")
		}
	}
}

func TestLookupIsSafeFromManyGoroutines(t *testing.T) {
	db := open(t)
	want, _ := db.Lookup("address")
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				got, err := db.Lookup("address")
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Errorf("concurrent lookup differed: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestOpenFailsWithoutTheFiles(t *testing.T) {
	if _, err := wordnet.Open(t.TempDir()); err == nil {
		t.Fatal("opened a directory with no database in it")
	}
}

func TestLookupReportsADamagedDatabase(t *testing.T) {
	source := wordnettest.Dir(t)
	dir := t.TempDir()
	for _, name := range []string{"adv", "adj", "verb", "noun"} {
		index, err := os.ReadFile(source + "/index." + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dir+"/index."+name, index, 0o644); err != nil {
			t.Fatal(err)
		}
		// A data file that does not hold what the index points at.
		if err := os.WriteFile(dir+"/data."+name, []byte("truncated\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	db, err := wordnet.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if entry, err := db.Lookup("address"); err == nil {
		t.Fatalf("a damaged database answered %v", entry)
	}
	if entry, err := db.Lookup("zzyzx"); err != nil || entry != nil {
		t.Fatalf("a word in no index: %v, %v", entry, err)
	}
}
