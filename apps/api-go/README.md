# api-go

The API, being ported from TypeScript (`apps/api`, Hono) to Go. It runs beside
the Hono API until it answers every request the same way; `apps/api` is what
serves until then.

```bash
go run ./cmd/api      # http://localhost:3001, or $PORT
go test ./...
```

Go 1.24 or newer. Two dependencies: the Redis client, and `uniseg` for Unicode sentence boundaries.

## How "the same way" is checked

Four recorded files at the repository root, all written by tests in
`apps/api` and all replayed here. See `contract/README.md`.

- `contract/fixtures.json` is every answer the Hono API gives over HTTP, with
  the model SDK stubbed. `internal/app/contract_test.go` replays it against
  this service and compares status, headers and body. A case runs once every
  route it touches is ported; the rest are skipped by name, so
  `go test ./internal/app -v` is the list of what remains.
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
| `cmd/api` | The server: port, graceful shutdown. |
| `internal/app` | Route wiring, and the contract test. |
| `internal/httpx` | Error shapes, JSON, CORS, the body limit, the NDJSON writer. |
| `internal/text` | Sentence splitting, span location and which word a change teaches, answering as the web app's JavaScript does. |
| `internal/schema` | The shape of every request, and the refusals for bodies that do not fit. |
| `internal/lesson` | The daily lesson's units and questions. |
| `internal/wordnet` | Reads a word's senses and synonyms out of the WordNet files on disk. |
| `internal/dictionary` | The lookup a word card is built on: WordNet senses, and pronunciation from Free Dictionary, each cached for a day. |
| `cmd/wordnet-fetch` | Downloads the WordNet files. |
| `internal/validate` | The checks the schemas are built from, refusing in the words the web app already shows. |
| `internal/auth` | Who is calling: the token check, and the optional sign-in lock. |
| `internal/ratelimit` | Per-address request limits. |
| `internal/session` | Where a proposal is kept between `/propose` and `/card`: memory, or Redis. |
| `internal/telemetry` | The in-memory counters behind `/telemetry`. |
| `internal/partialjson` | Reads JSON that has not finished arriving. |
| `internal/llm` | The model calls: prompts, answer schemas, retries and deadlines, for structured answers (whole or streamed), plain text, speech and transcription. OpenAI, ElevenLabs, and Ollama or VoiceStudio when configured. |
| `internal/propose` | The streaming preview: what is safe to send while the model is still writing. |

## Status

Ported: `/health`, `/telemetry`, `/me`, 404s, CORS and the body limit, which
is 11 of the 42 contract cases.

Built and unit-tested, waiting for the routes that use them: the sign-in lock,
the per-route rate limits and the session stores. Their contract cases go
through model routes, so they stay skipped until those land.

Sessions are stored as the same JSON under the same Redis key as the
TypeScript API, so while both run either can open a gate the other wrote.
`REDIS_URL` selects Redis; without it sessions are in memory.

`internal/partialjson`, `internal/llm` and `internal/propose` are the part of
the port with no library to lean on, built first to find out whether it works.
Given the model's answer from the contract as a raw provider stream, cut at
any chunk size, they produce the same preview lines the Hono API sent.

Not checked yet: the model client against a live provider. Its requests are
held to what the TypeScript API's SDK sends, and its answers to what that SDK
reads, but the answers themselves are written from the providers' documented
formats, not captured from them.

The dictionary is built and tested but not behind a route yet; `/card` will
use it, and `cmd/api` does not open WordNet until then.

The model client is built and tested the same way: it makes every call the
services will need, but no route uses it yet.

Still to port: the services, and the routes in front of them.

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
