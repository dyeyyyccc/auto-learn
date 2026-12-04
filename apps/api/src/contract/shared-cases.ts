/**
 * Inputs for the logic the API shares with the web app: sentence splitting,
 * span location, the word a change teaches, and request validation.
 *
 * `shared.spec.ts` runs each through the real `@auto-learn/shared` and records
 * the answers in `contract/shared.json`, which the Go port replays against its
 * own copy of the same logic. Two copies of a function drift; this is what
 * notices.
 */

/** Text a writer might paste, chosen for where a sentence could wrongly end. */
export const SENTENCE_TEXTS: string[] = [
  '',
  '   ',
  'One sentence.',
  'One here. Two here. Three here. Four here. Five here.',
  'A. B. C. D.',
  'No full stop at the end',
  '  Leading and trailing space.  ',
  'First line.\nSecond line.',
  'First paragraph.\n\nSecond paragraph.',
  'Windows line.\r\nNext line.',
  'A question? An exclamation! A statement.',
  'Really?! Yes... maybe.',
  'It trails off... and continues.',
  'It trails off… And restarts.',
  'Dr. Smith arrived. He sat down.',
  'Mr. and Mrs. Jones live at No. 5.',
  'We met Prof. Tan, i.e. the lecturer, at 3 p.m. yesterday.',
  'See e.g. the appendix. It has more.',
  'The U.S. economy grew. Exports rose.',
  'It cost $3.50. That is cheap.',
  'The value was 0.05. It was significant.',
  'Version 2.0 shipped. Version 2.1 follows.',
  'She said "Stop." Then she left.',
  'She said "stop." then she left.',
  '"Is it done?" he asked.',
  'He asked, "Is it done?" Nobody answered.',
  'He said (quietly.) Then nothing.',
  'The results were clear (see Table 1). They held.',
  'Wait.What?No space after the stop.',
  'lowercase after stop. another one. and a third.',
  'End with spaces.   Next after many spaces.',
  'A tab.\tAfter a tab.',
  'Visit example.com. It is a site.',
  'Email me at a.b@example.com. Thanks.',
  'The file is report.final.pdf. Open it.',
  'It was 5 p.m. We left.',
  'It was 5 p.m. we left.',
  'Hello!!! Is anyone there???',
  'Semicolons; do not end sentences. Colons: neither.',
  'An em dash — like this — stays inside. Next.',
  'I like it 😀. Do you? 👍 Yes!',
  'Café is naïve. Zoë agrees.',
  'これは文です。これも文です。',
  'Mixed 中文。English follows. Done',
  'One.\u00a0Non-breaking space after.',
  'Line separator.\u2028After it.',
  'Paragraph separator.\u2029After it.',
  'Trailing newline.\n',
  '\n\nLeading newlines. Then text.',
  'A list:\n1. First item.\n2. Second item.',
  'Etc. is an abbreviation. So is vs. and approx. too.',
  'I have many exam',
  'It was very busy, I have many exam.',
  'The polcy had a big effect on outcome.',
  'I build bots. They help shops.',
  'St. Luke’s is near. Go there.',
  'He is 6 ft. tall. She is taller.',
  'Ph.D. students work hard. So do M.A. students.',
  'A sentence ending in a quote’. Another one.',
  'Ellipsis at the end...',
  '. Starts with a stop.',
  '...',
  '?',
  // Found by comparing against the Go port on random text: a semicolon after
  // a full stop continues the sentence, and U+0085 ends a paragraph.
  'See below.; then continue. Next one.',
  'Stop!; go on',
  'A full stop.\n; a semicolon on the next line.',
  'Greek question mark.\u037e continues. Next.',
  'Fullwidth\u3002\uff1b continues',
  'cat  ! \u0085',
  'One.\u0085two. Three',
  '\ufeffByte-order mark first. Then text.\ufeff',
  'Zero\u200bwidth. Space\u200b. Here',
];

