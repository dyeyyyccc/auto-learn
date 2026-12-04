# The API's HTTP contract

`fixtures.json` is every answer the API gives, recorded from the running app
with the model SDK stubbed: 42 cases (113 requests) covering all the routes, their refusals,
the two NDJSON streams, CORS, the body limit, the rate limiter and the sign-in
lock.

It exists so that the Go port in `apps/api-go` can be held to the Hono API in
`apps/api` by a test instead of by reading two codebases side by side.

- **Cases** are written in `apps/api/src/contract/cases.ts`.
- **`apps/api/src/contract/contract.spec.ts`** plays them against the real app
  and fails if an answer differs from this file. Re-record after an intended
  change:

  ```bash
  UPDATE_CONTRACT=1 pnpm --filter api test:jest contract
  ```

- **`apps/api-go`** replays the same file against itself with `go test ./...`.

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

A full word card. It needs the dictionary (WordNet on disk, plus a
pronunciation lookup over the network), so its case is added when the
dictionary is ported.
