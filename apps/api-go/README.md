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

Two recorded files at the repository root, both written by tests in
`apps/api` and both replayed here. See `contract/README.md`.

- `contract/fixtures.json` is every answer the Hono API gives over HTTP, with
  the model SDK stubbed. `internal/app/contract_test.go` replays it against
  this service and compares status, headers and body. A case runs once every
  route it touches is ported; the rest are skipped by name, so
  `go test ./internal/app -v` is the list of what remains.
- `contract/shared.json` is what the logic shared with the web app answers:
  sentence splitting, span location, request validation, the lesson units.
  This service has its own copy of that logic, and `internal/text`,
  `internal/schema` and `internal/lesson` are tested against the record.

## What is here

| Package | What it does |
| --- | --- |
| `cmd/api` | The server: port, graceful shutdown. |
| `internal/app` | Route wiring, and the contract test. |
| `internal/httpx` | Error shapes, JSON, CORS, the body limit, the NDJSON writer. |
| `internal/text` | Sentence splitting, span location and which word a change teaches, answering as the web app's JavaScript does. |
| `internal/schema` | The shape of every request, and the refusals for bodies that do not fit. |
| `internal/lesson` | The daily lesson's units and questions. |
| `internal/validate` | The checks the schemas are built from, refusing in the words the web app already shows. |
| `internal/auth` | Who is calling: the token check, and the optional sign-in lock. |
| `internal/ratelimit` | Per-address request limits. |
| `internal/session` | Where a proposal is kept between `/propose` and `/card`: memory, or Redis. |
| `internal/telemetry` | The in-memory counters behind `/telemetry`. |
| `internal/partialjson` | Reads JSON that has not finished arriving. |
| `internal/llm` | Reads a model's streamed structured answer (OpenAI Responses and Chat Completions formats). |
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

Not checked yet: the stream reader against a live provider. Its tests use
streams written from the providers' documented formats, not captured ones.

Still to port, in order: the dictionary; the request side of the model client;
then the services.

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

## Tests that need Redis

`internal/session` tests the Redis store against a real server: the one at
`REDIS_TEST_URL` if set, otherwise a throwaway `redis-server` if one is
installed, otherwise that one test is skipped. CI sets `REDIS_TEST_URL`.