/** [sentence, original, fromIndex?] */
export const SPANS: Array<[string, string, number?]> = [
  ['The policy had a big effect.', 'big'],
  ['The policy had a big effect.', 'bigger'],
  ['The policy had a big effect.', ''],
  ['The policy had a big effect.', 'The'],
  ['The policy had a big effect.', 'effect.'],
  ['The policy had a big effect.', 'effect'],
  ['The policy had a big effect.', '.'],
  ['The policy had a big effect.', 'a big effect.'],
  ['We restart the art project.', 'art'],
  ['We restart the art project.', 'start'],
  ['It was very big, really.', 'very big,'],
  ['It was very big, really.', ' very'],
  ['It was very big, really.', 'big, '],
  ['the cat and the dog', 'the', 1],
  ['the cat and the dog', 'the', 0],
  ['the cat and the dog', 'the', 13],
  ['the cat and the dog', 'the', 14],
  ['the cat and the dog', 'he', 1],
  ['the cat and the dog', 'cat', 4],
  ['the cat and the dog', 'at', 5],
  ['the cat and the dog', 'dog', 100],
  ['I like it 😀 a lot, 😀 really.', 'a lot'],
  ['I like it 😀 a lot, 😀 really.', 'really'],
  ['I like it 😀 a lot, 😀 really.', '😀', 11],
  ['I like it 😀 a lot, 😀 really.', 'really', 12],
  ['Café culture is naïve here.', 'naïve'],
  ['Café culture is naïve here.', 'Caf'],
  ['Café culture is naïve here.', 'Café'],
  ['Café culture is naïve here.', 'é culture'],
  ['a_b a-b a b', 'a'],
  ['a_b a-b a b', 'b'],
  ['x1 1x 1', '1'],
  ['Cost is $5 (approx.) today.', '$5'],
  ['Cost is $5 (approx.) today.', '(approx.)'],
  ['Cost is $5 (approx.) today.', 'approx'],
  ['What? [sic] a+b*c ^x$ {1} a|b \\n', '[sic]'],
  ['What? [sic] a+b*c ^x$ {1} a|b \\n', 'a+b*c'],
  ['What? [sic] a+b*c ^x$ {1} a|b \\n', '^x$'],
  ['What? [sic] a+b*c ^x$ {1} a|b \\n', 'a|b'],
  ['What? [sic] a+b*c ^x$ {1} a|b \\n', '\\n'],
  ['What? [sic] a+b*c ^x$ {1} a|b \\n', 'What?'],
  ['Big BIG big', 'BIG'],
  ['Big BIG big', 'big'],
  ["dont don’t don't", 'don’t'],
  ["dont don’t don't", 'don'],
  ["dont don’t don't", 't'],
  ['many exam', 'many exam'],
  ['two  spaces', 'two spaces'],
  ['line\nbreak here', 'line\nbreak'],
  ['effect on outcome', 'effect on outcome', 0],
];

/** [original, replacement] */
export const CHANGES: Array<[string, string]> = [
  ['big', 'substantial'],
  ['big effect', 'significant effect'],
  ['In my opinion', 'Our data indicate that'],
  ['because of the fact that', 'because'],
  ['in order to', 'to'],
  ['our experiment', 'the experiment'],
  ['is able to run', 'can run'],
  ['bigger', 'more substantial'],
  ['lots of people', 'many people'],
  ['many exam', 'many exams'],
  ['effect on outcome', 'effect on outcomes'],
  ['good', 'good'],
  ['', 'word'],
  ['word', ''],
  ['a  b', 'a b'],
  ['very good', 'excellent,'],
  ['shows', '“demonstrates”'],
  ['thing', 'well-known phenomenon'],
  ['The Results', 'the results'],
  ['he go', 'He goes'],
  ['stuff', '42 items'],
  ['x', '— —'],
  ['kind of', 'somewhat'],
  ['a lot of', 'The'],
  ['said', 'café-style naïveté'],
  ['one two three', 'one three two'],
  ['one\ntwo', 'one two'],
];

/** [sentence, lemma] */
export const USED_FORMS: Array<[string, string]> = [
  ['We mitigated the risk.', 'mitigate'],
  ['We mitigate risks.', 'mitigate'],
  ['Mitigating, he said.', 'mitigate'],
  ['She studies hard and studied before.', 'study'],
  ['The substance was substantial.', 'substantial'],
  ['The substance was there.', 'substantial'],
  ['“Ubiquitous,” she wrote.', 'ubiquitous'],
  ['It is UBIQUITOUS now.', 'Ubiquitous'],
  ['They argued and are arguing.', 'argue'],
  ['Boxes and wishes.', 'box'],
  ['A play was played.', 'play'],
  ['Nothing here.', 'absent'],
  ['', 'word'],
  ['well-known fact', 'know'],
  ['The café’s menu.', 'café'],
];

export const MEDIA_TYPES: Array<string | undefined> = [
  'audio/webm',
  'audio/webm;codecs=opus',
  'audio/webm; codecs=opus',
  'AUDIO/MP4',
  ' audio/ogg ',
  'audio/mpeg',
  'audio/wav',
  'audio/x-wav',
  'video/webm',
  'application/pdf',
  'audio',
  '',
  undefined,
];

