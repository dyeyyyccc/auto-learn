# The API's contract

Four records, all written by tests in `apps/api` and replayed by the Go port.

## The HTTP surface

`fixtures.json` is every answer the API gives, recorded from the running app
with the model SDK stubbed: 45 cases (128 requests) covering all the routes, their refusals,
the two NDJSON streams, CORS, the body limit, the rate limiter and the sign-in
lock.

It exists so that the Go port in `apps/api-go` can be held to the Hono API in
`apps/api` by a test instead of by reading two codebases side by side.

- **Cases** are written in `apps/api/src/contract/cases.ts`.
- **`apps/api/src/contract/contract.spec.ts`** plays them against the real app
  and fails if an answer differs from this file. Re-record after an intended
  change:

  ```bash
  UPDATE_CONTRACT=1 pnpm --filter api test:jest contract.spec
  ```

  Name the spec, as above. `contract` alone matches the whole directory and
  re-records the other files too.

- **`apps/api-go`** replays the same file against itself with `go test ./...`.

The model answers are stubbed per SDK function (`generateObject`,
`streamObject`, and so on), because that is where the TypeScript recorder cuts
in. The Go replay has no SDK, so it puts each stub on the wire instead: its
model client runs for real against a fake provider that recognises each
request and answers it from the same queues in the provider's own format.
Two things follow for whoever writes a case:

- The `partials` of a streamed stub must each be the finished object cut
  short, as a real stream's are. The Go replay sends the object as text and
  cannot produce anything else.
- Stubbed speech must be bytes that begin like the audio type they claim. The
  Go service names the type from the bytes, as the real SDK does.

A case may also carry `pronunciation`: what the Free Dictionary answers. With
none, it is unreachable for that case.

## The shared logic

`shared.json` is the second record: what `packages/shared` answers for a few
hundred inputs. The Go port cannot import that package, so it carries its own
copy of the logic the API uses, and this file is what keeps the two copies
from drifting.

It holds sentence splits, located spans, the word a change teaches, 439
request bodies with either the parsed request or the refusal message, and the
lesson units.

- **Inputs** are in `apps/api/src/contract/shared-cases.ts`.
- **`apps/api/src/contract/shared.spec.ts`** records and checks it, with the
  same `UPDATE_CONTRACT=1` switch (`test:jest shared.spec`).
- **`apps/api-go`** replays it in `internal/text`, `internal/schema` and
  `internal/lesson`.

## The dictionary

`dictionary.json` is the third record: the WordNet entry the API builds for 82
words (senses, their order and numbering, synonyms, and the words that are not
there), and what it reads out of 19 Free Dictionary pronunciation payloads.

- **Inputs** are in `apps/api/src/contract/dictionary-cases.ts`.
- **`apps/api/src/contract/dictionary.spec.ts`** records and checks it, with
  the same `UPDATE_CONTRACT=1` switch (`test:jest dictionary.spec`).
- **`apps/api-go`** replays it in `internal/wordnet` and `internal/dictionary`.

The words are chosen to avoid one thing. `wordpos` reads WordNet's four files
at once and lists a word's parts of speech in the order the reads finish. For
about 3,100 words two files need the same number of reads, the order is a race,
and the TypeScript API does not always number those words' senses the same way
twice. None of them is in the record. On a busy machine the race can go the
other way for any word with two parts of speech, so the spec asks again a few
times before it calls a lookup different.

## The model calls

`model.json` is the fourth record, and the only one written by vitest, because
it needs the real model SDK. With `fetch` replaced, each of 89 calls is made
the way the services make it, and the record holds the HTTP requests that came
out (address, key header, body or form), the waits between attempts, and what
the SDK made of each canned answer: the object, text, audio or transcript, or
that the call failed. It also holds every prompt, built from enough inputs to
pin each branch.

- **Calls** are in `apps/api/src/contract/model-cases.ts`.
- **`apps/api/src/contract/model.test.ts`** records and checks it:

  ```bash
  UPDATE_CONTRACT=1 pnpm --filter api test:vitest model
  ```

- **`apps/api-go`** has no SDK. `internal/llm` writes the same requests and
  reads the same answers itself, and replays this file to prove it.

One result in the record is `hung` rather than failed. When the provider
refuses a streamed request on every attempt, the SDK ends the stream of
partial objects quietly and never settles the final one, so the TypeScript
`/propose/stream` and `/card/stream` wait on it without sending an error line.
The Go client reports that call as failed.

## Reading a case

Each case runs against a fresh app. `env` is set for the case, `model` holds
what each stubbed SDK function answers (one queue per function, consumed in
order), and `steps` are sent in order so a later step sees the state an earlier
one left.

Three things are replaced before comparing, because they differ on every run:
UUIDs become `<uuid>`, ISO timestamps become `<timestamp>`, and a request string
such as `$0.sessionId` is filled in from the JSON that step 0 answered with.

Only the response headers named in `contract.spec.ts` are part of the contract.

## Not covered yet

A full word card over HTTP. Its case is added with the `/card` route, now that
the dictionary it needs is recorded above.
