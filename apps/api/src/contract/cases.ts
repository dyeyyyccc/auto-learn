/**
 * The API's HTTP contract, as cases any implementation can be run against.
 *
 * `contract.spec.ts` plays each case against the real app with the model SDK
 * stubbed and records what comes back in `contract/fixtures.json` at the
 * repository root. The Go port (`apps/api-go`) replays the same file against
 * itself, so "matches the API" is a test rather than a judgement.
 *
 * Everything here is plain data on purpose: a case has to mean the same thing
 * to a runner in another language.
 */

/** A token the runner mints just before sending, because a token expires. */
export interface BearerSpec {
  secret: string;
  subject: string;
  issuer?: string;
  audience?: string;
  expiresInSeconds?: number;
}

export interface RequestSpec {
  method: 'GET' | 'POST' | 'OPTIONS';
  path: string;
  headers?: Record<string, string>;
  bearer?: BearerSpec;
  /**
   * Sent as a JSON body. A string of the form `$0.sentences.0.gated.1.id` is
   * replaced with that value from the JSON an earlier step answered with
   * (steps count from zero) — how a case opens a gate whose id is random.
   */
  json?: unknown;
  /**
   * Sent as the JSON body `{"filler":"aaa…"}` with this many a's, so a case
   * about size does not have to carry its own weight in the fixture file.
   */
  filler?: number;
  /** Sent verbatim, with the content type given. */
  raw?: { contentType: string; body: string };
  /** One multipart part: a file of `bytes` zero bytes, or a plain text field. */
  multipart?:
    | { field: string; filename: string; contentType: string; bytes: number }
    | { field: string; value: string };
}

export interface StepSpec {
  request: RequestSpec;
  /** Send it this many times; every answer must be the same. Default 1. */
  repeat?: number;
}

/**
 * What the model answers, one queue per SDK function, consumed in order. A
 * call that finds its queue empty fails the case.
 */
export interface ModelStubs {
  generateObject?: Array<{ object: unknown; usage?: unknown } | Failure>;
  generateText?: Array<{ text: string; usage?: unknown } | Failure>;
  /**
   * `partials` are the object as it stood at moments during the stream, so
   * each must be the finished object cut short: the Go replay sends them as
   * text and cannot produce anything else.
   */
  streamObject?: Array<
    { partials: unknown[]; object: unknown; usage?: unknown } | Failure
  >;
  generateSpeech?: Array<
    { audio: { base64: string; mediaType: string } } | Failure
  >;
  transcribe?: Array<{ text: string; durationInSeconds?: number } | Failure>;
}
export interface Failure {
  error: string;
}

export interface CaseSpec {
  name: string;
  /** Set for the case and removed after it. */
  env?: Record<string, string>;
  model?: ModelStubs;
  /**
   * What the Free Dictionary answers when asked how a word is said. Without
   * it the dictionary is unreachable, and every pronunciation is empty.
   */
  pronunciation?: unknown;
  /** Sent in order against one fresh app, so later steps see earlier ones. */
  steps: StepSpec[];
}

const post = (path: string, json: unknown): StepSpec => ({
  request: { method: 'POST', path, json },
});
const get = (path: string): StepSpec => ({ request: { method: 'GET', path } });

const SECRET = 'the-secret-the-web-app-signs-with';
const ISSUER = 'auto-learn/web';
const AUDIENCE = 'auto-learn/api';
const signed = (subject: string): BearerSpec => ({
  secret: SECRET,
  subject,
  issuer: ISSUER,
  audience: AUDIENCE,
  expiresInSeconds: 300,
});

const bigEffect = {
  sentences: [
    {
      index: 0,
      edits: [
        {
          type: 'typo',
          original: 'polcy',
          replacement: 'policy',
          reason: 'Misspelling.',
        },
        {
          type: 'word-choice',
          original: 'big',
          replacement: 'substantial',
          reason: 'More precise.',
        },
        {
          type: 'grammar',
          original: 'effect on outcome',
          replacement: 'effect on outcomes',
          reason: 'Plural: several outcomes were measured.',
        },
        {
          type: 'word-choice',
          original: 'not in the sentence',
          replacement: 'anything',
          reason: 'Cannot be located, so it is dropped.',
        },
      ],
    },
  ],
};
const bigEffectText = 'The polcy had a big effect on outcome.';
const usage = {
  inputTokens: 1200,
  outputTokens: 150,
  inputTokenDetails: { cacheReadTokens: 1000 },
};

