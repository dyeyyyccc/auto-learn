import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { ZodType } from 'zod';
import {
  generateObject,
  generateSpeech,
  generateText,
  streamObject,
  transcribe,
} from 'ai';
import {
  ModelCard,
  ModelLessonVerdict,
  ModelProposal,
  SCENARIO_CONTEXT,
  Scenario,
  TRANSFORM_INSTRUCTIONS,
  TransformOption,
  UNITS,
} from '@auto-learn/shared';
import * as models from '../llm/models';
import * as prompts from '../llm/prompts';
import { CASES, type Call, type ModelCase, type Reply } from './model-cases';

/**
 * Records what each model call puts on the wire, and what the SDK makes of the
 * provider's answer, and holds both to `contract/model.json`.
 *
 * A vitest file because it needs the real SDK, which jest cannot load. Only
 * `fetch` is replaced. The Go port has no SDK: it writes these requests and
 * reads these answers itself, and that file is what its client is tested
 * against. Re-record after an intended change:
 *
 *   UPDATE_CONTRACT=1 pnpm --filter api test:vitest model
 */
const FIXTURES = resolve(__dirname, '../../../../contract/model.json');

/** How each kind of call is configured, as the services configure it. */
const OBJECT_CALLS: Record<
  'propose' | 'card' | 'lessonFeedback',
  {
    model: typeof models.proposeModel;
    schema: ZodType;
    providerOptions:
      | typeof models.proposeProviderOptions
      | typeof models.cardProviderOptions
      | typeof models.lessonFeedbackProviderOptions;
    maxOutputTokens: number;
    maxRetries: number;
  }
> = {
  propose: {
    model: models.proposeModel,
    schema: ModelProposal,
    providerOptions: models.proposeProviderOptions,
    maxOutputTokens: models.PROPOSE_MAX_OUTPUT_TOKENS,
    maxRetries: models.MODEL_MAX_RETRIES,
  },
  card: {
    model: models.cardModel,
    schema: ModelCard,
    providerOptions: models.cardProviderOptions,
    maxOutputTokens: models.CARD_MAX_OUTPUT_TOKENS,
    maxRetries: models.MODEL_MAX_RETRIES,
  },
  lessonFeedback: {
    model: models.converseModel,
    schema: ModelLessonVerdict,
    providerOptions: models.lessonFeedbackProviderOptions,
    maxOutputTokens: models.LESSON_FEEDBACK_MAX_OUTPUT_TOKENS,
    maxRetries: models.MODEL_MAX_RETRIES_VOICE,
  },
};

const TEXT_CALLS = {
  converse: {
    providerOptions: models.converseProviderOptions,
    maxOutputTokens: models.CONVERSE_MAX_OUTPUT_TOKENS,
  },
  sessionWord: {
    providerOptions: models.sessionWordProviderOptions,
    maxOutputTokens: 16,
  },
} as const;

interface RawUsage {
  inputTokens?: number;
  outputTokens?: number;
  inputTokenDetails?: { cacheReadTokens?: number };
}

/** The three numbers spend is priced from. */
const usage = (raw: RawUsage) => ({
  inputTokens: raw.inputTokens ?? 0,
  cachedInputTokens: raw.inputTokenDetails?.cacheReadTokens ?? 0,
  outputTokens: raw.outputTokens ?? 0,
});

const realSetTimeout = globalThis.setTimeout;

async function make(call: Call): Promise<unknown> {
  switch (call.kind) {
    case 'object': {
      const config = OBJECT_CALLS[call.use];
      const result = await generateObject({
        ...config,
        model: config.model(),
        system: call.system,
        prompt: call.prompt,
      });
      return { object: result.object, usage: usage(result.usage) };
    }
    case 'objectStream': {
      const config = OBJECT_CALLS[call.use];
      const result = streamObject({
        ...config,
        model: config.model(),
        system: call.system,
        prompt: call.prompt,
        onError: () => undefined,
      });
      let partials = 0;
      for await (const partial of result.partialObjectStream) {
        if (partial) partials++;
      }
      // When the provider refuses the request, this SDK ends the partial
      // stream quietly and never settles `object`. Recorded as what it is.
      const settled = await Promise.race([
        result.object.then((object) => ({ object })),
        new Promise<null>((done) => realSetTimeout(() => done(null), 300)),
      ]);
      if (settled === null) return { hung: true };
      return {
        object: settled.object,
        usage: usage(await result.usage),
        sawPartials: partials > 0,
      };
    }
    case 'text': {
      const result = await generateText({
        ...TEXT_CALLS[call.use],
        model: models.converseModel(),
        system: call.system,
        prompt: call.prompt,
        maxRetries: models.MODEL_MAX_RETRIES_VOICE,
      });
      return { text: result.text, usage: usage(result.usage) };
    }
    case 'speech': {
      const result = await generateSpeech({
        model: models.speechModel(),
        text: call.text,
        voice: models.speechVoice(),
        outputFormat: models.SPEECH_OUTPUT_FORMAT,
        providerOptions: models.speechProviderOptions,
        maxRetries: models.MODEL_MAX_RETRIES_VOICE,
      });
      return { audio: result.audio.base64, mediaType: result.audio.mediaType };
    }
    case 'partnerSpeech': {
      const result = await generateSpeech({
        model: models.partnerSpeechModel(),
        text: call.text,
        voice: 'default',
        maxRetries: models.MODEL_MAX_RETRIES_VOICE,
      });
      return { audio: result.audio.base64, mediaType: result.audio.mediaType };
    }
    case 'transcribe': {
      const result = await transcribe({
        model: models.transcribeModel(),
        audio: new Uint8Array(Buffer.from(call.audio, 'base64')),
        providerOptions: models.transcribeProviderOptions,
        maxRetries: models.MODEL_MAX_RETRIES_VOICE,
      });
      return {
        text: result.text,
        durationInSeconds: result.durationInSeconds ?? null,
      };
    }
  }
}

