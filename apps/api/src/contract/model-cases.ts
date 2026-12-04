import { UNITS, type ConverseTurn } from '@auto-learn/shared';
import {
  CARD_SYSTEM_PROMPT,
  CONVERSE_SYSTEM_PROMPT,
  LESSON_FEEDBACK_SYSTEM_PROMPT,
  SESSION_WORD_SYSTEM_PROMPT,
  cardUserPrompt,
  converseUserPrompt,
  lessonFeedbackUserPrompt,
  proposeSystemPrompt,
  proposeUserPrompt,
  sessionWordUserPrompt,
} from '../llm/prompts';

/**
 * Model calls, as plain data: what the service asks for, and what the provider
 * is made to answer. `model.test.ts` makes each call through the real SDK with
 * `fetch` replaced, and records the HTTP requests that came out and what the
 * SDK made of the replies.
 */

/** One canned HTTP answer. Exactly one of the body fields is set. */
export interface Reply {
  status?: number;
  headers?: Record<string, string>;
  json?: unknown;
  /** Server-sent events, written to the body as they are. */
  sse?: string;
  text?: string;
  /** Binary body, base64. */
  base64?: string;
  /** No answer at all: the connection fails. */
  network?: true;
}

export type Call =
  | {
      kind: 'object' | 'objectStream';
      use: 'propose' | 'card' | 'lessonFeedback';
      system: string;
      prompt: string;
    }
  | {
      kind: 'text';
      use: 'converse' | 'sessionWord';
      system: string;
      prompt: string;
    }
  | { kind: 'speech'; text: string }
  | { kind: 'partnerSpeech'; text: string }
  | { kind: 'transcribe'; audio: string };

export interface ModelCase {
  name: string;
  env?: Record<string, string>;
  call: Call;
  replies: Reply[];
}

// --- What the providers answer ------------------------------------------------

const USAGE = {
  input_tokens: 812,
  input_tokens_details: { cached_tokens: 640 },
  output_tokens: 57,
  output_tokens_details: { reasoning_tokens: 0 },
  total_tokens: 869,
};

/** A finished answer from OpenAI's Responses API. */
function responses(text: string, extra: Record<string, unknown> = {}): Reply {
  return {
    json: {
      id: 'resp_1',
      object: 'response',
      created_at: 1767225600,
      status: 'completed',
      model: 'gpt-5.6-luna',
      output: [
        { type: 'reasoning', id: 'rs_1', summary: [] },
        {
          type: 'message',
          id: 'msg_1',
          role: 'assistant',
          status: 'completed',
          content: [{ type: 'output_text', text, annotations: [] }],
        },
      ],
      usage: USAGE,
      ...extra,
    },
  };
}

const event = (payload: { type: string } & Record<string, unknown>) =>
  `event: ${payload.type}\ndata: ${JSON.stringify(payload)}\n\n`;

/** The same answer, streamed. */
function responsesStream(chunks: string[], ending?: string): Reply {
  const text = chunks.join('');
  const item = {
    type: 'message',
    id: 'msg_1',
    role: 'assistant',
    status: 'in_progress',
    content: [],
  };
  return {
    headers: { 'content-type': 'text/event-stream' },
    sse:
      event({
        type: 'response.created',
        response: {
          id: 'resp_1',
          object: 'response',
          created_at: 1767225600,
          model: 'gpt-5.6-luna',
          status: 'in_progress',
        },
      }) +
      event({ type: 'response.output_item.added', output_index: 0, item }) +
      chunks
        .map((delta) =>
          event({
            type: 'response.output_text.delta',
            item_id: 'msg_1',
            output_index: 0,
            content_index: 0,
            delta,
          }),
        )
        .join('') +
      (ending ??
        event({
          type: 'response.output_item.done',
          output_index: 0,
          item: {
            ...item,
            status: 'completed',
            content: [{ type: 'output_text', text, annotations: [] }],
          },
        }) +
          event({
            type: 'response.completed',
            response: {
              id: 'resp_1',
              object: 'response',
              created_at: 1767225600,
              model: 'gpt-5.6-luna',
              status: 'completed',
              usage: USAGE,
            },
          })),
  };
}

const CHAT_USAGE = {
  prompt_tokens: 300,
  completion_tokens: 40,
  total_tokens: 340,
};

