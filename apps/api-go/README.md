# api-go

The API. Ported from TypeScript (`apps/api`, Hono), which it replaced: the
deploy in `render.yaml` and `pnpm dev` both run this.

```bash
cp .env.example .env         # add OPENAI_API_KEY
go run ./cmd/wordnet-fetch   # once: the dictionary's files, 27 MB
go run ./cmd/api             # http://localhost:3001, or $PORT
go test ./...
```

Go 1.24 or newer. Two dependencies: the Redis client, and `uniseg` for Unicode sentence boundaries.

## How "the same way" is checked

Four recorded files at the repository root, all written by tests in
`apps/api` and all replayed here. See `contract/README.md`.

- `contract/fixtures.json` is every answer the Hono API gives over HTTP, with
  the model SDK stubbed. `internal/app/contract_test.go` replays it against
  this service and compares status, headers and body, for all 45 cases. The
  model client is not stubbed out: it runs against a fake provider that
  answers each request from the case's stubs, in the provider's own format.
- `contract/shared.json` is what the logic shared with the web app answers:
  sentence splitting, span location, request validation, the lesson units.
  This service has its own copy of that logic, and `internal/text`,
  `internal/schema` and `internal/lesson` are tested against the record.
- `contract/dictionary.json` is what the dictionary answers: the WordNet entry
  for 82 words and the pronunciation read out of 19 Free Dictionary payloads.
  `internal/wordnet` and `internal/dictionary` are tested against it, and
  against the entries the card evals use in `evals/datasets/dictionary.json`.
- `contract/model.json` is what the TypeScript API's model SDK puts on the
  wire for 89 calls, and what it makes of each answer. `internal/llm` makes
  the same calls with no SDK and is tested against it, prompts included.

## What is here

| Package | What it does |
| --- | --- |
| `cmd/api` | The server: port, graceful shutdown, and what it opens at boot. |
| `internal/app` | Route wiring, the upload handling for `/dictate`, and the contract test. |
| `internal/propose` | Reviews a paste: applies silent fixes, locates every edit, opens the session, and withholds what the gate holds. Also the streaming preview. |
| `internal/card` | Opens a gate: a dictionary-grounded card or a one-line note, whole or streamed. |
| `internal/converse` | The speaking partner: a reply and a review of each turn, and a checked word to try. |
| `internal/feedback` | The daily lesson: a verdict on an answer with a gated rewrite, and the lesson's word. |
| `internal/speech` | A word or a reply, out loud. |
| `internal/dictate` | A recording, transcribed. |
| `internal/cache` | Recently used values, kept for a fixed time, bounded by count or by size. |
| `internal/httpx` | Error shapes, JSON, CORS, the body limit, the NDJSON writer. |
| `internal/text` | Sentence splitting, span location and which word a change teaches, answering as the web app's JavaScript does. |
| `internal/schema` | The shape of every request, and the refusals for bodies that do not fit. |
| `internal/lesson` | The daily lesson's units and questions. |
| `internal/wordnet` | Reads a word's senses and synonyms out of the WordNet files on disk. |
| `internal/dictionary` | The lookup a word card is built on: WordNet senses, and pronunciation from Free Dictionary, each cached for a day. |
| `cmd/wordnet-fetch` | Downloads the WordNet files. |
| `cmd/eval-target` | Makes the two model calls the evals score and returns the model's output whole. Local only, never deployed. |
| `internal/validate` | The checks the schemas are built from, refusing in the words the web app already shows. |
| `internal/auth` | Who is calling: the token check, and the optional sign-in lock. |
| `internal/ratelimit` | Per-address request limits. |
| `internal/session` | Where a proposal is kept between `/propose` and `/card`: memory, or Redis. |
| `internal/telemetry` | The in-memory counters behind `/telemetry`. |
| `internal/partialjson` | Reads JSON that has not finished arriving. |
| `internal/llm` | The model calls: prompts, answer schemas, retries and deadlines, for structured answers (whole or streamed), plain text, speech and transcription. OpenAI, ElevenLabs, and Ollama or VoiceStudio when configured. |

## Status

Every route is ported, and all 45 contract cases pass.