function answer(reply: Reply): Response {
  if (reply.network) {
    // What Node's fetch throws when it cannot connect.
    throw new TypeError('fetch failed', {
      cause: new Error('connect ECONNREFUSED'),
    });
  }
  const headers = new Headers(reply.headers);
  let body: BodyInit | null;
  if (reply.json !== undefined) {
    headers.set('content-type', 'application/json');
    body = JSON.stringify(reply.json);
  } else if (reply.base64 !== undefined) {
    body = new Uint8Array(Buffer.from(reply.base64, 'base64'));
  } else {
    body = reply.sse ?? reply.text ?? null;
  }
  return new Response(body, { status: reply.status ?? 200, headers });
}

/** The parts of a request that are the service's doing, not the SDK's. */
async function describeRequest(url: unknown, init: RequestInit) {
  const sent = new Headers(init.headers);
  const headers: Record<string, string> = {};
  for (const name of ['authorization', 'xi-api-key']) {
    const value = sent.get(name);
    if (value !== null) headers[name] = value;
  }

  const request: Record<string, unknown> = {
    method: init.method,
    url: String(url),
    headers,
  };

  if (typeof init.body === 'string') {
    headers['content-type'] = sent.get('content-type') ?? '';
    request.json = JSON.parse(init.body) as unknown;
  } else if (init.body instanceof FormData) {
    const form: unknown[] = [];
    for (const [name, value] of init.body.entries()) {
      form.push(
        typeof value === 'string'
          ? { name, value }
          : {
              name,
              filename: value.name,
              type: value.type,
              base64: Buffer.from(await value.arrayBuffer()).toString('base64'),
            },
      );
    }
    request.form = form;
  }
  return request;
}

const ENV = [
  'OPENAI_API_KEY',
  'OLLAMA_MODEL',
  'OLLAMA_BASE_URL',
  'ELEVENLABS_API_KEY',
  'ELEVENLABS_VOICE_ID',
  'VOICE_STUDIO_URL',
];
const original = Object.fromEntries(
  ENV.map((name) => [name, process.env[name]]),
);

function restoreEnv() {
  for (const name of ENV) {
    if (original[name] === undefined) delete process.env[name];
    else process.env[name] = original[name];
  }
}

async function run(test: ModelCase) {
  for (const name of ENV) delete process.env[name];
  Object.assign(process.env, { OPENAI_API_KEY: 'test-openai-key' }, test.env);

  const replies = [...test.replies];
  const requests: unknown[] = [];
  vi.stubGlobal('fetch', async (url: unknown, init: RequestInit) => {
    requests.push(await describeRequest(url, init));
    const reply = replies.shift();
    if (!reply) throw new Error(`${test.name}: more requests than replies`);
    return answer(reply);
  });

  // The waits between attempts are recorded, not sat through.
  const waits: number[] = [];
  vi.stubGlobal(
    'setTimeout',
    (fn: (...args: unknown[]) => void, ms?: number, ...args: unknown[]) => {
      if (ms !== undefined && ms >= 100) waits.push(ms);
      return realSetTimeout(fn, 0, ...args);
    },
  );

  let result: unknown;
  try {
    result = await make(test.call);
  } catch {
    result = { failed: true };
  } finally {
    vi.unstubAllGlobals();
  }

  return {
    name: test.name,
    env: test.env ?? {},
    call: test.call,
    replies: test.replies,
    requests,
    waits,
    unusedReplies: replies.length,
    result,
  };
}

