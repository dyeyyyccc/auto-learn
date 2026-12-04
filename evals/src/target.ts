import { z } from 'zod';
import { ModelCard, ModelProposal } from '@auto-learn/shared';
import type { RawUsage } from './cost';

/**
 * Where the model calls under test are made when `--target` is set.
 *
 * By default a suite makes the call itself, importing the prompt and the
 * settings from `apps/api`. That scores the TypeScript API's calls and says
 * nothing about another implementation of them: `apps/api-go` has its own
 * copy of every prompt and writes its own requests, and the evals are the
 * only thing that can say whether the model answers those as well.
 *
 * A target is a server that makes the call its own way and returns what the
 * model wrote. `apps/api-go/cmd/eval-target` is one. It cannot be the API
 * itself: the API withholds exactly what these suites score.
 *
 * The scorers and the judge are unchanged and still run here. Only the call
 * moves.
 */

const Usage = z.object({
  inputTokens: z.number(),
  cachedInputTokens: z.number(),
  outputTokens: z.number(),
});

const ProposeAnswer = z.object({
  /** As the target split the text, which is what its model was shown. */
  sentences: z.array(z.string()),
  proposal: ModelProposal,
  usage: Usage,
});

const CardAnswer = z.object({ card: ModelCard, usage: Usage });

/** The target's usage, in the shape the price table reads. */
const priced = (usage: z.infer<typeof Usage>): RawUsage => ({
  inputTokens: usage.inputTokens,
  outputTokens: usage.outputTokens,
  inputTokenDetails: { cacheReadTokens: usage.cachedInputTokens },
});

async function call<Schema extends z.ZodType>(
  target: string,
  path: string,
  body: unknown,
  schema: Schema,
): Promise<z.infer<Schema>> {
  const response = await fetch(`${target.replace(/\/+$/, '')}${path}`, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify(body),
  });

  const text = await response.text();
  if (!response.ok) {
    let message = text;
    try {
      message = (JSON.parse(text) as { message?: string }).message ?? text;
    } catch {
      // Not JSON: the raw body is the best account there is.
    }
    throw new Error(`target answered ${response.status}: ${message}`);
  }

  // Parsed with the product's own schema: a target that returns something
  // the API would have rejected has failed the case, not passed it.
  return schema.parse(JSON.parse(text));
}

export async function proposeViaTarget(
  target: string,
  request: { text: string; option: string; known?: string[] },
) {
  const answer = await call(target, '/propose', request, ProposeAnswer);
  return { ...answer, usage: priced(answer.usage) };
}

export async function cardViaTarget(
  target: string,
  request: {
    word: string;
    sentence: string;
    reason: string | null;
    senses: unknown[];
    synonyms: string[];
  },
) {
  const answer = await call(target, '/card', request, CardAnswer);
  return { ...answer, usage: priced(answer.usage) };
}
