import { existsSync, readFileSync, readdirSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';

/**
 * Keeps README.md's Reference section and llms.txt honest.
 *
 * Not an eval: it calls no model and reads only files. It lives here because
 * this is the one workspace that already reaches across the repository and
 * runs under `pnpm test` with Node types.
 */

const ROOT = join(dirname(fileURLToPath(import.meta.url)), '..', '..');
const read = (path: string) => readFileSync(join(ROOT, path), 'utf8');

/** Where the code that reads environment variables lives. */
const SOURCE_DIRS = ['apps/api/src', 'apps/web', 'packages/shared/src', 'evals/src'];
const SKIP_DIRS = new Set(['node_modules', '.next', 'dist', 'coverage', 'test-results']);
const SOURCE_FILE = /\.(ts|tsx|mts|mjs|js)$/;
const TEST_FILE = /\.(spec|test)\.tsx?$/;

/** Set by the platform or the test runner, not by anyone configuring auto-learn. */
const NOT_CONFIGURATION = new Set(['NODE_ENV', 'CI']);

/** The repository's own GitHub URLs, which llms.txt uses so agents can fetch them. */
const REPO_URL = /^https:\/\/(?:github\.com\/dyeyyyccc\/auto-learn\/blob\/main|raw\.githubusercontent\.com\/dyeyyyccc\/auto-learn\/main)\/(.+)$/;

function sourceFiles(dir: string): string[] {
  const full = join(ROOT, dir);
  if (!existsSync(full)) return [];
  return readdirSync(full, { withFileTypes: true }).flatMap((entry) => {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) return SKIP_DIRS.has(entry.name) ? [] : sourceFiles(path);
    return SOURCE_FILE.test(entry.name) && !TEST_FILE.test(entry.name) ? [path] : [];
  });
}

/** Every `process.env.NAME` and `process.env['NAME']` in non-test source. */
function variablesReadByCode(): Map<string, string> {
  const found = new Map<string, string>();
  for (const dir of SOURCE_DIRS) {
    for (const file of sourceFiles(dir)) {
      const pattern = /process\.env(?:\.([A-Z][A-Z0-9_]*)|\[\s*['"]([A-Z][A-Z0-9_]*)['"]\s*\])/g;
      for (const match of read(file).matchAll(pattern)) {
        const name = match[1] ?? match[2]!;
        if (!NOT_CONFIGURATION.has(name) && !found.has(name)) found.set(name, file);
      }
    }
  }
  return found;
}

/** Keys in the committed env templates and the Render blueprint, commented-out ones included. */
function variablesInTemplates(): Map<string, string> {
  const found = new Map<string, string>();
  for (const file of ['apps/api/.env.example', 'apps/web/.env.example']) {
    for (const match of read(file).matchAll(/^#?\s*([A-Z][A-Z0-9_]*)=/gm)) {
      found.set(match[1]!, file);
    }
  }
  for (const match of read('render.yaml').matchAll(/-\s*key:\s*([A-Z][A-Z0-9_]*)/g)) {
    found.set(match[1]!, 'render.yaml');
  }
  return found;
}

/** Markdown with fenced code blocks removed, so examples are not read as links or headings. */
const prose = (markdown: string) => markdown.replace(/^```[\s\S]*?^```/gm, '');

/** The anchors GitHub generates for a Markdown file's headings, plus explicit `<a id>`s. */
function anchors(markdown: string): Set<string> {
  const seen = new Map<string, number>();
  const result = new Set<string>();
  for (const [, heading] of prose(markdown).matchAll(/^#{1,6}\s+(.+?)\s*#*\s*$/gm)) {
    const base = heading!
      .toLowerCase()
      .replace(/<[^>]+>/g, '')
      .replace(/[^\p{L}\p{N}\s_-]/gu, '')
      .replace(/\s/g, '-');
    const count = seen.get(base) ?? 0;
    seen.set(base, count + 1);
    result.add(count === 0 ? base : `${base}-${count}`);
  }
  for (const [, id] of markdown.matchAll(/<a\s+(?:id|name)="([^"]+)"/g)) result.add(id!);
  return result;
}

function links(markdown: string): string[] {
  return [...prose(markdown).matchAll(/\]\(([^)\s]+)\)/g)].map((match) => match[1]!);
}

/** Why a link from `from` does not resolve, or null when it does. */
function brokenLink(from: string, target: string): string | null {
  let path: string;
  const repo = REPO_URL.exec(target);
  if (repo) path = repo[1]!;
  else if (/^[a-z]+:/i.test(target)) return null;
  else path = target.startsWith('#') ? from + target : join(dirname(from), target);

  const [file, anchor] = path.split('#') as [string, string | undefined];
  if (!existsSync(join(ROOT, file))) return `${target}: no file ${file}`;
  if (anchor && !anchors(read(file)).has(anchor)) {
    return `${target}: no heading #${anchor} in ${file}`;
  }
  return null;
}

describe('README.md reference', () => {
  const readme = read('README.md');
  const reference = readme.slice(readme.indexOf('\n## Reference'), readme.indexOf('\n## Project'));
  /** Names that start a table row, so a passing mention elsewhere does not count. */
  const documented = new Set(
    [...reference.matchAll(/^\|\s*`([A-Z][A-Z0-9_]*)`\s*\|/gm)].map((match) => match[1]!),
  );

  it('has a Reference section', () => {
    expect(reference.length).toBeGreaterThan(100);
  });

  it('lists every environment variable the code reads', () => {
    const missing = [...variablesReadByCode()]
      .filter(([name]) => !documented.has(name))
      .map(([name, file]) => `${name} (read in ${file})`);
    expect(missing).toEqual([]);
  });

  it('lists every variable in the env templates and render.yaml', () => {
    const missing = [...variablesInTemplates()]
      .filter(([name]) => !documented.has(name))
      .map(([name, file]) => `${name} (in ${file})`);
    expect(missing).toEqual([]);
  });
});

describe('documentation links', () => {
  const files = [
    'README.md',
    'llms.txt',
    'apps/api/README.md',
    'apps/web/README.md',
    'evals/README.md',
    'docs/deploy.md',
  ];

  it.each(files)('every relative link and anchor in %s resolves', (file: string) => {
    const broken = links(read(file))
      .map((target) => brokenLink(file, target))
      .filter((reason) => reason !== null);
    expect(broken).toEqual([]);
  });
});
