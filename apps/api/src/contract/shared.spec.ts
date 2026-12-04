import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import type { ZodType } from 'zod';
import {
  CardRequest,
  ConverseRequest,
  LessonFeedbackRequest,
  LessonWordRequest,
  MAX_SENTENCES,
  ProposeRequest,
  SessionWordRequest,
  SpeakReply,
  SpeakWord,
  TelemetryEvent,
  UNITS,
  findUsedForm,
  isAudioMediaType,
  locateSpan,
  splitSentences,
  wordsToTeach,
} from '@auto-learn/shared';
import {
  CHANGES,
  MEDIA_TYPES,
  SENTENCE_TEXTS,
  SPANS,
  USED_FORMS,
  VALIDATION,
} from './shared-cases';

/**
 * Records what `@auto-learn/shared` answers for every input in
 * `shared-cases.ts`, and holds those answers to `contract/shared.json`.
 *
 * The Go port carries its own copy of this logic, and that file is what its
 * copy is tested against. Re-record after an intended change:
 *
 *   UPDATE_CONTRACT=1 pnpm --filter api test:jest shared
 */
const FIXTURES = resolve(__dirname, '../../../../contract/shared.json');

const SCHEMAS: Record<string, ZodType> = {
  ProposeRequest,
  CardRequest,
  ConverseRequest,
  SessionWordRequest,
  LessonWordRequest,
  LessonFeedbackRequest,
  SpeakWord,
  SpeakReply,
  TelemetryEvent,
};

function record() {
  return {
    maxSentences: MAX_SENTENCES,
    units: UNITS,
    splitSentences: SENTENCE_TEXTS.map((text) => ({
      text,
      sentences: splitSentences(text),
    })),
    locateSpan: SPANS.map(([sentence, original, fromIndex]) => ({
      sentence,
      original,
      fromIndex: fromIndex ?? 0,
      span: locateSpan(sentence, original, fromIndex),
    })),
    wordsToTeach: CHANGES.map(([original, replacement]) => ({
      original,
      replacement,
      words: wordsToTeach(original, replacement),
    })),
    findUsedForm: USED_FORMS.map(([sentence, lemma]) => ({
      sentence,
      lemma,
      form: findUsedForm(sentence, lemma),
    })),
    isAudioMediaType: MEDIA_TYPES.map((value) => ({
      // JSON has no undefined; null stands for a missing content type.
      value: value ?? null,
      audio: isAudioMediaType(value),
    })),
    validation: Object.fromEntries(
      Object.entries(VALIDATION).map(([schema, inputs]) => [
        schema,
        inputs.map((input) => {
          const result = SCHEMAS[schema].safeParse(input);
          return result.success
            ? { input, value: result.data }
            : // The first issue's message is what the API sends.
              { input, message: result.error.issues[0]?.message };
        }),
      ]),
    ),
  };
}

describe('shared logic contract', () => {
  it('answers every recorded input the way the record says', () => {
    // Round-tripped, so `undefined` compares as the file stores it.
    const recorded = JSON.parse(JSON.stringify(record())) as unknown;

    if (process.env.UPDATE_CONTRACT) {
      mkdirSync(dirname(FIXTURES), { recursive: true });
      writeFileSync(FIXTURES, `${JSON.stringify(recorded, null, 1)}\n`);
      return;
    }

    expect(existsSync(FIXTURES)).toBe(true);
    expect(recorded).toEqual(JSON.parse(readFileSync(FIXTURES, 'utf8')));
  });

  it('has a schema for every set of validation inputs', () => {
    expect(Object.keys(VALIDATION).sort()).toEqual(Object.keys(SCHEMAS).sort());
  });
});
