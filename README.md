# auto-learn

**Fix your sentence, and learn the word that fixed it.**

auto-learn is a writing tool for university students who write academic English as a second language. You paste one to three sentences and choose what to do with them. You get them back corrected.

![The auto-learn Write page: a box for one to three sentences, four modes (grammar, natural, academic, clearer) and sample sentences](docs/screenshots/write-home.png)

Mechanical slips, such as a misspelling or a space before a comma, are fixed silently and shown in the diff. Anything with something to teach is held behind a gate. You see that a better word exists, but not what it is. Open the gate to read a card about that word. The word then goes to your bank.

**Try it** by [running it locally](#quickstart). You need Node.js 20.3 or newer, pnpm, and an `OPENAI_API_KEY`. That checkout is how you try the app. Hosted pages correct a sentence only after the API in [Deploying](#deploying) is up and the web app is rebuilt against its URL.

## The gate

Worth understanding before reading any of the code, because most of the design
follows from it.

`/propose` asks a model for edits and stores them server-side. The response it
sends the browser has no `replacement` field on a teachable suggestion — not a
flag saying "do not show this", the field is simply absent. `/card` is what
releases it, and it releases it alongside the definition, the synonyms and the
nuance that justify it.

So you cannot apply a change you have not been taught. There is no permission
check to forge and no "was this opened?" bookkeeping to get wrong: the text
does not exist on the client until the teaching does.

## Quickstart

You need Node.js 20.3 or newer, and pnpm.

```bash
git clone https://github.com/dyeyyyccc/auto-learn.git
cd auto-learn
pnpm install
cp apps/api/.env.example apps/api/.env   # add OPENAI_API_KEY
pnpm dev                                 # the web app
pnpm dev:api                             # the API, in a second terminal
```

The web app is on http://localhost:3000. The API is on http://localhost:3001.

`pnpm dev` starts the web app only. Run `pnpm dev:api` in a second terminal to start the API. Without the API, the web app shows "Can't reach the server."

`OPENAI_API_KEY` is the only key you need. Without `ELEVENLABS_API_KEY`, dictation falls back to transcribing with OpenAI. Without it and `ELEVENLABS_VOICE_ID`, spoken pronunciation of words the dictionary has no recording for refuses. Everything else works. The API says at boot which keys are missing. Word senses come from WordNet on local disk, so the part that cards are grounded in needs no network and no key.

## Usage

1. Open the **Write** page.
2. Paste one to three sentences, or pick a sample sentence.
3. Choose a mode: **Fix my grammar**, **Make it natural**, **Make it academic**, or **Make it clearer**.
4. Read the diff. Open a held suggestion to see its card. The word goes to your bank.
5. Open **Learn** for a daily lesson. It needs an account. See [Daily lessons](#daily-lessons).
6. Open **Talk** to say your answers out loud to a speaking partner.

## Signing in

Optional, and off unless you configure it. Fixing sentences, opening cards,
banking words and hearing pronunciations all work signed out — an account
exists so that a word bank can later belong to a person rather than to a
browser.

Sign-in is a magic link: an address, an emailed link, no password. It needs a
Postgres for the users, sessions and unredeemed links.

```bash
cp apps/web/.env.example apps/web/.env.local

# Any Postgres will do. A throwaway one:
docker run -d --name auto-learn-pg -e POSTGRES_PASSWORD=devpass \
  -e POSTGRES_DB=auto_learn -p 55432:5432 postgres:17-alpine

# In apps/web/.env.local:
#   DATABASE_URL=postgres://postgres:devpass@127.0.0.1:55432/auto_learn
#   AUTH_SECRET=$(openssl rand -base64 32)
#   API_JWT_SECRET=$(openssl rand -base64 32)   # same value in apps/api/.env

pnpm --filter web db:migrate
```

Leave `AUTH_RESEND_KEY` unset and the sign-in link is **printed to the server
console** instead of emailed, which is enough to click through the whole flow
without a Resend account or a verified sending domain.

Once signed in, the word bank syncs. `POST /api/bank/sync` takes what a browser
has, merges it with what the account holds, and returns the reconciled bank —
which makes one endpoint cover claiming a bank for the first time, picking it up
on a new device, and settling two devices that both moved. It is idempotent, and
it never deletes: a word missing from a request is a word that device never had,
not one somebody removed.

**Sentences do not sync.** `sourceSentence` is the writer's own draft text and
stays in the browser that recorded it; there is no column for it. A word met on
another device is drilled against its definition instead, labelled as such, and
the account page says so before anyone has to work it out.

The API authenticates nobody by itself and holds no user table. When the web app
needs to make a request as somebody, it mints a five-minute token signed with
`API_JWT_SECRET`, and `apps/api/src/auth/caller.guard.ts` verifies it. Only
`GET /me` asks for one today; every other route is open on purpose, because the
front door of this product does not need an account.

## Daily lessons

`/learn` hands you a short lesson, about five minutes, aimed at saying what you
mean clearly and in order. It has three steps: fill in the missing word for up
to three of your banked words that are due, meet one new word on its card, then
answer a prompt out loud. A step with nothing in it is skipped: the review when
no word is due (a word you have just banked is first due a day later), the new
word when none is suggested. Feedback on the answer comes after you finish, never while you speak:
whether the point came first, whether the unit's shape was there, how long you
spoke and which filler words were heard, and whether you used the day's word.
You may try the same prompt once more. The installed app opens here.

Take as many a day as you like. Each one earns XP, one a day keeps the streak
(counted in Manila days), and five in a unit unlock the next of seven.

It needs an account, so the Postgres from [Signing in](#signing-in): the streak
and the review schedule are saved there, which is what lets a phone and a laptop
agree. Signed out, `/learn` asks you to sign in and the rest of the app works as
before. **Re-run `apps/web/db/schema.sql` after pulling this change**
(`pnpm --filter web db:migrate`): it adds two review columns to `bank_entries`
and a `lesson_completions` table, and is safe to run again.

## Layout

|                     |                                                                                                          |
| ------------------- | -------------------------------------------------------------------------------------------------------- |
| `apps/web`          | Next.js. The compose box, the review, the card, the bank, sign-in.                                       |
| `apps/api`          | Hono.   The two model calls, the dictionary, sessions, telemetry.                                        |
| `apps/web/db`       | The four tables Auth.js needs, and the script that applies them.                                        |
| `packages/shared`   | The wire contract and the pure logic both sides need. Zod schemas, span arithmetic, the word-level diff. |
| `evals`             | Scores the model calls against a committed baseline.                                                     |
| `scripts/deploy.sh` | Walks a deploy, step by step.                                                                            |
| `docs/deploy.md`    | Why the deploy is shaped the way it is.                                                                  |

Pure logic lives in `packages/shared` rather than in a component or a service,
because offset arithmetic and string matching corrupt output silently when they
are wrong, and that is the code most worth pinning with tests.

## Tests

```bash
pnpm test        # every runner
pnpm typecheck   # a separate gate: ts-jest does not run full diagnostics
```

Three runners, split by **filename** rather than by package — put a file in the
wrong one and it either fails to load or quietly stops being checked. The split
exists because `ai` and `@ai-sdk/openai` are ESM-only and jest's CommonJS
runtime cannot load them at all. See `.claude/skills/testing`.

## Evals

Nothing in the test suite says whether either model call is any _good_ — jest
and vitest mock the model out, which is right for testing wiring and useless for
testing output.

```bash
pnpm eval                # both suites, against the committed baseline
pnpm eval card --no-judge
```

Real cases, real prompts, real models, scored against `evals/results/baseline.json`,
exiting non-zero when a pass rate drops. It has caught two changes that looked
like improvements and were not. See `evals/README.md`.

## Deploying

```bash
./scripts/deploy.sh
```

Nine stages: it opens each page, says what to click, captures the keys and URLs
as they appear, and checks that health and CORS actually answer before moving
on. The order matters more than it looks — `NEXT_PUBLIC_API_URL` is inlined at
build time, so the API has to exist before the web app builds, and `WEB_ORIGIN`
cannot be set until the web app has a URL. A Vercel build that omits
`NEXT_PUBLIC_API_URL` still succeeds. The browser then calls
`http://localhost:3001`, and the page says it cannot reach the server. Set the
variable to the API origin with no trailing slash, then rebuild. Editing it
afterwards does not change a bundle that already shipped.

Sessions live in memory unless `REDIS_URL` is set, which is correct for a
checkout and caps the deploy at one instance. `render.yaml` provisions the
Redis and wires it.

## License

MIT. See [LICENSE](LICENSE). WordNet is covered by its own notice in [NOTICE](NOTICE).
