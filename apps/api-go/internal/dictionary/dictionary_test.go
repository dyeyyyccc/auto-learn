package dictionary

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/wordnet"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/wordnet/wordnettest"
)

// What the TypeScript reader answers, recorded by
// apps/api/src/contract/dictionary.spec.ts.
func TestPickPronunciationMatchesTheRecord(t *testing.T) {
	raw, err := os.ReadFile("../../../../contract/dictionary.json")
	if err != nil {
		t.Fatal(err)
	}
	var recorded struct {
		PickPronunciation []struct {
			Entries       []PhoneticSource `json:"entries"`
			Pronunciation Pronunciation    `json:"pronunciation"`
		} `json:"pickPronunciation"`
	}
	if err := json.Unmarshal(raw, &recorded); err != nil {
		t.Fatal(err)
	}
	if len(recorded.PickPronunciation) < 15 {
		t.Fatalf("only %d recorded payloads", len(recorded.PickPronunciation))
	}
	for i, c := range recorded.PickPronunciation {
		if got := PickPronunciation(c.Entries); !reflect.DeepEqual(got, c.Pronunciation) {
			gotJSON, _ := json.Marshal(got)
			wantJSON, _ := json.Marshal(c.Pronunciation)
			t.Errorf("payload %d: got %s, want %s", i, gotJSON, wantJSON)
		}
	}
}

// counting wraps a database and counts the lookups that reach it.
type counting struct {
	Senses
	calls int
	err   error
}

func (c *counting) Lookup(word string) (*wordnet.Entry, error) {
	c.calls++
	if c.err != nil {
		return nil, c.err
	}
	return c.Senses.Lookup(word)
}

func realSenses(t *testing.T) *counting {
	t.Helper()
	db, err := wordnet.Open(wordnettest.Dir(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return &counting{Senses: db}
}

func TestLookupFindsAWordAndAnswersARepeatFromCache(t *testing.T) {
	senses := realSenses(t)
	service := New(senses)

	first := service.Lookup("Substantial")
	if first.Status != Found || first.Entry.Word != "substantial" || len(first.Entry.Senses) == 0 {
		t.Fatalf("substantial: %+v", first)
	}
	again := service.Lookup("SUBSTANTIAL")
	if again.Entry != first.Entry || senses.calls != 1 {
		t.Errorf("the repeat went back to WordNet (%d reads)", senses.calls)
	}
}

func TestLookupReportsAnAbsentWordAsAbsentAndRemembersIt(t *testing.T) {
	senses := realSenses(t)
	service := New(senses)

	for i := 0; i < 2; i++ {
		if got := service.Lookup("zzyzx"); got.Status != Absent || got.Entry != nil {
			t.Fatalf("zzyzx: %+v", got)
		}
	}
	if senses.calls != 1 {
		t.Errorf("an absent word was looked up %d times", senses.calls)
	}
}

func TestLookupReportsABrokenDatabaseAsUnavailableAndDoesNotRememberIt(t *testing.T) {
	senses := &counting{err: errors.New("disk on fire")}
	service := New(senses)

	if got := service.Lookup("address"); got.Status != Unavailable {
		t.Fatalf("a failed read: %+v", got)
	}
	// The failure was not cached: once the database is back, so is the word.
	senses.err = nil
	senses.Senses = sensesFunc(func(word string) (*wordnet.Entry, error) {
		return &wordnet.Entry{Word: word}, nil
	})
	if got := service.Lookup("address"); got.Status != Found {
		t.Fatalf("after recovery: %+v", got)
	}

	if got := New(nil).Lookup("address"); got.Status != Unavailable {
		t.Fatalf("no database: %+v", got)
	}
}

type sensesFunc func(string) (*wordnet.Entry, error)

func (f sensesFunc) Lookup(word string) (*wordnet.Entry, error) { return f(word) }

// freeDictionary serves a handler in place of api.dictionaryapi.dev.
func freeDictionary(t *testing.T, handler http.HandlerFunc) (*Service, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	service := New(nil)
	service.PronounceFrom(server.URL+"/en", server.Client())
	return service, &hits
}

func TestPronunciationReadsAnEntryAndKeepsIt(t *testing.T) {
	var asked string
	service, hits := freeDictionary(t, func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.EscapedPath()
		w.Write([]byte(`[{"word":"lead","phonetic":"/liːd/","meanings":[],
			"phonetics":[{"text":"/lɛd/","audio":""},{"text":"/liːd/","audio":"//cdn.example/lead-us.mp3"}]}]`))
	})

	for i := 0; i < 2; i++ {
		got := service.Pronunciation(context.Background(), "Lead")
		if got.IPA == nil || *got.IPA != "/liːd/" || got.AudioURL == nil || *got.AudioURL != "https://cdn.example/lead-us.mp3" {
			t.Fatalf("lead: %+v", got)
		}
	}
	if asked != "/en/lead" || hits.Load() != 1 {
		t.Errorf("asked %q, %d times", asked, hits.Load())
	}
}

func TestPronunciationEscapesTheWordAsJavaScriptDoes(t *testing.T) {
	var asked string
	service, _ := freeDictionary(t, func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.EscapedPath()
		w.WriteHeader(http.StatusNotFound)
	})
	service.Pronunciation(context.Background(), "o'clock/a b?É")
	if want := "/en/o'clock%2Fa%20b%3F%C3%A9"; asked != want {
		t.Errorf("asked %q, want %q", asked, want)
	}
}

