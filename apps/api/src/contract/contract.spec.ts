// `ai`, `@ai-sdk/openai` and `@ai-sdk/elevenlabs` are ESM-only; jest's CJS
// runtime cannot load them.
jest.mock('ai', () => ({
  generateObject: jest.fn(),
  generateText: jest.fn(),
  streamObject: jest.fn(),
  generateSpeech: jest.fn(),
  transcribe: jest.fn(),
}));
jest.mock('@ai-sdk/openai', () => ({
  openai: Object.assign(jest.fn(), { transcription: jest.fn() }),
  createOpenAI: jest.fn(() => ({ speech: jest.fn(), chat: jest.fn() })),
}));
jest.mock('@ai-sdk/elevenlabs', () => ({
  elevenLabs: { speech: jest.fn(), transcription: jest.fn() },
}));

import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import type { Server } from 'node:http';
import { dirname, resolve } from 'node:path';
import { createAdaptorServer } from '@hono/node-server';
import { sign } from 'jsonwebtoken';
import request from 'supertest';
import * as ai from 'ai';
import { resetRateLimits } from '../common/rate-limit';
import { createApp } from '../create-app';
import {
  CASES,
  type CaseSpec,
  type ModelStubs,
  type RequestSpec,
} from './cases';

/**
 * Plays every case in `cases.ts` against the real app and holds the answers
 * to `contract/fixtures.json`.
 *
 * The fixture file is what `apps/api-go` is tested against, so this spec is
 * what keeps it true: a change to the API that changes an answer fails here
 * until the file is re-recorded, and the re-recorded file then fails the Go
 * tests until the port follows.
 *
 *   UPDATE_CONTRACT=1 pnpm --filter api test:jest contract
 */
const FIXTURES = resolve(__dirname, '../../../../contract/fixtures.json');

/** The only response headers that are part of the contract. */
const HEADERS = [
  'content-type',
  'cache-control',
  'retry-after',
  'x-accel-buffering',
  'access-control-allow-origin',
  'access-control-allow-methods',
  'access-control-allow-headers',
  'vary',
];

/** Every variable any case sets, cleared between cases. */
const ENV = [
  'WEB_ORIGIN',
  'API_JWT_SECRET',
  'REQUIRE_SIGN_IN',
  'ELEVENLABS_API_KEY',
  'ELEVENLABS_VOICE_ID',
  'VOICE_STUDIO_URL',
  'OLLAMA_MODEL',
  'REDIS_URL',
];

interface Recorded {
  status: number;
  headers: Record<string, string>;
  /** Exactly one of these, by content type. */
  json?: unknown;
  lines?: unknown[];
  text?: string;
}

const UUID =
  /[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}/g;
const TIMESTAMP = /\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z/g;

/** What differs from run to run, replaced with what it is. */
const normalise = (text: string) =>
  text.replace(UUID, '<uuid>').replace(TIMESTAMP, '<timestamp>');

type Queue = Array<Record<string, unknown>>;

/** Points the mocked SDK at one case's queues. Returns the calls nothing answered. */
function stubModel(stubs: ModelStubs = {}): string[] {
  const unanswered: string[] = [];

  const take = (name: keyof ModelStubs) => {
    const next = ((stubs[name] ?? []) as Queue).shift();
    if (!next) {
      unanswered.push(name);
      throw new Error(`contract: no stub left for ${name}`);
    }
    if ('error' in next) throw new Error(String(next.error));
    return next;
  };

  const mock = (name: keyof ModelStubs) =>
    (ai as unknown as Record<string, jest.Mock>)[name];

  for (const name of [
    'generateObject',
    'generateText',
    'generateSpeech',
    'transcribe',
  ] as const) {
    mock(name).mockReset();
    // `async`, so a stubbed failure is a rejection as the SDK's would be.
    // eslint-disable-next-line @typescript-eslint/require-await
    mock(name).mockImplementation(async () => take(name));
  }

  mock('streamObject').mockReset();
  mock('streamObject').mockImplementation(() => {
    // A failure surfaces when the stream is read, as it does off a socket.
    let stub: Record<string, unknown> | undefined;
    let failure: Error | undefined;
    try {
      stub = take('streamObject');
    } catch (error) {
      failure = error as Error;
    }
    const settled = <T>(value: T) => {
      const promise = failure
        ? Promise.reject<T>(failure)
        : Promise.resolve(value);
      promise.catch(() => undefined);
      return promise;
    };
    return {
      partialObjectStream: (async function* () {
        await Promise.resolve();
        if (failure) throw failure;
        yield* stub?.partials as unknown[];
      })(),
      object: settled(stub?.object),
      usage: settled(stub?.usage),
    };
  });

  return unanswered;
}

/** Fills `$N.path.to.value` strings in from what step N answered. */
function resolveRefs(value: unknown, answers: unknown[]): unknown {
  if (typeof value === 'string' && /^\$\d+\./.test(value)) {
    const [step, ...path] = value.slice(1).split('.');
    let found: unknown = answers[Number(step)];
    for (const key of path) {
      found = (found as Record<string, unknown> | undefined)?.[key];
    }
    if (found === undefined) throw new Error(`contract: ${value} is not there`);
    return found;
  }
  if (Array.isArray(value)) return value.map((v) => resolveRefs(v, answers));
  if (value && typeof value === 'object') {
    return Object.fromEntries(
      Object.entries(value).map(([k, v]) => [k, resolveRefs(v, answers)]),
    );
  }
  return value;
}