// --- Validation -----------------------------------------------------------------

const long = (n: number) => 'a'.repeat(n);
const words = (n: number) => Array.from({ length: n }, (_, i) => `w${i}`);

/** Every kind of wrong a JSON value can be for a field expecting something else. */
const WRONG: unknown[] = [
  null,
  0,
  1.5,
  -1,
  'text',
  '',
  true,
  [],
  ['x'],
  {},
  [1],
];

/**
 * A valid request, then each field in turn removed and set to every kind of
 * wrong value, then the extras. The first issue's message is what the API
 * sends, so one wrong field at a time is what pins each message.
 */
function around(base: Record<string, unknown>, extras: unknown[]): unknown[] {
  const inputs: unknown[] = [base];
  for (const key of Object.keys(base)) {
    const without = { ...base };
    delete without[key];
    inputs.push(without);
    for (const wrong of WRONG) inputs.push({ ...base, [key]: wrong });
  }
  return [...inputs, ...extras];
}

const NOT_OBJECTS: unknown[] = [null, 'text', 7, true, [], [{}]];

const turnBase = {
  scenario: 'free-talk',
  history: [{ role: 'partner', text: 'Hey! How has your week been so far?' }],
  utterance: 'It was very busy, I have many exam.',
};

export const VALIDATION: Record<string, unknown[]> = {
  ProposeRequest: around({ text: 'A sentence.', option: 'academic' }, [
    ...NOT_OBJECTS,
    {},
    { text: '   ', option: 'grammar' },
    { text: 'A sentence.', option: 'summarize' },
    { text: 'A sentence.', option: 'Grammar' },
    { text: 'A sentence.', option: 'grammar', known: [] },
    {
      text: 'A sentence.',
      option: 'grammar',
      known: ['mitigate', 'ubiquitous'],
    },
    { text: 'A sentence.', option: 'grammar', known: words(200) },
    { text: 'A sentence.', option: 'grammar', known: words(201) },
    { text: 'A sentence.', option: 'grammar', known: ['ok', 5] },
    { text: 'A sentence.', option: 'grammar', known: [null] },
    { text: 'A sentence.', option: 'grammar', known: 'mitigate' },
    { text: 'A sentence.', option: 'grammar', known: null },
    { text: 'A sentence.', option: 'grammar', extra: 'ignored', id: 7 },
    { text: 5, option: 'nope' },
    { option: 'nope' },
  ]),

  CardRequest: [
    ...around(
      { kind: 'suggestion', sessionId: 's-1', suggestionId: 'g-1' },
      [],
    ),
    ...around(
      { kind: 'lookup', sessionId: 's-1', sentenceIndex: 0, word: 'results' },
      [
        { kind: 'lookup', sessionId: 's-1', sentenceIndex: 2, word: '' },
        { kind: 'lookup', sessionId: 's-1', sentenceIndex: -3, word: 'x' },
        { kind: 'lookup', sessionId: 's-1', sentenceIndex: 1e20, word: 'x' },
        { kind: 'lookup', sessionId: 's-1', sentenceIndex: '0', word: 'x' },
        {
          kind: 'lookup',
          sessionId: '',
          sentenceIndex: 0,
          word: 'x',
          extra: 1,
        },
      ],
    ),
    ...NOT_OBJECTS,
    {},
    { kind: 'banana' },
    { kind: 'Lookup', sessionId: 's-1', sentenceIndex: 0, word: 'x' },
    { sessionId: 's-1', suggestionId: 'g-1' },
  ],

  ConverseRequest: around(turnBase, [
    ...NOT_OBJECTS,
    {},
    { ...turnBase, scenario: 'job-interview' },
    { ...turnBase, scenario: 'word-drill', word: 'mitigate' },
    { ...turnBase, utterance: '  ' },
    { ...turnBase, utterance: '  padded on both sides \n' },
    { ...turnBase, utterance: long(1000) },
    { ...turnBase, utterance: long(1001) },
    { ...turnBase, utterance: ` ${long(1000)} ` },
    { ...turnBase, utterance: '😀'.repeat(500) },
    { ...turnBase, utterance: '😀'.repeat(501) },
    { ...turnBase, history: [] },
    {
      ...turnBase,
      history: Array.from({ length: 12 }, () => ({
        role: 'learner',
        text: 'x',
      })),
    },
    {
      ...turnBase,
      history: Array.from({ length: 13 }, () => ({
        role: 'learner',
        text: 'x',
      })),
    },
    { ...turnBase, history: [{ role: 'teacher', text: 'x' }] },
    { ...turnBase, history: [{ role: 'partner', text: '' }] },
    { ...turnBase, history: [{ role: 'partner', text: ' ' }] },
    { ...turnBase, history: [{ role: 'partner', text: long(1001) }] },
    { ...turnBase, history: [{ role: 'partner' }] },
    { ...turnBase, history: [{ text: 'x' }] },
    { ...turnBase, history: [{ role: 'partner', text: 'ok' }, null] },
    { ...turnBase, history: [{ role: 'partner', text: 'ok' }, 'x'] },
    { ...turnBase, history: [{ role: 'partner', text: 'ok', extra: 1 }] },
    { ...turnBase, known: words(3) },
    { ...turnBase, known: words(201) },
    { ...turnBase, known: [1] },
    { ...turnBase, word: 'mitigate' },
    { ...turnBase, word: '  mitigate  ' },
    { ...turnBase, word: '' },
    { ...turnBase, word: '   ' },
    { ...turnBase, word: long(48) },
    { ...turnBase, word: long(49) },
    { ...turnBase, word: null },
    { ...turnBase, word: 5 },
    { scenario: 'nope', history: 'nope', utterance: 5 },
  ]),

  SessionWordRequest: around({ scenario: 'seminar', known: ['mitigate'] }, [
    ...NOT_OBJECTS,
    {},
    { scenario: 'seminar', known: [] },
    { scenario: 'seminar', known: words(200) },
    { scenario: 'seminar', known: words(201) },
    { scenario: 'seminar', known: ['a', null] },
  ]),

  LessonWordRequest: around({ unit: 1, known: [] }, [
    ...NOT_OBJECTS,
    {},
    { unit: 7, known: ['mitigate'] },
    { unit: 8, known: [] },
    { unit: 0, known: [] },
    { unit: 2.5, known: [] },
    { unit: '1', known: [] },
    { unit: 1e20, known: [] },
    { unit: -1e20, known: [] },
    { unit: 3, known: words(201) },
  ]),

  LessonFeedbackRequest: around(
    {
      unit: 1,
      promptId: 'u1-01',
      answer: 'I build bots. They help shops.',
      word: null,
    },
    [
      ...NOT_OBJECTS,
      {},
      { unit: 2, promptId: 'u2-01', answer: 'Yes.', word: 'mitigate' },
      { unit: 2, promptId: '', answer: 'Yes.', word: '' },
      { unit: 9, promptId: 'u1-01', answer: 'Yes.', word: null },
      { unit: 1, promptId: 'u1-01', answer: '   ', word: null },
      { unit: 1, promptId: 'u1-01', answer: '  trimmed  ', word: null },
      { unit: 1, promptId: 'u1-01', answer: long(3000), word: null },
      { unit: 1, promptId: 'u1-01', answer: long(3001), word: null },
      {
        unit: 1,
        promptId: 'u1-01',
        answer: 'Yes.',
        word: null,
        known: words(2),
      },
      {
        unit: 1,
        promptId: 'u1-01',
        answer: 'Yes.',
        word: null,
        known: words(201),
      },
      { unit: 1, promptId: 'u1-01', answer: 'Yes.' },
      { unit: 1, promptId: 'u1-01', answer: 'Yes.', word: 5 },
    ],
  ),

  SpeakWord: [
    'ubiquitous',
    'Ubiquitous',
    'naïve',
    'café',
    "don't",
    'don’t',
    'well-known',
    'cafe\u0301',
    '日本語',
    'a',
    long(48),
    long(49),
    '😀'.repeat(24),
    '😀'.repeat(25),
    '',
    ' ',
    'two words',
    'word1',
    'word!',
    'read this whole thing',
    '-',
    "'",
    'a_b',
    'a.b',
    ' padded ',
  ],

  SpeakReply: around({ text: 'Oh no, how many are left?' }, [
    ...NOT_OBJECTS,
    {},
    { text: '   ' },
    { text: '  trimmed  ' },
    { text: long(1500) },
    { text: long(1501) },
    { text: ` ${long(1500)} ` },
  ]),

  TelemetryEvent: around({ event: 'word_recalled' }, [
    ...NOT_OBJECTS,
    {},
    { event: 'made_up' },
    { event: 'suggestion_accepted', extra: true },
  ]),
};
