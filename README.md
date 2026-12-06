# auto-learn

auto-learn corrects one to three English sentences and teaches you the word
that fixed them.

You paste one to three sentences and choose a transform. The app returns them
corrected. It fixes mechanical slips (a misspelling, a space before a comma)
without asking and shows them in the diff. It holds every other change behind
a **gate**: you see that a better word exists, but not the word. When you open
the gate, you get a **card** about that word, and the word goes to your
**word bank**.

The audience is university students who write academic English as a second
language.

The repository is a pnpm monorepo: a Next.js web app, a Hono API, a shared
package, and an eval harness. Agents can start from [`llms.txt`](llms.txt).

```bash
pnpm install                              # install every workspace
cp apps/api/.env.example apps/api/.env    # then set OPENAI_API_KEY
pnpm dev                                  # web app on http://localhost:3000
pnpm dev:api                              # API on http://localhost:3001 (second terminal)
pnpm test                                 # jest + vitest, every package
pnpm typecheck                            # TypeScript, every package
pnpm eval --no-judge                      # model evals, deterministic scorers only
./scripts/deploy.sh                       # guided deploy to Render + Vercel
```

## Contents

- [Getting started](#getting-started): [Requirements](#requirements),
  [Install](#install), [Quickstart](#quickstart)
- [How-to guides](#how-to-guides): [Signing in](#signing-in),
  [Daily lessons](#daily-lessons), [Practise speaking](#practise-speaking),
  [Run without an OpenAI key](#run-without-an-openai-key),
  [Lock the API on a public deploy](#lock-the-api-on-a-public-deploy)
- [Explanation](#explanation): [The gate](#the-gate), [Layout](#layout),
  [Word bank sync](#word-bank-sync), [Limits](#limits)
- [Reference](#reference): [Environment variables](#environment-variables),
  [Scripts](#scripts), [Ports](#ports), [API routes](#api-routes),
  [Web routes](#web-routes), [File paths](#file-paths)
- [Project](#project): [Development](#development), [Tests](#tests),
  [Evals](#evals), [Deploying](#deploying), [Documentation](#documentation),
  [License](#license)

## Getting started

### Requirements

- Node.js 20.3 or newer (`engines.node` is `>=20.3`; CI uses Node 22).
- pnpm 10 (`packageManager` is `pnpm@10.33.0`; `corepack enable` installs it).
- An OpenAI API key, for proposals and cards. To run without one, see
  [Run without an OpenAI key](#run-without-an-openai-key).
- Optional: Postgres, for sign-in and daily lessons. See
  [Signing in](#signing-in).

<a id="running-it"></a>

### Install

```bash
git clone https://github.com/dyeyyyccc/auto-learn.git
cd auto-learn
pnpm install
cp apps/api/.env.example apps/api/.env
```

Open `apps/api/.env` and set `OPENAI_API_KEY`. This is the only variable you
must set. [Environment variables](#environment-variables) lists the others.

`pnpm install` also builds a WordNet index for the `wordpos` package. The
dictionary reads WordNet from local disk, so word senses need no network and
no key.

### Quickstart

Start the web app. `pnpm dev` builds `packages/shared` first, then starts
Next.js:

```bash
pnpm dev
```

In a second terminal, start the API:

```bash
pnpm dev:api
```

Start `pnpm dev` first. The API imports the built `packages/shared`, and
`pnpm dev:api` does not build it. On a fresh clone, `pnpm dev:api` alone fails
with `Cannot find module '.../@auto-learn/shared/dist/index.js'`.

The API prints its state at boot. With `apps/api/.env` copied from the example
and only `OPENAI_API_KEY` changed, the output is:

```text
[Bootstrap] ELEVENLABS_API_KEY or ELEVENLABS_VOICE_ID is not set.
[Bootstrap]   Synthesised pronunciation returns 502.
[Bootstrap]   Dictation does not need it: with no ElevenLabs key it
[Bootstrap]   transcribes with OpenAI instead.
[Bootstrap]   Words the dictionary has a recording for still play,
[Bootstrap]   and every card still shows its written pronunciation.
[Bootstrap] REQUIRE_SIGN_IN is off: the model routes are open to anyone who can reach this API.
[SessionStore] Sessions in memory. One API instance only; a restart drops them.
[Bootstrap] API listening on http://localhost:3001
```

The ElevenLabs warning is expected. Voice is optional.

Check that the API answers:

```bash
curl -s http://localhost:3001/health
```

```json
{"status":"ok"}
```

Send four sentences. The API refuses more than three before it calls a model,
so this works without a key:

```bash
curl -s -X POST http://localhost:3001/propose \
  -H 'Content-Type: application/json' \
  -d '{"text":"One is here. Two is here. Three is here. Four is here.","option":"grammar"}'
```

```json
{"code":"too_many_sentences","message":"Bring me the one to three sentences you're unsure about — I found 4.","sentenceCount":4}
```

Open http://localhost:3000, paste one to three sentences, and select a
transform: **Fix my grammar**, **Make it natural**, **Make it academic** or
**Make it clearer**.

## How-to guides

### Signing in

Sign-in is optional and off by default. Signed out, you can fix sentences,
open cards, bank words and hear pronunciations. Sign in to sync the word bank
between devices and to use [daily lessons](#daily-lessons).

Sign-in uses a magic link: you enter an address and click the emailed link.
There is no password. Sign-in needs Postgres for users, sessions and
unredeemed links.

1. Create the web app's env file:

   ```bash
   cp apps/web/.env.example apps/web/.env.local
   ```

2. Start a Postgres. Any Postgres works. For a disposable one:

   ```bash
   docker run -d --name auto-learn-pg -e POSTGRES_PASSWORD=devpass \
     -e POSTGRES_DB=auto_learn -p 55432:5432 postgres:17-alpine
   ```

3. Set these values in `apps/web/.env.local`:

   ```bash
   DATABASE_URL=postgres://postgres:devpass@127.0.0.1:55432/auto_learn
   AUTH_SECRET=<output of: openssl rand -base64 32>
   API_JWT_SECRET=<output of: openssl rand -base64 32>
   ```

4. Set the same `API_JWT_SECRET` value in `apps/api/.env`.

5. Create the tables:

   ```bash
   pnpm --filter web db:migrate
   ```

   The script prints `Schema applied.` It is idempotent: you can run it again.

6. Restart `pnpm dev` and `pnpm dev:api`, then select **Sign in**.

Leave `AUTH_RESEND_KEY` unset in development. The web app then prints the
sign-in link to the server console instead of sending an email. You do not
need a Resend account or a verified domain to test the flow. In production
(`NODE_ENV=production`) a missing `AUTH_RESEND_KEY` is an error: the link is
not sent and not printed.

A sign-in link expires after 15 minutes and works once. A session lasts 30
days.

### Daily lessons

`/learn` gives you a lesson of about five minutes. The lesson practises saying
what you mean clearly and in order. It has three steps:

1. **Review.** Fill in the missing word for up to three banked words that are
   due. A new word is first due one day after you bank it.
2. **New word.** Meet one new word on its card.
3. **Speak.** Answer a prompt out loud.

The app skips a step that has nothing in it: the review when no word is due,
the new word when the API suggests none. Feedback comes after you finish, not
while you speak. It tells you:

- whether your point came first,
- whether the answer had the shape the unit teaches,
- how long you spoke and which filler words it heard,
- whether you used the day's word.

You can try the same prompt once more.

Progress:

- Each lesson earns 10 XP, plus 5 if you used the day's word correctly, plus
  5 if you retried.
- One lesson a day keeps the streak. The streak counts days in Manila time
  (`Asia/Manila`).
- Five completed lessons in a unit unlock the next unit. There are seven
  units.
- A correct review moves the word up the review ladder: 1, 3, 7, 14, then 30
  days. A wrong answer sends it back to 1 day.

Lessons need an account, because the streak and the review schedule live in
Postgres. Set up [Signing in](#signing-in) first. Signed out, `/learn` asks you
to sign in. The rest of the app still works.

The installed app (the web app added to a home screen) opens on `/learn`.

**After you pull the daily-lessons change, run the migration again:**

```bash
pnpm --filter web db:migrate
```

It adds two review columns to `bank_entries` and the `lesson_completions`
table.

### Practise speaking

`/talk` is a speaking partner. The page opens in the **Just talk** room;
select **Change** to choose another room. Speak, and the partner replies.
The app reviews each of your turns under what you said, with the same gates as
the writing page. The partner does not correct you out loud.

- Your speech goes to `POST /dictate`. With `ELEVENLABS_API_KEY` set, the API
  transcribes with ElevenLabs. Without it, the API transcribes with OpenAI.
- The partner's reply is read aloud by `VOICE_STUDIO_URL` when you set it
  (any server with OpenAI's audio API). Without it, the browser's own voice
  reads it.

### Run without an OpenAI key

Set `OLLAMA_MODEL` in `apps/api/.env` to a model you pulled into
[Ollama](https://ollama.com):

```bash
OLLAMA_MODEL=qwen3:1.7b
# OLLAMA_BASE_URL=http://localhost:11434/v1   # the default
```

Every text call (proposals, cards, replies, lesson feedback) then goes to that
model instead of OpenAI. Transcription still needs `OPENAI_API_KEY` or
`ELEVENLABS_API_KEY`. Output quality depends on the model you choose.

### Lock the API on a public deploy

Set `REQUIRE_SIGN_IN=true` and `API_JWT_SECRET` on the API. The API then
refuses `/propose`, `/card`, `/speak`, `/dictate`, `/converse` and `/lesson`
without a token that the web app signed. The refusal is a 401 with
`"code":"sign_in_required"`.

Only the exact value `true` turns the lock on. Any other value (`TRUE`, `1`,
`yes`) leaves every route open. The API logs at boot whether the lock is on,
and warns when the value is set but is not `true`.

[docs/deploy.md](docs/deploy.md#free-for-one-person) shows a full free-tier
deploy with the lock on.

## Explanation

### The gate

Most of the design follows from the gate.

`POST /propose` asks a model for edits and stores them on the server. In the
response to the browser, a teachable suggestion has no `replacement` field.
The field is not hidden by a flag; it is absent. `POST /card` releases the
replacement, together with the definition, the synonyms and the nuance that
explain it.

So you cannot apply a change before you are taught it. There is no permission
check to forge and no "was this opened?" record to get wrong. The text is not
on the client until the card is.

Consequences:

- The API must keep state between `/propose` and `/card`. That state is a
  **session**. A session lives for one hour, in memory or in Redis. See
  [Limits](#limits).
- The API cannot run as stateless functions unless `REDIS_URL` is set.
- An e2e test (`apps/web/e2e/review.spec.ts`) checks the wire: no gated
  suggestion carries its replacement.

### Layout

| Path                | Contents                                                                                                   |
| ------------------- | ---------------------------------------------------------------------------------------------------------- |
| `apps/web`          | Next.js (App Router). The compose box, the review, the card, the word bank, `/learn`, `/talk`, sign-in.     |
| `apps/web/db`       | `schema.sql` (Auth.js tables, `bank_entries`, `lesson_completions`) and `migrate.mjs`, which applies it.    |
| `apps/api`          | Hono. The model calls, the dictionary, sessions, voice, telemetry. See [apps/api/README.md](apps/api/README.md). |
| `packages/shared`   | The wire contract and the pure logic both sides need: Zod schemas, span arithmetic, the word-level diff.   |
| `evals`             | Scores the model calls against a committed baseline. See [evals/README.md](evals/README.md).               |
| `scripts/deploy.sh` | An interactive walk through a deploy.                                                                      |
| `docs/deploy.md`    | Why the deploy has its shape.                                                                              |

The web app owns accounts. The API owns model calls. The API has no user
table and authenticates nobody by itself. When the web app calls the API for
a signed-in user, it signs a five-minute token with `API_JWT_SECRET`
(`GET /api/auth/api-token`). `apps/api/src/auth/caller.guard.ts` verifies it.
`GET /me` always needs a token. The model routes need one only when
[the lock](#lock-the-api-on-a-public-deploy) is on.

Pure logic lives in `packages/shared`, not in a component or a service. Offset
arithmetic and string matching corrupt output silently when they are wrong,
and that code is the most important code to pin with tests.

The model ids, prices and timeouts are in `apps/api/src/llm/config.ts`.
Proposals and conversation replies use `gpt-5.6-luna`; cards use
`gpt-5.6-terra`.

### Word bank sync

The word bank lives in the browser (IndexedDB). After sign-in, it syncs
through `POST /api/bank/sync` on the web app, not on the API.

The endpoint takes the browser's bank, merges it with the account's bank, and
returns the merged bank. One endpoint covers three cases: the first claim of a
bank, a new device, and two devices that both changed. The endpoint is
idempotent and never deletes. A word missing from a request is a word that
device never had, not a word someone removed.

**Sentences do not sync.** `sourceSentence` is the writer's own draft. It
stays in the browser that recorded it; the database has no column for it. On
another device, the drill uses the word's definition instead and labels it.
The account page says this.

### Limits

| Limit                                    | Value                                     | Source                                      |
| ---------------------------------------- | ----------------------------------------- | ------------------------------------------- |
| Sentences per proposal                   | 3; more is refused with `too_many_sentences`, never truncated | `packages/shared/src/transform.ts` |
| JSON request body                        | 100 KB (all routes except `/dictate`)     | `apps/api/src/create-app.ts`                |
| Dictation recording                      | 60 s, 3 MB                                | `packages/shared/src/dictate.ts`            |
| Lesson answer recording                  | 180 s                                     | `packages/shared/src/lesson.ts`             |
| Session (proposal held for its cards)    | 1 hour; in memory, at most 5,000 sessions | `apps/api/src/session/session.store.ts`     |
| API token from the web app               | 5 minutes                                 | `packages/shared/src/identity.ts`           |
| Sign-in link                             | 15 minutes, single use                    | `apps/web/auth.ts`                          |
| Sign-in session                          | 30 days                                   | `apps/web/auth.ts`                          |
| Words per bank sync request              | 1,600                                     | `packages/shared/src/sync.ts`               |
| Rate limits                              | Per IP, per minute; see [API routes](#api-routes) | `apps/api/src/common/rate-limit.ts` |

Known limits of the current design:

- Without `REDIS_URL`, sessions live in memory. Run exactly one API instance.
  A restart drops every session; an open gate then answers
  `That session has expired.`
- Rate-limit counters and telemetry counters are per process. With more than
  one instance, limits apply per instance and counters under-report.
  Counters reset when the process restarts.
- Rate limits use the last `X-Forwarded-For` address. They stop one script,
  not a distributed caller.
- `GET /telemetry` has no authentication. It holds no user data.
- `NEXT_PUBLIC_API_URL` is inlined at build time. To point the web app at a
  different API, rebuild it.
- `WEB_ORIGIN` allows exactly one origin. Vercel preview deployments are
  refused by the production API's CORS check.

## Reference

### Environment variables

`pnpm test` fails when code reads an environment variable that these tables
do not list (`evals/src/readme-reference.test.ts`).

**API** (`apps/api/.env`, template `apps/api/.env.example`):

| Variable              | Default                     | Effect                                                                                                                                     |
| --------------------- | --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------ |
| `OPENAI_API_KEY`      | unset                       | Required unless `OLLAMA_MODEL` is set. Without it, `/propose` and cards return 502. Also used for transcription when `ELEVENLABS_API_KEY` is unset. |
| `OLLAMA_MODEL`        | unset                       | Sends every text call to this Ollama model instead of OpenAI.                                                                              |
| `OLLAMA_BASE_URL`     | `http://localhost:11434/v1` | Ollama's OpenAI-compatible endpoint.                                                                                                       |
| `ELEVENLABS_API_KEY`  | unset                       | Transcribes dictation with ElevenLabs (`scribe_v2`). Needed with `ELEVENLABS_VOICE_ID` for synthesised pronunciation.                      |
| `ELEVENLABS_VOICE_ID` | unset                       | The voice id for synthesised pronunciation. Take it from My Voices in the ElevenLabs dashboard. Without it, synthesised pronunciation returns 502. |
| `VOICE_STUDIO_URL`    | unset                       | A local server with OpenAI's audio API that reads the `/talk` partner's replies, e.g. `http://localhost:3900/v1`. Unset, the browser reads them. |
| `PORT`                | `3001`                      | The port `src/main.ts` listens on.                                                                                                         |
| `WEB_ORIGIN`          | `http://localhost:3000`     | The single origin CORS allows. Scheme and host, no trailing slash.                                                                         |
| `API_JWT_SECRET`      | unset                       | Verifies tokens the web app signs. Must equal the web app's value. Without it, `GET /me` returns 401, and so does every locked route.      |
| `REQUIRE_SIGN_IN`     | unset (lock off)            | `true` (exactly) puts the model routes behind sign-in. See [Lock the API](#lock-the-api-on-a-public-deploy).                               |
| `REDIS_URL`           | unset (sessions in memory)  | Stores sessions in Redis, so more than one instance can serve them.                                                                        |
| `NODE_VERSION`        | not read by the code        | Set to `22` on Render, by `render.yaml`.                                                                                                   |

**Web app** (`apps/web/.env.local`, template `apps/web/.env.example`):

| Variable              | Default                              | Effect                                                                                                      |
| --------------------- | ------------------------------------ | ----------------------------------------------------------------------------------------------------------- |
| `NEXT_PUBLIC_API_URL` | `http://localhost:3001`              | The API's URL. Inlined at build time.                                                                       |
| `AUTH_SECRET`         | unset                                | Signs the session cookie (read by Auth.js). Changing it signs everyone out. Needed for sign-in.             |
| `DATABASE_URL`        | unset                                | Postgres for users, sessions, sign-in links, the synced bank and lessons. Also read by `db:migrate`.         |
| `AUTH_RESEND_KEY`     | unset                                | Resend API key for sign-in emails. Unset in development, the link is printed to the console.                |
| `AUTH_EMAIL_FROM`     | `auto-learn <onboarding@resend.dev>` | Sender of sign-in emails. Must be at a domain verified in Resend, or the shared Resend address.             |
| `API_JWT_SECRET`      | unset                                | Signs the five-minute API tokens. Must equal the API's value.                                               |
| `AUTH_TRUST_HOST`     | unset                                | Set to `true` behind a proxy that terminates TLS (read by Auth.js).                                         |

**Tests and evals** (set in the shell):

| Variable            | Default                         | Effect                                                                                           |
| ------------------- | ------------------------------- | ------------------------------------------------------------------------------------------------ |
| `E2E_API_PORT`      | `3001`                          | API port for Playwright (`apps/web/playwright.config.ts`).                                       |
| `E2E_WEB_PORT`      | `3000`                          | Web port for Playwright.                                                                         |
| `EVAL_JUDGE_MODEL`  | the card model (`gpt-5.6-terra`) | Model that judges eval output.                                                                  |
| `EVAL_JUDGE_EFFORT` | `medium`                        | Reasoning effort for the judge.                                                                  |
| `NO_COLOR`          | unset                           | Turns off colour in eval reports.                                                                |

Evals and the e2e tests also read `OPENAI_API_KEY`. Evals load it from
`apps/api/.env` when the shell does not set it. e2e tests that need real model
output skip without it.

**Deploy only:** `API_URL` is a GitHub Actions repository **variable** (not a
secret) for `.github/workflows/telemetry.yml`. See
[docs/deploy.md](docs/deploy.md#4-telemetry).

### Scripts

Root `package.json`:

| Command          | What it does                                                                         |
| ---------------- | ------------------------------------------------------------------------------------ |
| `pnpm dev`       | Builds `packages/shared`, then runs `shared` in watch mode and `next dev` for the web app. It does not start the API. |
| `pnpm dev:web`   | `next dev` for the web app only.                                                     |
| `pnpm dev:api`   | The API with `tsx watch`, reading `apps/api/.env`.                                   |
| `pnpm build`     | `build` in every workspace.                                                          |
| `pnpm test`      | `test` in every workspace (jest and vitest).                                         |
| `pnpm typecheck` | `typecheck` in every workspace.                                                      |
| `pnpm eval`      | Builds `packages/shared`, then runs the evals. Calls real models.                    |

Per workspace:

| Command                                          | What it does                                                    |
| ------------------------------------------------ | --------------------------------------------------------------- |
| `pnpm -r --if-present lint`                      | ESLint, as CI runs it.                                          |
| `pnpm --filter web db:migrate`                   | Applies `apps/web/db/schema.sql`. Idempotent.                   |
| `pnpm --filter web test:e2e`                     | Playwright. Needs a built API (`pnpm --filter api build`).      |
| `pnpm --filter api start:prod`                   | `node dist/main` with `apps/api/.env`, after `pnpm --filter api build`. |
| `pnpm --filter @auto-learn/evals latency`        | Times `/talk` turns against a running API.                      |
| `pnpm --filter @auto-learn/evals record-dictionary` | Records dictionary entries for eval cases.                   |
| `pnpm --filter @auto-learn/evals validate-judge` | Checks the eval judge against human labels.                     |

### Ports

| Port    | Service                          | Change with                                     |
| ------- | -------------------------------- | ----------------------------------------------- |
| `3000`  | Web app (`next dev`, `next start`) | `PORT` for Next.js; then set the API's `WEB_ORIGIN` to match |
| `3001`  | API                              | `PORT` in `apps/api/.env`; then rebuild the web app with `NEXT_PUBLIC_API_URL` |
| `55432` | Example Postgres container in [Signing in](#signing-in) | The `docker run -p` flag and `DATABASE_URL` |

### API routes

Defined in `apps/api/src/create-app.ts`. "Lock" means the route needs a signed
token when `REQUIRE_SIGN_IN=true`. Rate limits are per IP, per minute.

| Method and path           | Purpose                                                | Lock | Rate limit |
| ------------------------- | ------------------------------------------------------ | ---- | ---------- |
| `GET /health`             | Liveness: `{"status":"ok"}`                            | no   | none       |
| `GET /telemetry`          | Counter snapshot since process start                   | no   | 120        |
| `POST /telemetry`         | Records a client-side event                            | no   | 120        |
| `GET /me`                 | The caller's id from the token (always needs a token)  | —    | 120        |
| `POST /propose`           | Proposes edits; withholds gated replacements           | yes  | 10 (shared with `/propose/stream`) |
| `POST /propose/stream`    | The same, as NDJSON                                    | yes  | 10         |
| `POST /card`              | Opens a gate: the card and its replacement             | yes  | 60 (shared with `/card/stream`) |
| `POST /card/stream`       | The same, as NDJSON                                    | yes  | 60         |
| `GET /speak/:word`        | Pronunciation audio for a word; cached for one day     | yes  | 60 (shared with `POST /speak`) |
| `POST /speak`             | Speaks a `/talk` reply through `VOICE_STUDIO_URL`      | yes  | 60         |
| `POST /dictate`           | Transcribes a multipart `audio` recording              | yes  | 10         |
| `POST /converse`          | A `/talk` reply plus a review of the turn              | yes  | 10         |
| `POST /converse/word`     | A word to practise in this conversation                | yes  | 5          |
| `POST /lesson/word`       | A new word for a lesson unit                           | yes  | 5          |
| `POST /lesson/feedback`   | Feedback on a spoken lesson answer                     | yes  | 10         |

A refused request returns `{"code": ..., "message": ...}`. A rate-limited
request returns 429 with `"code":"rate_limited"` and a `Retry-After` header.

### Web routes

| Path                         | What it is                                                 |
| ---------------------------- | ---------------------------------------------------------- |
| `/`                          | The writing page: compose, review, cards, word bank.       |
| `/learn`                     | [Daily lessons](#daily-lessons). Needs sign-in.            |
| `/talk`                      | [Speaking partner](#practise-speaking).                    |
| `/account`                   | Account and sync status. Needs sign-in.                    |
| `/signin`, `/signin/sent`    | Magic-link sign-in.                                        |
| `/api/auth/[...nextauth]`    | Auth.js handlers.                                          |
| `GET /api/auth/api-token`    | Signs a five-minute token for the API.                     |
| `POST /api/bank/sync`        | [Word bank sync](#word-bank-sync).                         |
| `GET /api/lesson/progress`   | XP, streak, unlocked units, due words.                     |
| `POST /api/lesson/review`    | Records a review answer.                                   |
| `POST /api/lesson/complete`  | Records a completed lesson.                                |

### File paths

| Path                               | Contents                                                      |
| ---------------------------------- | ------------------------------------------------------------- |
| `apps/api/.env`                    | API settings. Git ignores it.                                 |
| `apps/web/.env.local`              | Web app settings. Git ignores it.                             |
| `apps/web/db/schema.sql`           | The full database schema. Idempotent.                         |
| `apps/api/src/llm/config.ts`       | Model ids, prices, output caps, timeouts.                     |
| `apps/api/src/llm/prompts.ts`      | System prompts for every model call.                          |
| `apps/api/src/common/rate-limit.ts`| Rate limits.                                                  |
| `packages/shared/src/telemetry.ts` | Telemetry counter names.                                      |
| `evals/results/baseline.json`      | The committed eval baseline.                                  |
| `evals/results/runs/`              | Individual eval runs. Git ignores them.                       |
| `render.yaml`                      | Render blueprint for the API and its Redis.                   |
| `apps/web/vercel.json`             | Vercel build settings for the web app.                        |
| `.claude/skills/testing/SKILL.md`  | Which test runner owns which file.                            |

## Project

### Development

- [apps/api/README.md](apps/api/README.md): API modules and test split.
- [apps/web/README.md](apps/web/README.md): where the main web app code is.
- `apps/web/AGENTS.md`: the installed Next.js version differs from older
  Next.js. Read `node_modules/next/dist/docs/` before you change web code.
- `.claude/skills/testing/SKILL.md`: where to put a new test.

CI (`.github/workflows/ci.yml`) runs on every pull request to `main`: build
`packages/shared`, `pnpm typecheck`, `pnpm test`, `pnpm -r --if-present lint`,
`pnpm build`.

### Tests

```bash
pnpm test        # every runner
pnpm typecheck   # a separate gate: ts-jest does not run full type diagnostics
```

There are three runners. The **filename** selects the runner, not the
package. A file with the wrong name either fails to load or is not checked.

| Pattern                        | Runner                       |
| ------------------------------ | ---------------------------- |
| `apps/api/**/*.spec.ts`        | jest                         |
| `apps/api/**/*.test.ts`        | vitest                       |
| `packages/shared/**/*.test.ts` | vitest                       |
| `evals/src/**/*.test.ts`       | vitest                       |
| `apps/web/**/*.test.tsx`       | jest + React Testing Library |
| `apps/web/e2e/*.spec.ts`       | Playwright                   |

The split exists because `ai` and `@ai-sdk/openai` are ESM-only, and jest's
CommonJS runtime cannot load them. See `.claude/skills/testing/SKILL.md`.

CI does not run Playwright. Run it locally:

```bash
pnpm --filter api build
pnpm --filter web build
pnpm --filter web test:e2e
```

### Evals

The unit tests mock the model, so they cannot tell you whether a model call is
good. The evals can.

```bash
pnpm eval                  # both suites, against the committed baseline
pnpm eval card --no-judge  # one suite, deterministic scorers only
```

The evals run real cases through the real prompts and real models. They score
the output against `evals/results/baseline.json` and exit non-zero when a pass
rate drops by more than 0.05. Each run costs money. See
[evals/README.md](evals/README.md).

### Deploying

```bash
./scripts/deploy.sh
```

The script has ten stages. For each stage it opens the right page, says what
to click, saves the keys and URLs you paste, and checks that `/health` and
CORS answer before it continues. The API goes to Render (`render.yaml`); the
web app goes to Vercel.

The order matters. `NEXT_PUBLIC_API_URL` is inlined at build time, so the API
must exist before the web app builds. `WEB_ORIGIN` needs the web app's URL, so
you set it last.

`render.yaml` provisions Redis and sets `REDIS_URL`. Without `REDIS_URL`,
sessions live in memory and the deploy is limited to one instance.

[docs/deploy.md](docs/deploy.md) explains each step, the costs, and a
free-tier setup for one person.

### Documentation

- `README.md` (this file) is the main documentation.
- [`llms.txt`](llms.txt) indexes the docs for AI agents.
- `evals/src/readme-reference.test.ts` runs with `pnpm test`. It fails when:
  - code reads an environment variable that
    [Environment variables](#environment-variables) does not list, or
  - a variable in `apps/*/.env.example` or `render.yaml` is not listed, or
  - a link or `#anchor` into this repository does not resolve, in
    `README.md`, `llms.txt`, `docs/deploy.md`, `evals/README.md` or
    `apps/*/README.md`.

When you add an environment variable, a route, a script or a limit, update
the matching [Reference](#reference) table in the same change.

### License

The repository has no license file. `apps/api/package.json` declares
`"license": "UNLICENSED"`. Third-party notices (WordNet) are in
[NOTICE](NOTICE).