/** A finished answer from Chat Completions, which is what Ollama speaks. */
function chat(content: string): Reply {
  return {
    json: {
      id: 'chatcmpl-1',
      object: 'chat.completion',
      created: 1767225600,
      model: 'qwen3:1.7b',
      choices: [
        {
          index: 0,
          message: { role: 'assistant', content },
          finish_reason: 'stop',
        },
      ],
      usage: CHAT_USAGE,
    },
  };
}

function chatStream(chunks: string[]): Reply {
  const chunk = (delta: unknown, finish: string | null = null) =>
    `data: ${JSON.stringify({
      id: 'chatcmpl-1',
      object: 'chat.completion.chunk',
      created: 1767225600,
      model: 'qwen3:1.7b',
      choices: [{ index: 0, delta, finish_reason: finish }],
    })}\n\n`;
  return {
    headers: { 'content-type': 'text/event-stream' },
    sse:
      chunk({ role: 'assistant', content: '' }) +
      chunks.map((content) => chunk({ content })).join('') +
      chunk({}, 'stop') +
      `data: ${JSON.stringify({
        id: 'chatcmpl-1',
        object: 'chat.completion.chunk',
        created: 1767225600,
        model: 'qwen3:1.7b',
        choices: [],
        usage: CHAT_USAGE,
      })}\n\n` +
      'data: [DONE]\n\n',
  };
}

/** Cuts a string into pieces of the given length. */
function pieces(text: string, size: number): string[] {
  const out: string[] = [];
  for (let at = 0; at < text.length; at += size) {
    out.push(text.slice(at, at + size));
  }
  return out;
}

const OPENAI_ERROR = (status: number, message: string): Reply => ({
  status,
  json: { error: { message, type: 'server_error', param: null, code: null } },
});

// --- What the services ask ----------------------------------------------------

const SENTENCES = [
  'The results was very big ,and it show a effect.',
  'We done the test again.',
];

const PROPOSAL = {
  sentences: [
    {
      index: 0,
      edits: [
        {
          type: 'punctuation',
          original: 'big ,and',
          replacement: 'big, and',
          reason: 'The comma belongs to the word before it.',
        },
        {
          type: 'grammar',
          original: 'results was',
          replacement: 'results were',
          reason: '"Results" is plural, so the verb is "were".',
        },
        {
          type: 'word-choice',
          original: 'big',
          replacement: 'substantial',
          reason: '"Substantial" is the precise academic word for size.',
        },
      ],
    },
    { index: 1, edits: [] },
  ],
};

const propose = (known: string[] = []) => ({
  use: 'propose' as const,
  system: proposeSystemPrompt(known),
  prompt: proposeUserPrompt(SENTENCES, 'academic', known),
});

const SENSES = [
  {
    senseId: 's0',
    partOfSpeech: 'adjective',
    definition: 'fairly large',
    example: 'won by a substantial margin',
  },
  {
    senseId: 's1',
    partOfSpeech: 'adjective',
    definition: 'having a firm basis in reality and being therefore important',
  },
];

const CARD = {
  senseId: 's0',
  partOfSpeech: 'adjective',
  definition: 'Large in amount, size or importance.',
  synonyms: [
    {
      word: 'considerable',
      nuance: 'stresses that the amount deserves notice',
    },
    { word: 'sizeable', nuance: 'plainer, and only about quantity' },
  ],
  useCases: [
    'The intervention produced a substantial reduction in error rates.',
    'A substantial body of evidence supports this view.',
  ],
  register: 'formal',
  whyHere: 'It names the size of an effect precisely.',
  alternative: null,
};

const card = {
  use: 'card' as const,
  system: CARD_SYSTEM_PROMPT,
  prompt: cardUserPrompt({
    word: 'substantial',
    sentence: 'The results were substantial.',
    senses: SENSES,
    synonyms: ['significant', 'real', 'material'],
    reason: '"Substantial" is the precise academic word for size.',
  }),
};

const HISTORY: ConverseTurn[] = [
  { role: 'partner', text: 'Come in, have a seat. What can I help you with?' },
  { role: 'learner', text: 'I want to ask about the essay deadline.' },
];

const converse = {
  use: 'converse' as const,
  system: CONVERSE_SYSTEM_PROMPT,
  prompt: converseUserPrompt({
    scenario: 'office-hours',
    history: HISTORY,
    utterance: 'Can I have two more day?',
  }),
};

