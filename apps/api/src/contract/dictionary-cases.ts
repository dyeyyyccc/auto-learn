import type { PhoneticSource } from '../dictionary/phonetics';

/**
 * Words whose WordNet entry is recorded for the Go port to match.
 *
 * None of them is a word where two parts of speech take the same number of
 * reads: wordpos reads its four files at once, so for those the order of the
 * senses is a race, and a recorded race is a test that fails on a slow day.
 */
export const WORDS = [
  // The words the card evals use.
  'address',
  'corroborate',
  'elucidate',
  'leverage',
  'mitigate',
  'robust',
  'salient',
  'significant',
  'substantial',
  // Several parts of speech, and more senses than the cap.
  'run',
  'set',
  'well',
  'light',
  'sound',
  'close',
  'round',
  'back',
  'like',
  'even',
  'right',
  'open',
  // Entries with data lines longer than one 512-byte read.
  'about',
  'account',
  'act',
  'american',
  'age',
  'air',
  // Adjective satellites, adverbs, and one part of speech only.
  'sturdy',
  'ubiquitous',
  'obfuscate',
  'quickly',
  'happily',
  'be',
  'good',
  // Spellings that are not plain letters.
  'mother-in-law',
  "o'clock",
  'a.d.',
  "'tween",
  "'hood",
  'a',
  'i',
  // A spread across the alphabet.
  'agouti',
  'anthurium',
  'audiometric',
  'brasilia',
  'carbamide',
  'choleric',
  'concede',
  'crispy',
  'deify',
  'displease',
  'everywhere',
  'gangrenous',
  'grouchy',
  'ichthyology',
  'mailer',
  'multiple',
  'osaka',
  'placating',
  'radially',
  'reticent',
  'saprophyte',
  'smut',
  'thirdly',
  'trophic',
  'wing-shaped',
  // How the word is written does not matter; what is looked up does.
  'Address',
  'ROBUST',
  'ice cream',
  'ice  \t cream',
  'ice_cream',
  // Not in WordNet.
  '',
  ' ',
  'zzyzx',
  'qq',
  'addres',
  'address ',
  'the',
  'naïve',
  'constructor',
  '__proto__',
  '日本',
];

/**
 * Free Dictionary payloads, trimmed from real responses, and the shapes around
 * them that the reader has to survive.
 */
export const PHONETICS: PhoneticSource[][] = [
  // No top-level `phonetic`: the IPA exists only inside `phonetics[]`.
  [
    {
      phonetics: [
        {
          audio:
            'https://api.dictionaryapi.dev/media/pronunciations/en/ubiquitous-au.mp3',
        },
        {
          text: '/juːˈbɪk.wə.təs/',
          audio:
            'https://api.dictionaryapi.dev/media/pronunciations/en/ubiquitous-uk.mp3',
        },
      ],
    },
  ],
  // The first variant carries an empty-string `audio`, not a missing key.
  [
    {
      phonetic: '/ˈɒbfəskeɪt/',
      phonetics: [
        { text: '/ˈɒbfəskeɪt/', audio: '' },
        {
          text: '/ˈɑːbfəskeɪt/',
          audio:
            'https://api.dictionaryapi.dev/media/pronunciations/en/obfuscate-us.mp3',
        },
      ],
    },
  ],
  // Accent preference: US, then UK, then Australian, whatever the order.
  [
    {
      phonetics: [
        { text: '/au/', audio: 'https://example.com/word-au.mp3' },
        { text: '/uk/', audio: 'https://example.com/word-uk.mp3' },
        { text: '/us/', audio: 'https://example.com/word-us.mp3' },
      ],
    },
  ],
  [
    {
      phonetics: [{ text: '/au/', audio: 'https://example.com/word-au.mp3' }],
    },
    {
      phonetics: [{ text: '/uk/', audio: 'https://example.com/word-uk.mp3' }],
    },
  ],
  // No known accent: the first playable one.
  [
    {
      phonetic: '/top/',
      phonetics: [
        { text: '/silent/' },
        { audio: 'https://example.com/one.mp3' },
        { text: '/two/', audio: 'https://example.com/two.mp3' },
      ],
    },
  ],
  // The chosen clip has no text, so the IPA falls back past it.
  [
    {
      phonetics: [
        { text: '/first/' },
        { audio: 'https://example.com/word-us.mp3' },
      ],
    },
  ],
  [
    { phonetics: [{ audio: 'https://example.com/word-us.mp3' }] },
    { phonetic: '  /second entry/  ' },
  ],
  // Addresses a deployed https page cannot play as written.
  [{ phonetics: [{ audio: '//ssl.gstatic.com/dictionary/lead.mp3' }] }],
  [{ phonetics: [{ audio: 'http://ssl.gstatic.com/dictionary/lead.mp3' }] }],
  [{ phonetics: [{ audio: 'HTTP://ssl.gstatic.com/dictionary/lead.mp3' }] }],
  [{ phonetics: [{ audio: '  https://example.com/padded.mp3  ' }] }],
  [{ phonetics: [{ audio: 'ftp://example.com/x.mp3' }] }],
  [{ phonetics: [{ audio: 'HTTPS://example.com/x.mp3' }] }],
  [{ phonetics: [{ audio: 'example.com/x.mp3' }] }],
  // Text that is only whitespace is no text.
  [
    {
      phonetic: '   ',
      phonetics: [
        { text: '  ', audio: 'https://example.com/a.mp3' },
        { text: ' /later/ ' },
      ],
    },
  ],
  // Nothing recorded, and nothing at all.
  [{ phonetic: '/ˈɒbfəskeɪt/', phonetics: [{ audio: '' }] }],
  [{ phonetics: [] }],
  [{}],
  [],
];
