package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

var ctx = context.Background()

func sentences() []Sentence {
	return []Sentence{{
		Index:    0,
		Original: "The effect was big.",
		Text:     "The effect was big.",
		Gated: []Gated{{
			ID: "gate-1", Type: "word-choice", Original: "big", Start: 15, End: 18,
			Teaser: "stronger word available", Replacement: "substantial", Reason: "More precise.",
		}},
	}}
}

// fakeKV is a map behind the two commands, recording the expiry it was asked
// for.
type fakeKV struct {
	values map[string]string
	ttls   map[string]time.Duration
	fail   error
}

func newFakeKV() *fakeKV {
	return &fakeKV{values: map[string]string{}, ttls: map[string]time.Duration{}}
}

func (f *fakeKV) Get(_ context.Context, key string) (string, bool, error) {
	if f.fail != nil {
		return "", false, f.fail
	}
	value, ok := f.values[key]
	return value, ok, nil
}

func (f *fakeKV) Set(_ context.Context, key, value string, ttl time.Duration) error {
	if f.fail != nil {
		return f.fail
	}
	f.values[key], f.ttls[key] = value, ttl
	return nil
}

// Everything both stores have to do the same way.
func testStore(t *testing.T, store Store) {
	t.Helper()

	created, err := store.Create(ctx, "academic", sentences())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(created.ID) {
		t.Errorf("id %q is not a version-4 UUID", created.ID)
	}
	if age := time.Now().UnixMilli() - created.CreatedAt; age < 0 || age > 5000 {
		t.Errorf("createdAt %d is not now in milliseconds", created.CreatedAt)
	}

	found, ok, err := store.Get(ctx, created.ID)
	if err != nil || !ok {
		t.Fatalf("Get: %v, found %v", err, ok)
	}
	// Wordings included: the withheld replacement is what the store is for.
	if !reflect.DeepEqual(found, created) {
		t.Errorf("read back\n got: %+v\nwant: %+v", found, created)
	}

	if _, ok, err := store.Get(ctx, "nobody"); ok || err != nil {
		t.Errorf("an unknown session: found %v, err %v", ok, err)
	}

	sentence, gate, err := FindSuggestion(ctx, store, created.ID, "gate-1")
	if err != nil || gate == nil || gate.Replacement != "substantial" || sentence.Index != 0 {
		t.Errorf("FindSuggestion: %+v %+v %v", sentence, gate, err)
	}
	if _, gate, _ := FindSuggestion(ctx, store, created.ID, "not-a-gate"); gate != nil {
		t.Error("found a gate that is not in the session")
	}
	if _, gate, _ := FindSuggestion(ctx, store, "nobody", "gate-1"); gate != nil {
		t.Error("found a gate in a session that does not exist")
	}
	if sentence, _ := FindSentence(ctx, store, created.ID, 0); sentence == nil || sentence.Text != "The effect was big." {
		t.Errorf("FindSentence: %+v", sentence)
	}
	if sentence, _ := FindSentence(ctx, store, created.ID, 3); sentence != nil {
		t.Error("found a sentence the paste did not have")
	}

	other, _ := store.Create(ctx, "grammar", nil)
	if other.ID == created.ID {
		t.Error("two sessions share an id")
	}
}

func TestMemoryStore(t *testing.T) { testStore(t, NewMemory()) }

func TestMemoryStoreForgetsASessionAfterAnHour(t *testing.T) {
	now := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	store := NewMemory()
	store.now = func() time.Time { return now }

	created, _ := store.Create(ctx, "academic", sentences())

	now = now.Add(TTL - time.Second)
	if _, ok, _ := store.Get(ctx, created.ID); !ok {
		t.Fatal("gone before the hour was up")
	}
	// Reading a session does not keep it alive: the hour is from writing.
	now = now.Add(time.Second)
	if _, ok, _ := store.Get(ctx, created.ID); ok {
		t.Error("still there after an hour")
	}
	if len(store.entries) != 0 {
		t.Error("the expired session is still held")
	}
}

func TestMemoryStoreDropsTheLeastRecentlyUsedWhenFull(t *testing.T) {
	store := NewMemory()
	store.capacity = 3

	first, _ := store.Create(ctx, "academic", nil)
	second, _ := store.Create(ctx, "academic", nil)
	third, _ := store.Create(ctx, "academic", nil)
	// Someone is still reviewing the first.
	store.Get(ctx, first.ID)
	fourth, _ := store.Create(ctx, "academic", nil)

	if _, ok, _ := store.Get(ctx, second.ID); ok {
		t.Error("the least recently used session was kept")
	}
	for name, id := range map[string]string{"first": first.ID, "third": third.ID, "fourth": fourth.ID} {
		if _, ok, _ := store.Get(ctx, id); !ok {
			t.Errorf("the %s session was dropped", name)
		}
	}
}

func TestRedisStoreOverAMap(t *testing.T) {
	kv := newFakeKV()
	store := NewRedis(kv)
	testStore(t, store)

	created, _ := store.Create(ctx, "academic", sentences())
	key := "auto-learn:session:" + created.ID
	// Namespaced, and expired by Redis after the same hour.
	if _, ok := kv.values[key]; !ok {
		t.Errorf("not stored under %s", key)
	}
	if kv.ttls[key] != time.Hour {
		t.Errorf("expiry %v, want an hour", kv.ttls[key])
	}
}

