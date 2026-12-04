# api-go

The API, being ported from TypeScript (`apps/api`, Hono) to Go. It runs beside
the Hono API until it answers every request the same way; `apps/api` is what
serves until then.

```bash
go run ./cmd/api      # http://localhost:3001, or $PORT
go test ./...
```

Go 1.24 or newer. No dependencies outside the standard library so far.

## How "the same way" is checked

`contract/fixtures.json` at the repository root is every answer the Hono API
gives, recorded with the model SDK stubbed. `internal/app/contract_test.go`
replays it against this service and compares status, headers and body.

A case runs once every route it touches is ported; the rest are skipped by
name, so `go test ./internal/app -v` is the list of what remains. See
`contract/README.md` for how the file is recorded.

## What is here

| Package | What it does |
| --- | --- |
| `cmd/api` | The server: port, graceful shutdown. |
| `internal/app` | Route wiring, and the contract test. |
| `internal/httpx` | Error shapes, JSON, CORS, the body limit, the NDJSON writer. |
| `internal/partialjson` | Reads JSON that has not finished arriving. |
| `internal/llm` | Reads a model's streamed structured answer (OpenAI Responses and Chat Completions formats). |
| `internal/propose` | The streaming preview: what is safe to send while the model is still writing. |

## Status

Ported: `/health`, 404s, CORS, the body limit — 5 of the 42 contract cases.

The three packages at the bottom of the table are the part of the port with
no library to lean on, built first to find out whether it works. Given the
model's answer from the contract as a raw provider stream, cut at any chunk
size, they produce the same preview lines the Hono API sent.

Not checked yet: the stream reader against a live provider. Its tests use
streams written from the providers' documented formats, not captured ones.

Still to port, in order: guards, rate limiter, sessions and telemetry; the
shared validation and text logic; the dictionary; the request side of the
model client; then the services.