func TestPronunciationKeepsANotFoundButNotAnOutage(t *testing.T) {
	status := http.StatusNotFound
	service, hits := freeDictionary(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
	})
	nothing := Pronunciation{}

	// 404 is an answer about the word, and worth keeping.
	for i := 0; i < 2; i++ {
		if got := service.Pronunciation(context.Background(), "zzyzx"); got != nothing {
			t.Fatalf("404: %+v", got)
		}
	}
	if hits.Load() != 1 {
		t.Errorf("a 404 was asked for %d times", hits.Load())
	}

	// A 500 says nothing about the word, so the next request asks again.
	status = http.StatusInternalServerError
	for i := 0; i < 2; i++ {
		if got := service.Pronunciation(context.Background(), "robust"); got != nothing {
			t.Fatalf("500: %+v", got)
		}
	}
	if hits.Load() != 3 {
		t.Errorf("an outage was cached: %d requests", hits.Load())
	}
}

func TestPronunciationIsSilentOnAnythingItCannotRead(t *testing.T) {
	bodies := map[string]string{
		"object":   `{"title":"No Definitions Found"}`,
		"garbage":  `<html>`,
		"mistyped": `[{"phonetics":[{"text":7}]}]`,
		"null":     `null`,
	}
	service, hits := freeDictionary(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(bodies[r.URL.Path[len("/en/"):]]))
	})
	for word := range bodies {
		for i := 0; i < 2; i++ {
			if got := service.Pronunciation(context.Background(), word); got != (Pronunciation{}) {
				t.Errorf("%s: %+v", word, got)
			}
		}
	}
	if int(hits.Load()) != 2*len(bodies) {
		t.Errorf("an unreadable answer was cached: %d requests", hits.Load())
	}
}

func TestPronunciationGivesUpOnASlowAnswer(t *testing.T) {
	release := make(chan struct{})
	service, _ := freeDictionary(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	defer close(release)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	started := time.Now()
	if got := service.Pronunciation(ctx, "slow"); got != (Pronunciation{}) {
		t.Fatalf("slow: %+v", got)
	}
	if waited := time.Since(started); waited > 2*time.Second {
		t.Errorf("waited %s", waited)
	}
}

func TestCacheForgetsTheLeastRecentlyUsedAndTheExpired(t *testing.T) {
	now := time.Unix(0, 0)
	c := newCache[int](2, time.Hour)
	c.now = func() time.Time { return now }

	c.set("a", 1)
	c.set("b", 2)
	c.get("a")
	c.set("c", 3)
	if _, ok := c.get("b"); ok {
		t.Error("the least recently used entry survived")
	}
	if v, ok := c.get("a"); !ok || v != 1 {
		t.Error("a recently used entry was dropped")
	}

	now = now.Add(time.Hour)
	if _, ok := c.get("a"); ok {
		t.Error("an entry outlived its hour")
	}
	if len(c.entries) != 1 || c.order.Len() != 1 {
		t.Errorf("%d entries left, %d in order", len(c.entries), c.order.Len())
	}
}
