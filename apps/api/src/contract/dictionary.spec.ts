import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { pickPronunciation } from '../dictionary/phonetics';
import { lookupWord } from '../dictionary/wordnet';
import { PHONETICS, WORDS } from './dictionary-cases';

/**
 * Records what the dictionary answers for every input in
 * `dictionary-cases.ts`, and holds those answers to `contract/dictionary.json`.
 *
 * The Go port reads WordNet with its own code, and that file is what its
 * reader is tested against. Re-record after an intended change:
 *
 *   UPDATE_CONTRACT=1 pnpm --filter api test:jest dictionary
 */
const FIXTURES = resolve(__dirname, '../../../../contract/dictionary.json');

interface Recorded {
  lookupWord: { word: string; entry: unknown }[];
  pickPronunciation: unknown[];
}

/**
 * wordpos reads WordNet's four files at once and lists a word's parts of
 * speech in the order the reads finish. The file needing the fewest reads
 * nearly always finishes first, and that is the order recorded, but on a busy
 * machine another order can win. So a lookup that differs from the record is
 * asked again a few times before it counts as a difference.
 */
const ATTEMPTS = 5;

async function lookup(word: string, expected?: unknown): Promise<unknown> {
  let entry: unknown = null;
  for (let attempt = 0; attempt < ATTEMPTS; attempt++) {
    entry = JSON.parse(JSON.stringify(await lookupWord(word)));
    if (expected === undefined) break;
    if (JSON.stringify(entry) === JSON.stringify(expected)) break;
  }
  return entry;
}

async function record(previous?: Recorded) {
  const expected = new Map(
    previous?.lookupWord.map((answer) => [answer.word, answer.entry]),
  );
  const lookupWordAnswers: { word: string; entry: unknown }[] = [];
  for (const word of WORDS) {
    lookupWordAnswers.push({
      word,
      entry: await lookup(word, expected.get(word)),
    });
  }

  return {
    lookupWord: lookupWordAnswers,
    pickPronunciation: PHONETICS.map((entries) => ({
      entries,
      pronunciation: pickPronunciation(entries),
    })),
  };
}

describe('the dictionary contract', () => {
  it('answers as recorded in contract/dictionary.json', async () => {
    const update = process.env.UPDATE_CONTRACT === '1' || !existsSync(FIXTURES);
    if (update) {
      mkdirSync(dirname(FIXTURES), { recursive: true });
      writeFileSync(FIXTURES, `${JSON.stringify(await record(), null, 2)}\n`);
    }

    const recorded = JSON.parse(readFileSync(FIXTURES, 'utf8')) as Recorded;
    const answers = await record(recorded);
    expect(JSON.parse(JSON.stringify(answers))).toEqual(recorded);
  });
});