const substantialCard = {
  senseId: 's1',
  partOfSpeech: 'adjective',
  definition: 'Large enough to matter.',
  synonyms: [
    { word: 'considerable', nuance: 'stresses amount' },
    { word: 'significant', nuance: 'stresses importance' },
  ],
  useCases: ['A substantial effect.', 'A substantial body of work.'],
  register: 'formal',
  whyHere: 'It says how large the effect was.',
  alternative: 'considerable',
};
const policyCard = {
  senseId: 's0',
  partOfSpeech: 'noun',
  definition: 'a plan of action',
  synonyms: [
    { word: 'strategy', nuance: 'broader' },
    { word: 'guideline', nuance: 'softer' },
  ],
  useCases: ['The policy changed.', 'A new policy.'],
  register: 'neutral',
  whyHere: 'It is the subject of the sentence.',
  alternative: null,
};

const turn = {
  scenario: 'free-talk',
  history: [{ role: 'partner', text: 'Hey! How has your week been so far?' }],
  utterance: 'It was very busy, I have many exam.',
};
const manyExams = {
  sentences: [
    {
      index: 0,
      edits: [
        {
          type: 'grammar',
          original: 'many exam',
          replacement: 'many exams',
          reason: 'Plural after "many".',
        },
      ],
    },
  ],
};

const lesson = {
  unit: 1,
  promptId: 'u1-01',
  answer: 'I build bots. They help shops.',
  word: null,
};

const recording = (bytes: number, contentType = 'audio/webm'): StepSpec => ({
  request: {
    method: 'POST',
    path: '/dictate',
    multipart: {
      field: 'audio',
      filename: 'recording.webm',
      contentType,
      bytes,
    },
  },
});

