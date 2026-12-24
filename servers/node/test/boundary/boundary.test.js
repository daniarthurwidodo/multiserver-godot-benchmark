import assert from 'node:assert/strict';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { test } from 'node:test';

const NODE_ROOT = fileURLToPath(new URL('../..', import.meta.url));
const SOURCE_DIR = path.join(NODE_ROOT, 'src');
const TEST_DIR = path.join(NODE_ROOT, 'test');
const IMPORT_PATTERN = /(?:import|export)\s[^'"]*?from\s*['"]([^'"]+)['"]|import\s*\(\s*['"]([^'"]+)['"]\s*\)|import\s*['"]([^'"]+)['"]/g;

// Each module can import only the modules in its list, plus the shared base.
const ALLOWED_MODULES = {
  app: ['transport', 'session', 'matchmaking', 'match', 'games'],
  transport: [],
  session: ['transport'],
  matchmaking: ['session', 'match'],
  match: [],
  games: ['match'],
};
const SHARED_BASE = ['protocol', 'metrics', 'applog'];

/** Returns the module that an import points to, or null when it points outside src. */
function targetModule({ file, specifier }) {
  if (!specifier.startsWith('.')) return null;
  const relative = path.relative(SOURCE_DIR, path.resolve(path.dirname(file), specifier));
  if (relative.startsWith('..')) return null;
  return relative.split(path.sep)[0];
}

function importSpecifiers(source) {
  return [...source.matchAll(IMPORT_PATTERN)].map((match) => match[1] ?? match[2] ?? match[3]);
}

/** Returns one message for each import that breaks the rules. `owner` is the module of the file. */
function findForbiddenImports({ file, owner, source }) {
  const allowed = ALLOWED_MODULES[owner] ?? [];
  const problems = [];
  for (const specifier of importSpecifiers(source)) {
    const target = targetModule({ file, specifier });
    const isAllowed = target === null || target === owner || SHARED_BASE.includes(target) || allowed.includes(target);
    if (!isAllowed) problems.push(`module "${owner}" must not import module "${target}" (${specifier})`);
  }
  return problems;
}

function listFiles(directory) {
  return readdirSync(directory).flatMap((name) => {
    const full = path.join(directory, name);
    return statSync(full).isDirectory() ? listFiles(full) : [full];
  });
}

function checkDirectory({ directory, owner }) {
  const problems = [];
  for (const file of listFiles(directory).filter((name) => name.endsWith('.js'))) {
    const source = readFileSync(file, 'utf8');
    problems.push(...findForbiddenImports({ file, owner, source }).map((text) => `${file}: ${text}`));
  }
  return problems;
}

test('every folder in src is a known module or part of the shared base', () => {
  for (const name of readdirSync(SOURCE_DIR)) {
    assert.ok(name in ALLOWED_MODULES || SHARED_BASE.includes(name), `module "${name}" is not in the boundary table`);
  }
});

test('the modules import only the modules that the table allows', () => {
  const problems = [];
  for (const owner of Object.keys(ALLOWED_MODULES)) {
    problems.push(...checkDirectory({ directory: path.join(SOURCE_DIR, owner), owner }));
    problems.push(...checkDirectory({ directory: path.join(TEST_DIR, owner), owner }));
  }
  assert.deepEqual(problems, []);
});

test('the shared base imports no module', () => {
  const problems = [];
  for (const owner of SHARED_BASE) {
    problems.push(...checkDirectory({ directory: path.join(SOURCE_DIR, owner), owner }));
  }
  assert.deepEqual(problems, []);
});

test('the check finds a forbidden import', () => {
  const file = path.join(SOURCE_DIR, 'games', 'cheat.js');
  const forbidden = [
    "import { SessionManager } from '../session/manager.js';",
    "export { Matchmaker } from '../matchmaking/matchmaking.js';",
    "const loaded = await import('../transport/udp.js');",
    "import '../app/app.js';",
  ];
  for (const source of forbidden) {
    assert.equal(findForbiddenImports({ file, owner: 'games', source }).length, 1, source);
  }
});

test('the check allows the imports in the table', () => {
  const file = path.join(SOURCE_DIR, 'games', 'fine.js');
  const source = "import { Match } from '../match/match.js';\nimport { MessageType } from '../protocol/constants.js';\nimport fs from 'node:fs';";
  assert.deepEqual(findForbiddenImports({ file, owner: 'games', source }), []);
});
