package main

import (
	"log"
	"os"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/auth"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/dictionary"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/session"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/wordnet"
)

// logBootState says once, when the process starts, what this deploy will and
// will not do.
func logBootState() {
	checkAPIKeys()

	// Whether the key-spending routes are behind sign-in is the one setting
	// that decides who can run up the bill, so it is stated at boot and not
	// left to be inferred from a 401 later.
	if auth.SignInRequired() {
		log.Print("[Bootstrap] REQUIRE_SIGN_IN is on: only signed-in callers can use the model routes.")
		if os.Getenv("API_JWT_SECRET") == "" {
			log.Print("[Bootstrap]   API_JWT_SECRET is not set, so every one of those requests will be refused.")
		}
		return
	}

	log.Print("[Bootstrap] REQUIRE_SIGN_IN is off: the model routes are open to anyone who can reach this API.")
	// The lock fails open on anything but the exact string, so a near-miss
	// such as "TRUE" or "1" would otherwise leave a public deploy unlocked in
	// silence.
	if value := os.Getenv("REQUIRE_SIGN_IN"); value != "" {
		log.Printf("[Bootstrap]   REQUIRE_SIGN_IN is set to %q, so the lock is OFF. Only the exact value \"true\" turns it on.", value)
	}
}

// Without a key the calls that need it fail at request time as a 502, which
// reads like a bug in the app and not a missing setup step. Say so at boot.
//
// These warn and do not exit, on purpose: every deterministic path (the
// sentence cap, request validation, dictionary lookups, grammar notes) works
// without any key at all, and those are worth being able to run.
func checkAPIKeys() {
	if os.Getenv("OPENAI_API_KEY") == "" && os.Getenv("OLLAMA_MODEL") == "" {
		log.Print("[Bootstrap] OPENAI_API_KEY is not set (nor OLLAMA_MODEL).")
		log.Print("[Bootstrap]   /propose and word cards will return 502 until it is.")
		log.Print("[Bootstrap]   Grammar notes, the sentence cap and validation still work.")
	}
	if os.Getenv("ELEVENLABS_API_KEY") == "" || os.Getenv("ELEVENLABS_VOICE_ID") == "" {
		log.Print("[Bootstrap] ELEVENLABS_API_KEY or ELEVENLABS_VOICE_ID is not set.")
		log.Print("[Bootstrap]   Synthesised pronunciation returns 502.")
		log.Print("[Bootstrap]   Dictation does not need it: with no ElevenLabs key it")
		log.Print("[Bootstrap]   transcribes with OpenAI instead.")
	}
}

// sessionStore decides which store, once at boot.
//
// In memory unless REDIS_URL says otherwise, so a checkout with no
// infrastructure runs. Set the variable and the same application scales past
// one instance and stops losing reviews on restart.
func sessionStore() session.Store {
	url := os.Getenv("REDIS_URL")
	if url == "" {
		log.Print("[SessionStore] Sessions in memory. One API instance only; a restart drops them.")
		return session.NewMemory()
	}

	connection, err := session.Connect(url)
	if err != nil {
		// A deploy that asked for Redis and silently got memory would look
		// fine until the second instance started losing sessions.
		log.Fatalf("[SessionStore] %v", err)
	}
	log.Print("[SessionStore] Sessions in Redis.")
	return session.NewRedis(connection)
}

// words opens the dictionary: WordNet from WORDNET_DIR, or from wordnet/
// beside the binary's working directory, where `go run ./cmd/wordnet-fetch`
// puts it.
//
// A missing database warns and does not exit, for the same reason a missing
// key does: everything that needs no dictionary still works, and a card asked
// for meanwhile is told the dictionary cannot be reached, which is true.
func words() *dictionary.Service {
	dir := os.Getenv("WORDNET_DIR")
	if dir == "" {
		dir = "wordnet"
	}
	db, err := wordnet.Open(dir)
	if err != nil {
		log.Printf("[Dictionary] WordNet is not readable at %q, so word cards will fail: %v", dir, err)
		log.Print("[Dictionary]   Run `go run ./cmd/wordnet-fetch`, or point WORDNET_DIR at the files.")
		return dictionary.New(nil)
	}
	log.Printf("[Dictionary] WordNet open at %q.", dir)
	return dictionary.New(db)
}
