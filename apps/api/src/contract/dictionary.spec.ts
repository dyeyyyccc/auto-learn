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

async function record() {
  const lookupWordAnswers: { word: string; entry: unknown }[] = [];
  for (const word of WORDS) {
    lookupWordAnswers.push({ word, entry: await lookupWord(word) });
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
    const answers = await record();

    if (process.env.UPDATE_CONTRACT === '1' || !existsSync(FIXTURES)) {
      mkdirSync(dirname(FIXTURES), { recursive: true });
      writeFileSync(FIXTURES, `${JSON.stringify(answers, null, 2)}\n`);
    }

    const recorded: unknown = JSON.parse(readFileSync(FIXTURES, 'utf8'));
    expect(JSON.parse(JSON.stringify(answers))).toEqual(recorded);
  });
});