const sessionWord = {
  use: 'sessionWord' as const,
  system: SESSION_WORD_SYSTEM_PROMPT,
  prompt: sessionWordUserPrompt({
    scenario: 'seminar',
    known: ['robust', 'salient'],
  }),
};

const UNIT = UNITS[0];
const ANSWER = [
  'I think group work is, like, useful.',
  'Um, last term my team finished a project early.',
];

const VERDICT = {
  pointFirst: true,
  pointFirstNote: 'You answered the question in your first sentence.',
  parts: UNIT.parts.map((label, index) => ({
    label,
    quote: index === 0 ? 'I think group work is, like, useful.' : null,
  })),
  structureNote: 'A clear opening; the example could say what you learned.',
  wordUse: 'unused',
  weakestSentence: 1,
  fillerNotes: [
    {
      quote: 'is, like, useful',
      without: 'is useful',
      tip: 'You were softening a claim you could make plainly.',
    },
  ],
};

const lessonFeedback = {
  use: 'lessonFeedback' as const,
  system: LESSON_FEEDBACK_SYSTEM_PROMPT,
  prompt: lessonFeedbackUserPrompt({
    unit: UNIT,
    prompt: UNIT.prompts[0].text,
    sentences: ANSWER,
    word: 'collaborate',
  }),
};

const OLLAMA = { OLLAMA_MODEL: 'qwen3:1.7b' };

// A few bytes each of the containers a browser records, and some it does not.
const b64 = (...bytes: number[]) => Buffer.from(bytes).toString('base64');
const WEBM = b64(0x1a, 0x45, 0xdf, 0xa3, 1, 2, 3, 4);
const AUDIO: Record<string, string> = {
  webm: WEBM,
  mp4: b64(0, 0, 0, 0x20, 0x66, 0x74, 0x79, 0x70, 0x4d, 0x34, 0x41, 0x20),
  wav: b64(0x52, 0x49, 0x46, 0x46, 9, 9, 9, 9, 0x57, 0x41, 0x56, 0x45, 1),
  'riff that is not wav': b64(
    0x52,
    0x49,
    0x46,
    0x46,
    9,
    9,
    9,
    9,
    0x41,
    0x56,
    0x49,
    0x20,
  ),
  mp3: b64(0xff, 0xfb, 0x90, 0x64, 0, 0),
  'mp3 behind an id3 tag': b64(
    0x49,
    0x44,
    0x33,
    4,
    0,
    0,
    0,
    0,
    0,
    3,
    7,
    7,
    7,
    0xff,
    0xf3,
    0x44,
    0xc4,
    0,
  ),
  ogg: b64(0x4f, 0x67, 0x67, 0x53, 0, 2),
  flac: b64(0x66, 0x4c, 0x61, 0x43, 0, 0),
  aac: b64(0x40, 0x15, 0, 0, 1),
  'bytes of no known kind': b64(1, 2, 3, 4, 5, 6, 7, 8),
  'two bytes': b64(0xff, 0xfb),
};

const SCRIBE = {
  language_code: 'eng',
  language_probability: 0.98,
  text: ' I think group work is useful. ',
  words: [
    { text: 'I', type: 'word', start: 0.1, end: 0.25 },
    { text: ' ', type: 'spacing', start: 0.25, end: 0.3 },
    { text: 'think', type: 'word', start: 0.3, end: 2.74 },
  ],
};

const MP3 = b64(0xff, 0xf3, 0x44, 0xc4, 0, 1, 2, 3, 4, 5);
const WAV = b64(
  0x52,
  0x49,
  0x46,
  0x46,
  36,
  0,
  0,
  0,
  0x57,
  0x41,
  0x56,
  0x45,
  0x66,
  0x6d,
  0x74,
);