function send(server: Server, spec: RequestSpec, answers: unknown[]) {
  const method = spec.method.toLowerCase() as 'get' | 'post' | 'options';
  let call = request(server)[method](spec.path);

  for (const [name, value] of Object.entries(spec.headers ?? {})) {
    call = call.set(name, value);
  }
  if (spec.bearer) {
    const { secret, subject, issuer, audience, expiresInSeconds } = spec.bearer;
    const token = sign({}, secret, {
      algorithm: 'HS256',
      ...(subject ? { subject } : {}),
      ...(issuer ? { issuer } : {}),
      ...(audience ? { audience } : {}),
      expiresIn: expiresInSeconds ?? 300,
    });
    call = call.set('Authorization', `Bearer ${token}`);
  }

  if (spec.json !== undefined) {
    call = call.send(resolveRefs(spec.json, answers) as object);
  }
  if (spec.filler !== undefined) {
    call = call.send({ filler: 'a'.repeat(spec.filler) });
  }
  if (spec.raw) {
    call = call.set('Content-Type', spec.raw.contentType).send(spec.raw.body);
  }
  if (spec.multipart) {
    const part = spec.multipart;
    call =
      'value' in part
        ? call.field(part.field, part.value)
        : call.attach(part.field, Buffer.alloc(part.bytes), {
            filename: part.filename,
            contentType: part.contentType,
          });
  }

  // The bytes as sent: a parsed body would hide a key the schema drops.
  return call.buffer(true).parse((response, done) => {
    const chunks: Buffer[] = [];
    response.on('data', (chunk: Buffer) => chunks.push(chunk));
    response.on('end', () =>
      done(null, Buffer.concat(chunks).toString('utf8')),
    );
  });
}

async function play(spec: CaseSpec) {
  for (const name of ENV) delete process.env[name];
  Object.assign(process.env, spec.env ?? {});
  resetRateLimits();
  // Cloned: the queues are consumed, and the spec is what gets written out.
  const unanswered = stubModel(
    JSON.parse(JSON.stringify(spec.model ?? {})) as ModelStubs,
  );

  // The only thing the app fetches for itself is a pronunciation; the model
  // SDKs are mocked whole.
  const realFetch = global.fetch;
  // eslint-disable-next-line @typescript-eslint/require-await
  global.fetch = async () => {
    if (spec.pronunciation === undefined) throw new TypeError('fetch failed');
    return Response.json(spec.pronunciation);
  };

  const server = createAdaptorServer({ fetch: createApp().fetch }) as Server;
  await new Promise<void>((done) => server.listen(0, done));

  try {
    const steps = [];
    // As answered, before normalising: this is where a later step finds ids.
    const answers: unknown[] = [];
    for (const step of spec.steps) {
      let recorded: Recorded | undefined;

      for (let i = 0; i < (step.repeat ?? 1); i++) {
        const response = await send(server, step.request, answers);
        const text = normalise(response.body as string);
        const type = String(response.headers['content-type'] ?? '');
        if (i === 0) {
          answers.push(
            type.includes('application/json')
              ? (JSON.parse(response.body as string) as unknown)
              : undefined,
          );
        }

        const headers: Record<string, string> = {};
        for (const name of HEADERS) {
          const value = response.headers[name] as string | undefined;
          if (value !== undefined) headers[name] = value;
        }

        const answer: Recorded = { status: response.status, headers };
        if (type.includes('application/json')) {
          answer.json = JSON.parse(text) as unknown;
        } else if (type.includes('application/x-ndjson')) {
          answer.lines = text
            .trim()
            .split('\n')
            .map((line) => JSON.parse(line) as unknown);
        } else {
          answer.text = text;
        }

        if (recorded) expect(answer).toEqual(recorded);
        recorded = answer;
      }

      steps.push({ ...step, response: recorded });
    }

    expect(unanswered).toEqual([]);
    return { ...spec, steps };
  } finally {
    await new Promise((done) => server.close(done));
    global.fetch = realFetch;
    for (const name of ENV) delete process.env[name];
  }
}

describe('HTTP contract', () => {
  const recorded: unknown[] = [];

  // Logged failures are part of several cases and would bury a real one.
  beforeAll(() => {
    for (const level of ['log', 'warn', 'error'] as const) {
      jest.spyOn(console, level).mockImplementation(() => undefined);
    }
  });
  afterAll(() => jest.restoreAllMocks());

  it('names every case once', () => {
    const names = CASES.map((c) => c.name);
    expect(new Set(names).size).toBe(names.length);
  });

  it.each(CASES.map((c) => [c.name, c] as const))('%s', async (_, spec) => {
    const played = await play(spec);
    recorded.push(played);

    if (process.env.UPDATE_CONTRACT) return;
    const fixtures = existsSync(FIXTURES)
      ? (JSON.parse(readFileSync(FIXTURES, 'utf8')) as { cases: CaseSpec[] })
      : { cases: [] };
    // Round-tripped, so `undefined` keys compare as the file stores them.
    expect(JSON.parse(JSON.stringify(played))).toEqual(
      fixtures.cases.find((c) => c.name === spec.name),
    );
  });

  it('has no fixture without a case', () => {
    if (process.env.UPDATE_CONTRACT) {
      mkdirSync(dirname(FIXTURES), { recursive: true });
      writeFileSync(
        FIXTURES,
        `${JSON.stringify({ cases: recorded }, null, 2)}\n`,
      );
      return;
    }
    const fixtures = JSON.parse(readFileSync(FIXTURES, 'utf8')) as {
      cases: CaseSpec[];
    };
    expect(fixtures.cases.map((c) => c.name)).toEqual(CASES.map((c) => c.name));
  });
});