export const CASES: CaseSpec[] = [
  // --- Plumbing ---------------------------------------------------------------
  { name: 'health: answers ok', steps: [get('/health')] },
  {
    name: 'plumbing: an unknown route is a 404',
    steps: [get('/nothing-here'), post('/health', {})],
  },
  {
    name: 'plumbing: CORS names the web origin on a simple request',
    steps: [
      {
        request: {
          method: 'GET',
          path: '/health',
          headers: { Origin: 'http://localhost:3000' },
        },
      },
      {
        request: {
          method: 'GET',
          path: '/health',
          headers: { Origin: 'https://elsewhere.example' },
        },
      },
    ],
  },
  {
    name: 'plumbing: CORS answers a preflight',
    steps: [
      {
        request: {
          method: 'OPTIONS',
          path: '/propose',
          headers: {
            Origin: 'http://localhost:3000',
            'Access-Control-Request-Method': 'POST',
            'Access-Control-Request-Headers': 'content-type,authorization',
          },
        },
      },
    ],
  },
  {
    name: 'plumbing: CORS follows WEB_ORIGIN',
    env: { WEB_ORIGIN: 'https://auto-learn.example' },
    steps: [
      {
        request: {
          method: 'GET',
          path: '/health',
          headers: { Origin: 'https://auto-learn.example' },
        },
      },
    ],
  },
  {
    name: 'plumbing: a JSON body over 100 KB is refused',
    steps: [
      { request: { method: 'POST', path: '/propose', filler: 101 * 1024 } },
      // Under the limit, the same body reaches validation.
      { request: { method: 'POST', path: '/propose', filler: 90 * 1024 } },
    ],
  },
  {
    name: 'plumbing: a body that is not JSON is an invalid request',
    steps: [
      {
        request: {
          method: 'POST',
          path: '/propose',
          raw: { contentType: 'application/json', body: '{not json' },
        },
      },
      { request: { method: 'POST', path: '/propose' } },
    ],
  },
  {
    name: 'plumbing: the sixth session word in a minute is rate limited',
    steps: [
      { ...post('/converse/word', {}), repeat: 5 },
      post('/converse/word', {}),
      // A different address has its own allowance.
      {
        request: {
          method: 'POST',
          path: '/converse/word',
          json: {},
          headers: { 'X-Forwarded-For': '203.0.113.9, 198.51.100.7' },
        },
      },
    ],
  },

  // --- Telemetry --------------------------------------------------------------
  { name: 'telemetry: starts at zero', steps: [get('/telemetry')] },
  {
    name: 'telemetry: records each browser event against its own counter',
    steps: [
      ...[
        'suggestion_accepted',
        'suggestion_rejected',
        'drill_started',
        'drill_finished',
        'word_recalled',
        'word_forgotten',
        'word_forgotten',
        'said_back_matched',
        'said_back_missed',
      ].map((event) => post('/telemetry', { event })),
      get('/telemetry'),
    ],
  },
  {
    name: 'telemetry: rejects an unknown event',
    steps: [post('/telemetry', { event: 'made_up' }), post('/telemetry', {})],
  },

  // --- Identity ---------------------------------------------------------------
  {
    name: 'me: answers with the caller the token names',
    env: { API_JWT_SECRET: SECRET },
    steps: [
      {
        request: {
          method: 'GET',
          path: '/me',
          bearer: signed('user-123'),
        },
      },
    ],
  },
  {
    name: 'me: refuses a missing, forged, expired or misaddressed token',
    env: { API_JWT_SECRET: SECRET },
    steps: [
      get('/me'),
      {
        request: {
          method: 'GET',
          path: '/me',
          headers: { Authorization: 'Basic abc' },
        },
      },
      {
        request: {
          method: 'GET',
          path: '/me',
          bearer: { ...signed('u1'), secret: 'a-secret-we-have-never-seen' },
        },
      },
      {
        request: {
          method: 'GET',
          path: '/me',
          bearer: { ...signed('u1'), expiresInSeconds: -60 },
        },
      },
      {
        request: {
          method: 'GET',
          path: '/me',
          bearer: { ...signed('u1'), audience: 'something/else' },
        },
      },
      {
        request: {
          method: 'GET',
          path: '/me',
          bearer: { ...signed('u1'), issuer: 'someone/else' },
        },
      },
      { request: { method: 'GET', path: '/me', bearer: signed('') } },
    ],
  },
  {
    name: 'me: says sign-in is unavailable when the server has no secret',
    steps: [{ request: { method: 'GET', path: '/me', bearer: signed('u1') } }],
  },
  {
    name: 'sign-in lock: refuses every model route unsigned',
    env: { REQUIRE_SIGN_IN: 'true', API_JWT_SECRET: SECRET },
    steps: [
      ...[
        '/converse',
        '/converse/word',
        '/lesson/feedback',
        '/lesson/word',
        '/propose',
        '/propose/stream',
        '/card',
        '/card/stream',
        '/dictate',
        '/speak',
      ].map((path): StepSpec => ({ request: { method: 'POST', path } })),
      get('/speak/ubiquitous'),
      // The routes that spend nothing stay open.
      get('/health'),
      get('/telemetry'),
      // Signed, a request reaches validation.
      {
        request: {
          method: 'POST',
          path: '/converse',
          json: {},
          bearer: signed('u1'),
        },
      },
    ],
  },
  {
    name: 'sign-in lock: stays open for a near-miss value',
    env: { REQUIRE_SIGN_IN: 'TRUE', API_JWT_SECRET: SECRET },
    steps: [post('/converse', {})],
  },

  // --- Propose ----------------------------------------------------------------
  {
    name: 'propose: refuses what it cannot work with',
    steps: [
      post('/propose', {
        text: 'One here. Two here. Three here. Four here. Five here.',
        option: 'academic',
      }),
      post('/propose', { text: '   ', option: 'grammar' }),
      post('/propose', { text: 'A sentence.', option: 'summarize' }),
      post('/propose', {}),
      get('/telemetry'),
    ],
  },
  {
    name: 'propose: applies silent fixes and withholds what the gate holds',
    model: { generateObject: [{ object: bigEffect, usage }] },
    steps: [
      post('/propose', { text: bigEffectText, option: 'academic' }),
      get('/telemetry'),
    ],
  },
  {
    name: 'propose: reports a model failure as upstream_failed',
    model: { generateObject: [{ error: 'down' }] },
    steps: [post('/propose', { text: bigEffectText, option: 'academic' })],
  },
  {
    name: 'propose stream: previews, then closes with the same payload',
    model: {
      streamObject: [
        {
          // Fragments as a socket would deliver them: a type that is not yet a
          // type, an original that is not yet closed, a replacement begun.
          partials: [
            { sentences: [{ index: 0 }] },
            { sentences: [{ index: 0, edits: [{ type: 'ty' }] }] },
            {
              sentences: [
                {
                  index: 0,
                  edits: [
                    {
                      type: 'typo',
                      original: 'polcy',
                      replacement: 'pol',
                    },
                  ],
                },
              ],
            },
            {
              sentences: [
                {
                  index: 0,
                  edits: [
                    bigEffect.sentences[0].edits[0],
                    { type: 'word-choice', original: 'bi' },
                  ],
                },
              ],
            },
            {
              sentences: [
                {
                  index: 0,
                  edits: [
                    bigEffect.sentences[0].edits[0],
                    {
                      type: 'word-choice',
                      original: 'big',
                      replacement: 'subst',
                    },
                  ],
                },
              ],
            },
            bigEffect,
          ],
          object: bigEffect,
          usage,
        },
      ],
    },
    steps: [
      post('/propose/stream', { text: bigEffectText, option: 'academic' }),
      get('/telemetry'),
    ],
  },
  {
    name: 'propose stream: refuses with a status code, not a stream',
    steps: [
      post('/propose/stream', {
        text: 'One. Two. Three. Four.',
        option: 'grammar',
      }),
      post('/propose/stream', { text: ' ', option: 'grammar' }),
      post('/propose/stream', {}),
    ],
  },
  {
    name: 'propose stream: a model failure travels in the body',
    model: { streamObject: [{ error: 'down' }] },
    steps: [
      post('/propose/stream', { text: bigEffectText, option: 'academic' }),
    ],
  },

  // --- Card -------------------------------------------------------------------
  {
    name: 'card: refuses an unknown session or a malformed request',
    steps: [
      post('/card', {
        kind: 'lookup',
        sessionId: 'does-not-exist',
        sentenceIndex: 0,
        word: 'results',
      }),
      post('/card', {
        kind: 'suggestion',
        sessionId: 'does-not-exist',
        suggestionId: 'nor-this',
      }),
      post('/card', { kind: 'banana' }),
      post('/card/stream', { kind: 'banana' }),
      post('/card/stream', {
        kind: 'suggestion',
        sessionId: 'does-not-exist',
        suggestionId: 'nor-this',
      }),
    ],
  },

  {
    name: 'card: a grammar gate releases its wording with a note, not a card',
    model: { generateObject: [{ object: bigEffect, usage }] },
    steps: [
      post('/propose', { text: bigEffectText, option: 'academic' }),
      post('/card', {
        kind: 'suggestion',
        sessionId: '$0.sessionId',
        suggestionId: '$0.sentences.0.gated.1.id',
      }),
      // The same answer as a stream: one `done` line, nothing generated.
      post('/card/stream', {
        kind: 'suggestion',
        sessionId: '$0.sessionId',
        suggestionId: '$0.sentences.0.gated.1.id',
      }),
      // A real session, but not one of its gates.
      post('/card', {
        kind: 'suggestion',
        sessionId: '$0.sessionId',
        suggestionId: 'not-a-gate',
      }),
      post('/card', {
        kind: 'lookup',
        sessionId: '$0.sessionId',
        sentenceIndex: 0,
        word: 'elsewhere',
      }),
      get('/telemetry'),
    ],
  },

  {
    name: 'card: a word-choice gate releases a full card, and reopening it is free',
    model: {
      generateObject: [
        { object: bigEffect, usage },
        { object: substantialCard, usage },
        // Grounded in a sense the dictionary never offered.
        { object: { ...substantialCard, senseId: 's99' } },
      ],
      streamObject: [
        {
          partials: [
            { senseId: 's0' },
            { senseId: 's0', partOfSpeech: 'no' },
            { senseId: 's0', partOfSpeech: 'noun', definition: 'a plan of' },
            {
              senseId: 's0',
              partOfSpeech: 'noun',
              definition: 'a plan of action',
              synonyms: [{ word: 'strategy', nuance: 'broader' }],
            },
            {
              senseId: 's0',
              partOfSpeech: 'noun',
              definition: 'a plan of action',
              synonyms: [
                { word: 'strategy', nuance: 'broader' },
                { word: 'guideline', nuance: 'softer' },
              ],
              useCases: ['The policy changed.'],
            },
            {
              senseId: 's0',
              partOfSpeech: 'noun',
              definition: 'a plan of action',
              synonyms: [
                { word: 'strategy', nuance: 'broader' },
                { word: 'guideline', nuance: 'softer' },
              ],
              useCases: ['The policy changed.', 'A new policy.'],
              register: 'neu',
            },
          ],
          object: policyCard,
          usage,
        },
      ],
    },
    steps: [
      post('/propose', { text: bigEffectText, option: 'academic' }),
      post('/card', {
        kind: 'suggestion',
        sessionId: '$0.sessionId',
        suggestionId: '$0.sentences.0.gated.0.id',
      }),
      // The same word in the same sentence: served from memory, no model.
      post('/card', {
        kind: 'suggestion',
        sessionId: '$0.sessionId',
        suggestionId: '$0.sentences.0.gated.0.id',
      }),
      // A word the reader tapped: nothing to release, no "why here".
      post('/card/stream', {
        kind: 'lookup',
        sessionId: '$0.sessionId',
        sentenceIndex: 0,
        word: 'policy',
      }),
      post('/card', {
        kind: 'lookup',
        sessionId: '$0.sessionId',
        sentenceIndex: 0,
        word: 'effect',
      }),
      // In the sentence, not in the dictionary: refused, never guessed at.
      post('/card', {
        kind: 'lookup',
        sessionId: '$0.sessionId',
        sentenceIndex: 0,
        word: 'polic',
      }),
      get('/telemetry'),
    ],
  },

  // --- Converse ---------------------------------------------------------------
  {
    name: 'converse: answers with a reply and a gated review',
    model: {
      generateText: [{ text: 'Oh no, how many are left?' }],
      generateObject: [{ object: manyExams }],
    },
    steps: [post('/converse', turn), get('/telemetry')],
  },
  {
    name: 'converse: refuses a scenario or a turn it cannot use',
    steps: [
      post('/converse', { ...turn, scenario: 'job-interview' }),
      post('/converse', { ...turn, utterance: '  ' }),
      post('/converse', {}),
    ],
  },
  {
    name: 'converse: answers 502 when the partner fails',
    model: {
      generateText: [{ error: 'down' }],
      generateObject: [{ error: 'down' }],
    },
    steps: [post('/converse', turn), get('/telemetry')],
  },
  {
    name: 'converse: keeps the reply when only the review fails',
    model: {
      generateText: [{ text: 'Oh no, how many are left?' }],
      generateObject: [{ error: 'down' }],
    },
    steps: [post('/converse', turn), get('/telemetry')],
  },

  // --- Lesson -----------------------------------------------------------------
  {
    name: 'lesson feedback: answers with a verdict and a gated rewrite',
    model: {
      generateObject: [
        {
          object: {
            pointFirst: true,
            pointFirstNote: 'You led with what you built.',
            parts: [{ label: 'point', quote: 'I build bots.' }],
            structureNote: 'Short and clear.',
            wordUse: 'unused',
            weakestSentence: 1,
            fillerNotes: [],
          },
        },
        {
          object: {
            sentences: [
              {
                index: 0,
                edits: [
                  {
                    type: 'word-choice',
                    original: 'help',
                    replacement: 'assist',
                    reason: 'More precise.',
                  },
                ],
              },
            ],
          },
        },
      ],
    },
    steps: [post('/lesson/feedback', lesson)],
  },
  {
    name: 'lesson feedback: refuses a unit, prompt or answer it cannot use',
    steps: [
      post('/lesson/feedback', { ...lesson, unit: 9 }),
      post('/lesson/feedback', { ...lesson, promptId: 'u1-99' }),
      post('/lesson/feedback', { ...lesson, answer: '   ' }),
    ],
  },
  {
    name: 'lesson word: refuses a unit the path does not have',
    steps: [post('/lesson/word', { unit: 0, known: [] })],
  },
  {
    name: 'converse word: offers a word only with the meaning the dictionary gives it',
    model: {
      generateText: [
        { text: ' "Ubiquitous." is a good one' },
        // Already in the learner's bank.
        { text: 'Ubiquitous' },
        // Not a word the dictionary has.
        { text: 'zzyzxq' },
      ],
    },
    steps: [
      post('/converse/word', { scenario: 'seminar', known: [] }),
      post('/converse/word', { scenario: 'seminar', known: ['ubiquitous'] }),
      post('/converse/word', { scenario: 'seminar', known: [] }),
    ],
  },
  {
    name: 'lesson word: adds how the word is said',
    model: { generateText: [{ text: 'ubiquitous' }] },
    pronunciation: [
      {
        phonetics: [
          { audio: 'https://example.test/ubiquitous-au.mp3' },
          { text: '/juːˈbɪk.wə.təs/', audio: '' },
        ],
      },
    ],
    steps: [post('/lesson/word', { unit: 1, known: [] })],
  },
  {
    name: 'lesson word: answers with no word when the model is down',
    model: { generateText: [{ error: 'down' }] },
    steps: [post('/lesson/word', { unit: 1, known: [] })],
  },

  // --- Speak ------------------------------------------------------------------
  {
    name: 'speak: returns the audio, cacheable, and synthesises a word once',
    env: { ELEVENLABS_VOICE_ID: 'voice-one' },
    model: {
      generateSpeech: [
        { audio: { base64: '//uQAGxpc3Rlbg==', mediaType: 'audio/mpeg' } },
      ],
    },
    steps: [
      get('/speak/ubiquitous'),
      // Served from the cache: the stub queue is empty by now.
      get('/speak/Ubiquitous'),
      get('/telemetry'),
    ],
  },
  {
    name: 'speak: does not let the browser keep a failure',
    env: { ELEVENLABS_VOICE_ID: 'voice-one' },
    model: { generateSpeech: [{ error: 'elevenlabs is down' }] },
    steps: [get('/speak/obfuscate')],
  },
  {
    name: 'speak: refuses anything that is not one word, before any call',
    env: { ELEVENLABS_VOICE_ID: 'voice-one' },
    steps: [
      get('/speak/read%20this%20whole%20thing'),
      get(`/speak/${'a'.repeat(49)}`),
    ],
  },
  {
    name: 'speak: cannot synthesise without a voice',
    steps: [get('/speak/ubiquitous')],
  },
  {
    name: 'speak reply: needs a local voice',
    steps: [
      post('/speak', { text: 'Oh no, how many are left?' }),
      post('/speak', {}),
    ],
  },
  {
    name: 'speak reply: speaks through the local voice',
    env: { VOICE_STUDIO_URL: 'http://localhost:3900/v1' },
    model: {
      generateSpeech: [
        { audio: { base64: '//uQAHJlcGx5', mediaType: 'audio/mpeg' } },
      ],
    },
    steps: [post('/speak', { text: 'Oh no, how many are left?' })],
  },

  // --- Dictate ----------------------------------------------------------------
  {
    name: 'dictate: returns what it heard',
    model: {
      transcribe: [
        { text: ' The evidence was substantial. ', durationInSeconds: 3.14 },
        { text: 'Safari records mp4.' },
      ],
    },
    steps: [recording(2_048), recording(2_048, 'audio/mp4'), get('/telemetry')],
  },
  {
    name: 'dictate: a silent recording or a failed provider is a counted failure',
    model: { transcribe: [{ text: '   ' }, { error: 'scribe is down' }] },
    steps: [recording(2_048), recording(2_048), get('/telemetry')],
  },
  {
    name: 'dictate: refuses what is not a readable recording, before any call',
    steps: [
      recording(1_024, 'application/pdf'),
      recording(0),
      {
        request: {
          method: 'POST',
          path: '/dictate',
          multipart: { field: 'audio', value: 'not-a-file' },
        },
      },
      post('/dictate', {}),
    ],
  },
  {
    name: 'dictate: says a long recording is too long',
    // Just over the recording limit, then over the limit on the whole body.
    steps: [recording(3 * 1024 * 1024 + 1_024), recording(4 * 1024 * 1024)],
  },
];