/** Every prompt, built from enough inputs to pin each branch. */
function recordPrompts() {
  const scenarios = Scenario.options;
  const known = ['robust', 'salient'];
  const senses = [
    {
      senseId: 's0',
      partOfSpeech: 'noun',
      definition: 'a mechanical advantage',
      example: 'the leverage of a long bar',
    },
    {
      senseId: 's1',
      partOfSpeech: 'verb',
      definition: 'supplement with leverage  ',
    },
  ];
  const history = [
    { role: 'partner' as const, text: 'What did you think of the reading?' },
    { role: 'learner' as const, text: 'It was hard for understand.' },
  ];

  return {
    system: {
      propose: prompts.proposeSystemPrompt([]),
      proposeWithBank: prompts.proposeSystemPrompt(known),
      card: prompts.CARD_SYSTEM_PROMPT,
      converse: prompts.CONVERSE_SYSTEM_PROMPT,
      wordDrill: prompts.WORD_DRILL_SYSTEM_PROMPT,
      sessionWord: prompts.SESSION_WORD_SYSTEM_PROMPT,
      lessonWord: prompts.LESSON_WORD_SYSTEM_PROMPT,
      lessonFeedback: prompts.LESSON_FEEDBACK_SYSTEM_PROMPT,
    },
    transformInstructions: TRANSFORM_INSTRUCTIONS,
    scenarioContext: SCENARIO_CONTEXT,
    proposeUser: TransformOption.options.flatMap((option) =>
      [[], known].map((bank) => {
        const sentences = ['First one.', 'Second  one ,here.'].slice(
          0,
          bank.length ? 2 : 1,
        );
        return {
          sentences,
          option,
          known: bank,
          prompt: prompts.proposeUserPrompt(sentences, option, bank),
        };
      }),
    ),
    cardUser: [
      {
        word: 'leverage',
        sentence: 'We leverage the data.',
        senses,
        synonyms: ['use', 'exploit'],
        reason: 'More precise than "use".',
      },
      {
        word: 'leverage',
        sentence: 'We leverage the data.',
        senses,
        synonyms: [],
        reason: null,
      },
      {
        word: 'bank',
        sentence: 'By the bank.',
        senses: [],
        synonyms: ['shore'],
        reason: '',
      },
    ].map((input) => ({ input, prompt: prompts.cardUserPrompt(input) })),
    converseUser: [
      ...scenarios.map((scenario) => ({
        scenario,
        history: [],
        utterance: 'Hello there.',
      })),
      {
        scenario: 'seminar' as const,
        history,
        utterance: 'I disagree with the author.',
      },
      {
        scenario: 'word-drill' as const,
        history,
        utterance: 'The bridge is robust.',
        word: 'robust',
      },
      {
        scenario: 'free-talk' as const,
        history: [],
        utterance: 'Hi.',
        word: '',
      },
    ].map((input) => ({ input, prompt: prompts.converseUserPrompt(input) })),
    sessionWordUser: scenarios.flatMap((scenario) =>
      [[], known].map((bank) => ({
        scenario,
        known: bank,
        prompt: prompts.sessionWordUserPrompt({ scenario, known: bank }),
      })),
    ),
    lessonWordUser: UNITS.flatMap((unit) =>
      [[], known].map((bank) => ({
        unit: unit.id,
        known: bank,
        prompt: prompts.lessonWordUserPrompt({ unit, known: bank }),
      })),
    ),
    lessonFeedbackUser: UNITS.flatMap((unit) =>
      [null, 'robust'].map((word) => {
        const sentences = word
          ? ['It is robust.', 'I like it.']
          : ['Only one.'];
        return {
          unit: unit.id,
          question: unit.prompts[0].text,
          sentences,
          word,
          prompt: prompts.lessonFeedbackUserPrompt({
            unit,
            prompt: unit.prompts[0].text,
            sentences,
            word,
          }),
        };
      }),
    ),
  };
}

describe('the model contract', () => {
  afterEach(restoreEnv);

  it('makes each call as recorded in contract/model.json', async () => {
    const calls: unknown[] = [];
    for (const test of CASES) calls.push(await run(test));
    const answers = { prompts: recordPrompts(), calls };

    if (process.env.UPDATE_CONTRACT === '1' || !existsSync(FIXTURES)) {
      mkdirSync(dirname(FIXTURES), { recursive: true });
      writeFileSync(FIXTURES, `${JSON.stringify(answers, null, 2)}\n`);
    }

    const recorded: unknown = JSON.parse(readFileSync(FIXTURES, 'utf8'));
    expect(JSON.parse(JSON.stringify(answers))).toEqual(recorded);
  }, 60_000);
});