Sessions are stored as the same JSON under the same Redis key as the
TypeScript API, so while both run either can open a gate the other wrote.
`REDIS_URL` selects Redis; without it sessions are in memory.

Not checked yet:

- The model client against a live provider. Its requests are held to what the
  TypeScript API's SDK sends, and its answers to what that SDK reads, but the
  answers themselves are written from the providers' documented formats, not
  captured from them.
- The evals. The way to run them against this service is built and checked
  against a stand-in provider (`go run ./cmd/eval-target`, then
  `pnpm eval --target=http://localhost:3002`; see `evals/README.md`), but
  they have not been run against a real model, which needs a key.

Both are still worth doing. The switch to this service was made on the
strength of the recorded contract alone.

`apps/api` is still in the repository and still has two jobs: its tests record
the contract this service is held to, and the evals import its prompts.
Deleting it means moving both first.

`OPENAI_BASE_URL` moves the OpenAI calls to another address, as it does for
the TypeScript API's SDK.

## Where the routes differ from the TypeScript API

Three places, all deliberate:

- A streamed route whose model call is refused on every attempt sends an
  `error` line. The TypeScript API's SDK leaves that stream open with nothing
  on it.
- When the speaking partner's reply fails, this service still waits for the
  review of the same turn before answering 502, where the TypeScript API
  answers at once and lets the review finish unseen. The answer is the same.
- A gate whose stored reason is empty gets the default note. The TypeScript
  API would show the empty string.

## Where Go and JavaScript differ

The browser counts sentences as you type and slices them at offsets this API
computes, so `internal/text` has to agree with JavaScript exactly:

- Offsets and lengths count UTF-16 code units, so an emoji is two.
- Whitespace is JavaScript's set, which differs from Go's in two characters.
- Sentences follow the Unicode rules as JavaScript's `Intl.Segmenter` applies
  them. The segmentation library used here carries slightly older tables, so
  two rules are applied on top of it; `sentences.go` says which.

Beyond the recorded cases, each of these was compared against the TypeScript
on random input (200,000 texts for sentence splitting, 60,000 each for the
rest) with no differences.

## Model calls

`internal/llm` does by hand what the TypeScript API gets from an SDK. Three
things follow the SDK's behaviour exactly, because they change what a provider
sees or how long a reader waits:

- A failed call is tried again only when another attempt can help: no
  connection, 408, 409, 429, or any 5xx. The wait doubles from two seconds,
  unless the provider names one under a minute.
- A structured answer is checked against the same schema the provider was
  given. One that does not fit is an error and is not asked for again.
- Audio is typed by how its bytes begin, which decides the file name and type
  a recording is uploaded under.

As in the TypeScript API, each call has one deadline that covers all of its
attempts. Where this differs: a streamed call that the provider refuses on
every attempt fails here, where the SDK leaves the caller waiting.

## WordNet

Word senses come from the WordNet database, read off local disk. The files are
27 MB and are not in the repository:

```bash
go run ./cmd/wordnet-fetch
```

That downloads the same `wordnet-db` release the TypeScript API installs,
checks it against the checksum in `pnpm-lock.yaml`, and unpacks it into
`wordnet/`. The tests look in `WORDNET_DIR`, then `wordnet/`, then the copy
under `node_modules` from `pnpm install`; with none of them they are skipped
locally and fail in CI.

The TypeScript API reads WordNet through `wordpos`, which reads four files at
once and lists a word's parts of speech in the order the reads finish. This
reader gives the order that produces, fewest reads first. Compared over all
83,253 single words in WordNet against three TypeScript runs, it matched every
run for 83,183 of them. For the other 70 the TypeScript runs disagreed with
each other, because two files tie and the order is a race there; this reader
matched one of the runs and gives the same answer every time.

When a data file does not hold what the index points at, the TypeScript API
drops that part of speech and carries on. This reader reports the lookup as
unavailable instead.

## Tests that need Redis

`internal/session` tests the Redis store against a real server: the one at
`REDIS_TEST_URL` if set, otherwise a throwaway `redis-server` if one is
installed, otherwise that one test is skipped. CI sets `REDIS_TEST_URL`.