func TestRedisStoreTreatsAnUnreadableSessionAsExpired(t *testing.T) {
	kv := newFakeKV()
	kv.values["auto-learn:session:broken"] = "{not json"

	if _, ok, err := NewRedis(kv).Get(ctx, "broken"); ok || err != nil {
		t.Errorf("found %v, err %v; want an expired session and no error", ok, err)
	}
}

func TestRedisStoreReportsAStoreItCannotReach(t *testing.T) {
	kv := newFakeKV()
	kv.fail = errors.New("connection refused")
	store := NewRedis(kv)

	if _, err := store.Create(ctx, "academic", sentences()); err == nil {
		t.Error("Create succeeded with Redis down")
	}
	// Not "expired": the reader's session may be fine, and saying otherwise
	// would have them resubmit into the same outage.
	if _, _, err := store.Get(ctx, "anything"); err == nil {
		t.Error("Get reported an expired session with Redis down")
	}
}

// What the TypeScript API writes for a session, byte for byte: the value its
// RedisSessionStore in apps/api stored for this proposal.
const writtenByTypeScript = `{"id":"57d50a80-1cae-4954-b5e8-97fa107e54d9","option":"academic","createdAt":1796357096085,"sentences":[{"index":0,"original":"The polcy had a big effect.","text":"The policy had a big effect.","silentFixes":[{"id":"8a1d2c3b-4e5f-4a6b-8c7d-9e0f1a2b3c4d","type":"typo","original":"polcy","replacement":"policy","start":4,"end":10,"note":"Misspelling."}],"gated":[{"id":"1b2c3d4e-5f60-4718-892a-3b4c5d6e7f80","type":"word-choice","original":"big","start":17,"end":20,"teaser":"stronger word available","replacement":"substantial","reason":"More precise."}]}]}`

// While both APIs run, either may be asked to open a gate the other wrote.
// So a session has to survive the trip in both directions unchanged.
func TestRedisStoreReadsAndWritesTheTypeScriptFormat(t *testing.T) {
	kv := newFakeKV()
	kv.values["auto-learn:session:57d50a80-1cae-4954-b5e8-97fa107e54d9"] = writtenByTypeScript

	proposal, ok, err := NewRedis(kv).Get(ctx, "57d50a80-1cae-4954-b5e8-97fa107e54d9")
	if err != nil || !ok {
		t.Fatalf("could not read a TypeScript session: %v", err)
	}
	if got := proposal.Sentences[0].Gated[0].Replacement; got != "substantial" {
		t.Errorf("replacement %q", got)
	}

	// Written back out, it is the same JSON: no key renamed, dropped or added.
	rewritten, _ := json.Marshal(proposal)
	if string(rewritten) != writtenByTypeScript {
		t.Errorf("round trip changed the session\n got: %s\nwant: %s", rewritten, writtenByTypeScript)
	}

	// And a session with nothing in it has empty lists, not nulls, which the
	// TypeScript side would fail to iterate.
	store := NewRedis(kv)
	empty, _ := store.Create(ctx, "grammar", []Sentence{{Index: 0, Original: "Fine.", Text: "Fine."}})
	stored := kv.values["auto-learn:session:"+empty.ID]
	if strings.Contains(stored, "null") {
		t.Errorf("stored a null: %s", stored)
	}
}

// The same store against a real Redis: REDIS_TEST_URL if set (CI), or a
// throwaway redis-server if one is installed.
func TestRedisStoreAgainstRedis(t *testing.T) {
	url := os.Getenv("REDIS_TEST_URL")
	if url == "" {
		binary, err := exec.LookPath("redis-server")
		if err != nil {
			t.Skip("no REDIS_TEST_URL and no redis-server installed")
		}
		listener, _ := net.Listen("tcp", "127.0.0.1:0")
		port := listener.Addr().(*net.TCPAddr).Port
		listener.Close()

		server := exec.Command(binary, "--port", fmt.Sprint(port), "--save", "", "--appendonly", "no")
		if err := server.Start(); err != nil {
			t.Fatalf("starting redis-server: %v", err)
		}
		t.Cleanup(func() { server.Process.Kill(); server.Wait() })
		url = fmt.Sprintf("redis://127.0.0.1:%d", port)
	}

	kv, err := Connect(url)
	if err != nil {
		t.Fatal(err)
	}
	client := kv.(redisClient).client
	t.Cleanup(func() { client.Close() })

	deadline := time.Now().Add(5 * time.Second)
	for client.Ping(ctx).Err() != nil {
		if time.Now().After(deadline) {
			t.Fatalf("Redis at %s did not answer", url)
		}
		time.Sleep(50 * time.Millisecond)
	}

	store := NewRedis(kv)
	testStore(t, store)

	created, _ := store.Create(ctx, "academic", sentences())
	ttl := client.PTTL(ctx, "auto-learn:session:"+created.ID).Val()
	if ttl <= 59*time.Minute || ttl > time.Hour {
		t.Errorf("Redis will expire the session in %v, want an hour", ttl)
	}
	client.Del(ctx, "auto-learn:session:"+created.ID)
}

func TestConnectRefusesAURLThatIsNotRedis(t *testing.T) {
	if _, err := Connect("https://example.com"); err == nil {
		t.Error("accepted a URL that is not a Redis URL")
	}
}