export const CASES: ModelCase[] = [
  // --- Structured answers ---
  {
    name: 'propose',
    call: { kind: 'object', ...propose() },
    replies: [responses(JSON.stringify(PROPOSAL))],
  },
  {
    name: 'propose for a writer with a bank',
    call: { kind: 'object', ...propose(['substantial', 'robust']) },
    replies: [responses(JSON.stringify(PROPOSAL))],
  },
  {
    name: 'card',
    call: { kind: 'object', ...card },
    replies: [responses(JSON.stringify(CARD), { model: 'gpt-5.6-terra' })],
  },
  {
    name: 'lesson feedback',
    call: { kind: 'object', ...lessonFeedback },
    replies: [responses(JSON.stringify(VERDICT))],
  },
  {
    name: 'an answer with no usage reported',
    call: { kind: 'object', ...propose() },
    replies: [responses(JSON.stringify(PROPOSAL), { usage: undefined })],
  },
  {
    name: 'an answer with fields nobody asked for',
    call: { kind: 'object', ...propose() },
    replies: [
      responses(
        JSON.stringify({
          note: 'extra',
          sentences: [
            {
              index: 0,
              edits: [{ ...PROPOSAL.sentences[0].edits[0], confidence: 0.9 }],
              more: 1,
            },
          ],
        }),
      ),
    ],
  },

  // --- Structured answers, streamed ---
  {
    name: 'propose, streamed',
    call: { kind: 'objectStream', ...propose() },
    replies: [responsesStream(pieces(JSON.stringify(PROPOSAL), 17))],
  },
  {
    name: 'card, streamed',
    call: { kind: 'objectStream', ...card },
    replies: [responsesStream(pieces(JSON.stringify(CARD), 9))],
  },

  // --- Plain text ---
  {
    name: 'converse',
    call: { kind: 'text', ...converse },
    replies: [responses('  Of course. Which day would suit you?\n')],
  },
  {
    name: 'session word',
    call: { kind: 'text', ...sessionWord },
    replies: [responses('Nuance.')],
  },
  {
    name: 'an empty reply',
    call: { kind: 'text', ...converse },
    replies: [responses('')],
  },

  // --- Ollama in place of OpenAI ---
  {
    name: 'ollama: propose',
    env: OLLAMA,
    call: { kind: 'object', ...propose() },
    replies: [chat(JSON.stringify(PROPOSAL))],
  },
  {
    name: 'ollama: card, at another address',
    env: { ...OLLAMA, OLLAMA_BASE_URL: 'http://ollama.internal:8080/v1' },
    call: { kind: 'object', ...card },
    replies: [chat(JSON.stringify(CARD))],
  },
  {
    name: 'ollama: propose, streamed',
    env: OLLAMA,
    call: { kind: 'objectStream', ...propose() },
    replies: [chatStream(pieces(JSON.stringify(PROPOSAL), 23))],
  },
  {
    name: 'ollama: converse',
    env: OLLAMA,
    call: { kind: 'text', ...converse },
    replies: [chat('Of course. Which day would suit you?')],
  },
  {
    name: 'ollama: lesson feedback',
    env: OLLAMA,
    call: { kind: 'object', ...lessonFeedback },
    replies: [chat(JSON.stringify(VERDICT))],
  },
  {
    name: 'ollama: an answer wrapped in a code fence',
    env: OLLAMA,
    call: { kind: 'object', ...propose() },
    replies: [chat('```json\n' + JSON.stringify(PROPOSAL) + '\n```')],
  },

  // --- Answers that do not fit what was asked for ---
  {
    name: 'not json',
    call: { kind: 'object', ...propose() },
    replies: [responses('Sure! Here are the edits.')],
  },
  {
    name: 'an edit type that does not exist',
    call: { kind: 'object', ...propose() },
    replies: [
      responses(
        JSON.stringify({
          sentences: [
            {
              index: 0,
              edits: [{ ...PROPOSAL.sentences[0].edits[0], type: 'style' }],
            },
          ],
        }),
      ),
    ],
  },
  {
    name: 'a missing field',
    call: { kind: 'object', ...propose() },
    replies: [
      responses(
        JSON.stringify({
          sentences: [
            {
              index: 0,
              edits: [{ type: 'typo', original: 'a', replacement: 'b' }],
            },
          ],
        }),
      ),
    ],
  },
  {
    name: 'a sentence index that is not a whole number',
    call: { kind: 'object', ...propose() },
    replies: [
      responses(JSON.stringify({ sentences: [{ index: 0.5, edits: [] }] })),
    ],
  },
  {
    name: 'a sentence index sent as text',
    call: { kind: 'object', ...propose() },
    replies: [
      responses(JSON.stringify({ sentences: [{ index: '0', edits: [] }] })),
    ],
  },
  {
    name: 'null where a list belongs',
    call: { kind: 'object', ...propose() },
    replies: [responses(JSON.stringify({ sentences: null }))],
  },
  {
    name: 'a card with one synonym',
    call: { kind: 'object', ...card },
    replies: [
      responses(
        JSON.stringify({ ...CARD, synonyms: CARD.synonyms.slice(0, 1) }),
      ),
    ],
  },
  {
    name: 'a card with four synonyms',
    call: { kind: 'object', ...card },
    replies: [
      responses(
        JSON.stringify({
          ...CARD,
          synonyms: [...CARD.synonyms, ...CARD.synonyms],
        }),
      ),
    ],
  },
  {
    name: 'a card with three examples',
    call: { kind: 'object', ...card },
    replies: [
      responses(
        JSON.stringify({ ...CARD, useCases: [...CARD.useCases, 'A third.'] }),
      ),
    ],
  },
  {
    name: 'a card with a part of speech that does not exist',
    call: { kind: 'object', ...card },
    replies: [responses(JSON.stringify({ ...CARD, partOfSpeech: 'gerund' }))],
  },
  {
    name: 'a card with no whyHere at all',
    call: { kind: 'object', ...card },
    replies: [responses(JSON.stringify({ ...CARD, whyHere: undefined }))],
  },
  {
    name: 'a verdict with a word use that does not exist',
    call: { kind: 'object', ...lessonFeedback },
    replies: [responses(JSON.stringify({ ...VERDICT, wordUse: 'partly' }))],
  },
  {
    name: 'a verdict with a quote that is null',
    call: { kind: 'object', ...lessonFeedback },
    replies: [
      responses(
        JSON.stringify({
          ...VERDICT,
          fillerNotes: [
            { quote: null, without: 'is useful', tip: 'Pause instead.' },
          ],
        }),
      ),
    ],
  },
  {
    name: 'a refusal',
    call: { kind: 'object', ...propose() },
    replies: [
      responses('', {
        output: [
          {
            type: 'message',
            id: 'msg_1',
            role: 'assistant',
            status: 'completed',
            content: [{ type: 'refusal', refusal: "I can't help with that." }],
          },
        ],
      }),
    ],
  },
  {
    name: 'an answer cut off by the output cap',
    call: { kind: 'object', ...propose() },
    replies: [
      responses(JSON.stringify(PROPOSAL).slice(0, 80), {
        status: 'incomplete',
        incomplete_details: { reason: 'max_output_tokens' },
      }),
    ],
  },
  {
    name: 'streamed: an answer that does not fit',
    call: { kind: 'objectStream', ...propose() },
    replies: [
      responsesStream(
        pieces(JSON.stringify({ sentences: [{ index: 0 }] }), 11),
      ),
    ],
  },
  {
    name: 'streamed: the provider fails halfway',
    call: { kind: 'objectStream', ...propose() },
    replies: [
      responsesStream(
        pieces(JSON.stringify(PROPOSAL).slice(0, 90), 30),
        event({
          type: 'error',
          sequence_number: 9,
          error: {
            type: 'server_error',
            code: 'server_error',
            message: 'overloaded',
            param: null,
          },
        }),
      ),
    ],
  },
  {
    name: 'streamed: the answer just stops',
    call: { kind: 'objectStream', ...propose() },
    replies: [
      responsesStream(pieces(JSON.stringify(PROPOSAL).slice(0, 90), 30), ''),
    ],
  },

  // --- Failures, and what is tried again ---
  {
    name: 'rate limited once, with a wait named in seconds',
    call: { kind: 'object', ...propose() },
    replies: [
      {
        ...OPENAI_ERROR(429, 'Rate limit reached'),
        headers: { 'retry-after': '1' },
      },
      responses(JSON.stringify(PROPOSAL)),
    ],
  },
  {
    name: 'rate limited once, with a wait named in milliseconds',
    call: { kind: 'object', ...propose() },
    replies: [
      {
        ...OPENAI_ERROR(429, 'Rate limit reached'),
        headers: { 'retry-after-ms': '350', 'retry-after': '9' },
      },
      responses(JSON.stringify(PROPOSAL)),
    ],
  },
  {
    name: 'a wait too long to honour',
    call: { kind: 'object', ...propose() },
    replies: [
      {
        ...OPENAI_ERROR(429, 'Rate limit reached'),
        headers: { 'retry-after': '120' },
      },
      responses(JSON.stringify(PROPOSAL)),
    ],
  },
  {
    name: 'the provider down for every attempt',
    call: { kind: 'object', ...propose() },
    replies: [
      OPENAI_ERROR(500, 'boom'),
      OPENAI_ERROR(503, 'boom'),
      OPENAI_ERROR(502, 'boom'),
    ],
  },
  {
    name: 'the provider down, on a call that waits for one retry only',
    call: { kind: 'text', ...converse },
    replies: [OPENAI_ERROR(500, 'boom'), OPENAI_ERROR(500, 'boom')],
  },
  {
    name: 'a request the provider rejects is not tried again',
    call: { kind: 'object', ...propose() },
    replies: [OPENAI_ERROR(400, 'Invalid schema')],
  },
  {
    name: 'a key the provider rejects is not tried again',
    call: { kind: 'text', ...converse },
    replies: [OPENAI_ERROR(401, 'Incorrect API key')],
  },
  {
    name: 'a conflict and a timeout are tried again',
    call: { kind: 'object', ...propose() },
    replies: [
      OPENAI_ERROR(409, 'conflict'),
      OPENAI_ERROR(408, 'timeout'),
      responses(JSON.stringify(PROPOSAL)),
    ],
  },
  {
    name: 'a connection that fails is tried again',
    call: { kind: 'object', ...propose() },
    replies: [{ network: true }, responses(JSON.stringify(PROPOSAL))],
  },
  {
    name: 'an answer that does not fit is not asked for again',
    call: { kind: 'object', ...propose() },
    replies: [responses('{}')],
  },
  {
    name: 'streamed: the provider down, then up',
    call: { kind: 'objectStream', ...propose() },
    replies: [
      OPENAI_ERROR(500, 'boom'),
      responsesStream(pieces(JSON.stringify(PROPOSAL), 40)),
    ],
  },
  {
    name: 'streamed: the provider down for every attempt',
    call: { kind: 'objectStream', ...card },
    replies: [
      OPENAI_ERROR(500, 'boom'),
      OPENAI_ERROR(500, 'boom'),
      OPENAI_ERROR(500, 'boom'),
    ],
  },
  {
    name: 'an error page that is not json',
    call: { kind: 'text', ...converse },
    replies: [
      { status: 502, text: '<html>Bad Gateway</html>' },
      responses('Hello again.'),
    ],
  },

  // --- A word said aloud ---
  {
    name: 'speech',
    env: {
      ELEVENLABS_API_KEY: 'test-eleven-key',
      ELEVENLABS_VOICE_ID: 'voice-one',
    },
    call: { kind: 'speech', text: 'substantial' },
    replies: [{ headers: { 'content-type': 'audio/mpeg' }, base64: MP3 }],
  },
  {
    name: 'speech: audio of no known kind',
    env: {
      ELEVENLABS_API_KEY: 'test-eleven-key',
      ELEVENLABS_VOICE_ID: 'voice-one',
    },
    call: { kind: 'speech', text: 'robust' },
    replies: [
      { headers: { 'content-type': 'audio/mpeg' }, base64: b64(1, 2, 3, 4, 5) },
    ],
  },
  {
    name: 'speech: a voice id that needs escaping',
    env: {
      ELEVENLABS_API_KEY: 'test-eleven-key',
      ELEVENLABS_VOICE_ID: 'voice/one two',
    },
    call: { kind: 'speech', text: "o'clock" },
    replies: [{ base64: MP3 }],
  },
  {
    name: 'speech: no audio came back',
    env: {
      ELEVENLABS_API_KEY: 'test-eleven-key',
      ELEVENLABS_VOICE_ID: 'voice-one',
    },
    call: { kind: 'speech', text: 'robust' },
    replies: [{ base64: '' }],
  },
  {
    name: 'speech: the provider down, then up',
    env: {
      ELEVENLABS_API_KEY: 'test-eleven-key',
      ELEVENLABS_VOICE_ID: 'voice-one',
    },
    call: { kind: 'speech', text: 'robust' },
    replies: [
      { status: 500, json: { detail: { status: 'error', message: 'boom' } } },
      { base64: MP3 },
    ],
  },
  {
    name: 'speech: the provider down for both attempts',
    env: {
      ELEVENLABS_API_KEY: 'test-eleven-key',
      ELEVENLABS_VOICE_ID: 'voice-one',
    },
    call: { kind: 'speech', text: 'robust' },
    replies: [
      { status: 500, json: { detail: { status: 'error', message: 'boom' } } },
      { status: 500, json: { detail: { status: 'error', message: 'boom' } } },
    ],
  },
  {
    name: 'speech: a key the provider rejects',
    env: { ELEVENLABS_API_KEY: 'bad', ELEVENLABS_VOICE_ID: 'voice-one' },
    call: { kind: 'speech', text: 'robust' },
    replies: [
      {
        status: 401,
        json: {
          detail: { status: 'invalid_api_key', message: 'Invalid API key' },
        },
      },
    ],
  },

  // --- The partner's voice ---
  {
    name: 'partner speech',
    env: { VOICE_STUDIO_URL: 'http://localhost:3900/v1' },
    call: {
      kind: 'partnerSpeech',
      text: 'Of course. Which day would suit you?',
    },
    replies: [{ headers: { 'content-type': 'audio/wav' }, base64: WAV }],
  },
  {
    name: 'partner speech: mp3 back',
    env: { VOICE_STUDIO_URL: 'http://voice.internal/v1' },
    call: { kind: 'partnerSpeech', text: 'Hello.' },
    replies: [{ base64: MP3 }],
  },
  {
    name: 'partner speech: the engine is down',
    env: { VOICE_STUDIO_URL: 'http://localhost:3900/v1' },
    call: { kind: 'partnerSpeech', text: 'Hello.' },
    replies: [{ network: true }, { network: true }],
  },

  // --- A recording turned into text ---
  ...Object.entries(AUDIO).map(([kind, audio]): ModelCase => ({
    name: `transcribe with ElevenLabs: ${kind}`,
    env: { ELEVENLABS_API_KEY: 'test-eleven-key' },
    call: { kind: 'transcribe', audio },
    replies: [{ json: SCRIBE }],
  })),
  ...Object.entries(AUDIO).map(([kind, audio]): ModelCase => ({
    name: `transcribe with OpenAI: ${kind}`,
    call: { kind: 'transcribe', audio },
    replies: [{ json: { text: 'I think group work is useful.' } }],
  })),
  {
    name: 'transcribe with OpenAI: a duration reported',
    call: { kind: 'transcribe', audio: WEBM },
    replies: [
      {
        json: {
          text: 'I think group work is useful.',
          language: 'english',
          duration: 3.2,
          usage: { type: 'duration', seconds: 4 },
        },
      },
    ],
  },
  {
    name: 'transcribe with ElevenLabs: no words listed',
    env: { ELEVENLABS_API_KEY: 'test-eleven-key' },
    call: { kind: 'transcribe', audio: WEBM },
    replies: [
      {
        json: { language_code: 'eng', language_probability: 1, text: 'Hello.' },
      },
    ],
  },
  {
    name: 'transcribe with ElevenLabs: silence',
    env: { ELEVENLABS_API_KEY: 'test-eleven-key' },
    call: { kind: 'transcribe', audio: WEBM },
    replies: [
      {
        json: {
          language_code: 'eng',
          language_probability: 1,
          text: '',
          words: [],
        },
      },
    ],
  },
  {
    name: 'transcribe with OpenAI: silence',
    call: { kind: 'transcribe', audio: WEBM },
    replies: [{ json: { text: '' } }],
  },
  {
    name: 'transcribe with OpenAI: nothing but a space',
    call: { kind: 'transcribe', audio: WEBM },
    replies: [{ json: { text: ' ' } }],
  },
  {
    name: 'transcribe with ElevenLabs: the provider down, then up',
    env: { ELEVENLABS_API_KEY: 'test-eleven-key' },
    call: { kind: 'transcribe', audio: WEBM },
    replies: [
      { status: 503, json: { detail: { status: 'error', message: 'busy' } } },
      { json: SCRIBE },
    ],
  },
  {
    name: 'transcribe with OpenAI: the provider down for both attempts',
    call: { kind: 'transcribe', audio: WEBM },
    replies: [OPENAI_ERROR(500, 'boom'), OPENAI_ERROR(500, 'boom')],
  },
  {
    name: 'transcribe with OpenAI: a recording it will not take',
    call: { kind: 'transcribe', audio: WEBM },
    replies: [OPENAI_ERROR(400, 'Invalid file format.')],
  },
];
