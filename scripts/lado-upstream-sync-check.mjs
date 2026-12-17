// LADO fork (#184): checks that a PR which changes or adds a shared (not
// LADO-only) file records itself in docs/LJY-PRD/upstream-sync.md — a row of
// one of the two shared-file tables with this PR's number in its PR column,
// and a feature checklist row with this PR's number. It reads only the PR's
// git history and the repository; it never fetches.
//
//   node scripts/lado-upstream-sync-check.mjs --pr <N> --base <rev> --head <rev>
//   node scripts/lado-upstream-sync-check.mjs --event "$GITHUB_EVENT_PATH"
//
// Exit codes: 0 passed or exempt, 1 the document misses something, 2 usage
// or git error.
import { execFileSync } from 'node:child_process';
import { appendFileSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';
import { parseArgs } from 'node:util';

export const DOC_PATH = 'docs/LJY-PRD/upstream-sync.md';
// The fork's first commit (Merge pull request #1). Every fork commit since
// contains it; no upstream commit can.
export const FORK_ROOT = '652f5597b0f5be1bb05794431c224b7a89fe3979';
export const MODIFIED_TABLE = '포크가 고친 upstream 파일';
export const ADDED_TABLE = '포크가 더한 lado 접두어 없는 파일';
export const CHECKLIST_TABLE = '점검표';
const EXEMPT_LINE = /^[ \t]*upstream-sync-check:[ \t]*no-feature-row(?:[ \t]+(.*))?$/m;
const EXEMPT_REASON_MIN = 5;

// The rule of upstream-sync.md "만든 방법": a path segment starting with lado
// (any case), docs/LJY-PRD/, LADO*.md, migrations_lado/.
const LADO_ONLY = [/(^|\/)lado[^/]*(\/|$)/i, /^docs\/LJY-PRD\//, /(^|\/)LADO[^/]*\.md$/, /migrations_lado\//];

export function isLadoOnly(file) {
  return LADO_ONLY.some(rule => rule.test(file));
}

// Generated files take upstream's side and are regenerated at a sync (R2);
// their sources are checked on their own.
const GENERATED = new Set([
  'backend/internal/httpd/apispec/openapi.yaml',
  'frontend/src/api/schema.ts',
  'frontend/src/main/tray-catalog.generated.ts',
]);

export function isGenerated(file) {
  return GENERATED.has(file) || file.startsWith('backend/internal/storage/sqlite/gen/');
}

// prHas reports whether a PR cell names #n, not a longer number starting
// with n (#18 is not in "#183").
export function prHas(cell, n) {
  return new RegExp(`#${n}(?![0-9])`).test(cell);
}

export function globToRegExp(pattern) {
  let source = '';
  for (let i = 0; i < pattern.length; i += 1) {
    const char = pattern[i];
    if (char === '*') {
      if (pattern[i + 1] === '*') {
        source += '.*';
        i += 1;
      } else {
        source += '[^/]*';
      }
    } else {
      source += char.replace(/[.+?^${}()|[\]\\]/g, '\\$&');
    }
  }
  return new RegExp(`^${source}$`);
}

export function pathMatches(pattern, file) {
  return pattern.includes('*') ? globToRegExp(pattern).test(file) : pattern === file;
}

// splitRow splits a Markdown table row on | that is not escaped as \|.
export function splitRow(line) {
  const cells = [];
  let cell = '';
  for (let i = 0; i < line.length; i += 1) {
    if (line[i] === '\\' && line[i + 1] === '|') {
      cell += '|';
      i += 1;
    } else if (line[i] === '|') {
      cells.push(cell);
      cell = '';
    } else {
      cell += line[i];
    }
  }
  cells.push(cell);
  const trimmed = cells.map(value => value.trim());
  if (line.trimStart().startsWith('|')) trimmed.shift();
  if (line.trimEnd().endsWith('|') && !line.trimEnd().endsWith('\\|')) trimmed.pop();
  return trimmed;
}

// findTable returns the first table under the heading whose text starts with
// prefix, before the next heading of level 2 or 3.
function findTable(lines, level, prefix) {
  const start = lines.findIndex(line => line.startsWith(`${level} ${prefix}`));
  if (start < 0) return null;
  let i = start + 1;
  while (i < lines.length && !lines[i].startsWith('|')) {
    if (/^#{2,3} /.test(lines[i])) return null;
    i += 1;
  }
  const block = [];
  while (i < lines.length && lines[i].startsWith('|')) {
    block.push(lines[i]);
    i += 1;
  }
  if (block.length < 2) return null;
  return { header: splitRow(block[0]), rows: block.slice(2).map(splitRow) };
}

function firstBacktick(cell) {
  const match = /`([^`]+)`/.exec(cell ?? '');
  return match ? match[1] : null;
}

// parseDoc reads the two shared-file tables, the feature checklist and the
// pinned upstream commit. missing names each table it could not read.
export function parseDoc(markdown) {
  const lines = markdown.split(/\r?\n/);
  const missing = [];
  const shared = (title) => {
    const table = findTable(lines, '###', title);
    const prColumn = table ? table.header.findIndex(cell => cell.includes('PR')) : -1;
    if (!table || prColumn < 0) {
      missing.push(title);
      return [];
    }
    return table.rows
      .map(row => ({ table: title, pattern: firstBacktick(row[0]), prs: row[prColumn] ?? '' }))
      .filter(row => row.pattern);
  };
  const modified = shared(MODIFIED_TABLE);
  const added = shared(ADDED_TABLE);
  let checklist = [];
  const table = findTable(lines, '###', CHECKLIST_TABLE);
  const prColumn = table ? table.header.findIndex(cell => cell === 'PR') : -1;
  if (!table || prColumn < 0) {
    missing.push(CHECKLIST_TABLE);
  } else {
    checklist = table.rows
      .filter(row => /^\d+$/.test(row[0] ?? ''))
      .map(row => ({ row: Number(row[0]), prs: row[prColumn] ?? '' }));
  }
  let upstreamPin = null;
  const pins = findTable(lines, '##', '기준 커밋');
  const pinRow = pins?.rows.find(row => (row[0] ?? '').includes('병합할 upstream(고정)'));
  const sha = pinRow ? /`([0-9a-f]{7,40})`/.exec(pinRow.slice(1).join(' ')) : null;
  if (sha) upstreamPin = sha[1];
  return { modified, added, checklist, upstreamPin, missing };
}

export function exemptionOf(body) {
  const match = EXEMPT_LINE.exec(body ?? '');
  if (!match) return { line: false, reason: null };
  const reason = (match[1] ?? '').trim();
  return { line: true, reason: [...reason].length >= EXEMPT_REASON_MIN ? reason : null };
}

// evaluate decides one PR. files are {status, path} from git diff
// --name-status --no-renames; upstreamHas(path) answers true, false or null
// (cannot tell) for a path missing from both tables.
export function evaluate({ pr, files, doc, body = '', upstreamHas = () => null }) {
  const parsed = typeof doc === 'string' ? parseDoc(doc) : doc;
  const problems = [];
  const notes = [];
  if (parsed.missing.length > 0) {
    for (const title of parsed.missing) {
      problems.push({ path: null, message: `${DOC_PATH} 에서 '### ${title}' 표를 못 찾았다 — 문서 구조가 바뀌었으면 scripts/lado-upstream-sync-check.mjs 도 맞춘다` });
    }
    return { ok: false, targets: [], problems, notes };
  }
  const targets = files.filter(file => file.status !== 'D' && !isLadoOnly(file.path) && !isGenerated(file.path));
  const rows = [...parsed.modified, ...parsed.added];
  for (const file of targets) {
    const matching = rows.filter(row => pathMatches(row.pattern, file.path));
    if (matching.some(row => prHas(row.prs, pr))) continue;
    if (matching.length > 0) {
      const tables = [...new Set(matching.map(row => `'${row.table}'`))].join(', ');
      problems.push({ path: file.path, message: `${file.path}: ${tables} 표에 행(\`${matching[0].pattern}\`)이 있지만 PR 열에 #${pr} 이 없다 → 그 행의 PR 열에 #${pr} 을 더한다` });
      continue;
    }
    const has = upstreamHas(file.path);
    let where;
    if (has === true) {
      where = `'${MODIFIED_TABLE}' 표에 행을 더한다(upstream 기준 커밋에 있던 파일)`;
    } else if (has === false) {
      where = `'${ADDED_TABLE}' 표에 행을 더한다(upstream 기준 커밋에 없던 파일)`;
    } else {
      where = `upstream 에 있던 파일이면 '${MODIFIED_TABLE}' 표에, 없던 파일이면 '${ADDED_TABLE}' 표에 행을 더한다(upstream 기준 커밋으로 판정하지 못했다)`;
    }
    problems.push({ path: file.path, message: `${file.path}: 공유 파일 표에 행이 없다 → ${where}. PR 열에 #${pr} 을 적는다` });
  }
  if (targets.length > 0 && !parsed.checklist.some(row => prHas(row.prs, pr))) {
    const exemption = exemptionOf(body);
    if (exemption.reason) {
      notes.push(`기능 점검표 행은 PR 본문의 면제 줄로 건너뛴다: ${exemption.reason}`);
    } else {
      const hint = exemption.line ? ` (본문의 'upstream-sync-check: no-feature-row' 줄에 이유가 없거나 ${EXEMPT_REASON_MIN}자보다 짧아 면제하지 않았다)` : '';
      problems.push({ path: null, message: `기능 점검표(### ${CHECKLIST_TABLE})에 PR 열이 #${pr} 인 행이 없다 → 점검표에 PR 열이 #${pr} 인 행과 "행별 명령" 의 명령을 더하거나, 기능이 아닌 변경이면 PR 본문에 'upstream-sync-check: no-feature-row <이유>' 줄을 넣는다${hint}` });
    }
  }
  return { ok: problems.length === 0, targets, problems, notes };
}

// --- git and CLI ---

class UsageError extends Error {}

export function gitRunner(cwd, env = process.env) {
  const run = (args) => execFileSync('git', args, { cwd, env, encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'], maxBuffer: 64 * 1024 * 1024 });
  const ok = (args) => {
    try {
      run(args);
      return true;
    } catch (error) {
      if (error.status === 1) return false;
      throw error;
    }
  };
  const exists = (spec) => {
    try {
      run(['cat-file', '-e', spec]);
      return true;
    } catch {
      return false;
    }
  };
  return { run, ok, exists };
}

function resolveCommit(git, rev, what) {
  try {
    return git.run(['rev-parse', '--verify', '--quiet', `${rev}^{commit}`]).trim();
  } catch {
    throw new UsageError(`${what} '${rev}' 를 이 저장소에서 찾지 못했다(체크아웃이 얕으면 fetch-depth: 0 으로 받는다)`);
  }
}

// syncMerge returns the merge commit and parent that bring upstream history
// into the PR: a merge parent that is not in base and does not contain the
// fork's first commit.
export function syncMerge(git, { base, head, mergeBase, forkRoot }) {
  const merges = git.run(['rev-list', '--merges', `${mergeBase}..${head}`]).split('\n').filter(Boolean);
  let rootChecked = false;
  for (const merge of merges) {
    const parents = git.run(['rev-list', '--parents', '-n', '1', merge]).trim().split(/\s+/).slice(2);
    for (const parent of parents) {
      if (git.ok(['merge-base', '--is-ancestor', parent, base])) continue;
      if (!rootChecked) {
        if (!git.exists(`${forkRoot}^{commit}`)) {
          throw new UsageError(`포크 첫 커밋 ${forkRoot} 이 없다(체크아웃이 얕으면 fetch-depth: 0 으로 받는다)`);
        }
        rootChecked = true;
      }
      if (!git.ok(['merge-base', '--is-ancestor', forkRoot, parent])) return { merge, parent };
    }
  }
  return null;
}

export function changedFiles(git, mergeBase, head) {
  const parts = git.run(['diff', '--name-status', '--no-renames', '-z', mergeBase, head]).split('\0');
  const files = [];
  for (let i = 0; i + 1 < parts.length; i += 2) {
    if (!parts[i]) break;
    files.push({ status: parts[i][0], path: parts[i + 1] });
  }
  return files;
}

function upstreamLookup(git, doc, forkRoot) {
  let commit = null;
  if (doc.upstreamPin && git.exists(`${doc.upstreamPin}^{commit}`)) {
    commit = doc.upstreamPin;
  } else if (git.exists(`${forkRoot}^1^{commit}`)) {
    commit = git.run(['rev-parse', `${forkRoot}^1`]).trim();
  }
  if (!commit) return { commit: null, has: () => null };
  return { commit, has: (file) => git.exists(`${commit}:${file}`) };
}

function annotate(message) {
  return message.replace(/%/g, '%25').replace(/\r/g, '%0D').replace(/\n/g, '%0A');
}

const USAGE = `사용법: node scripts/lado-upstream-sync-check.mjs (--event <GITHUB_EVENT_PATH> | --pr <N> --base <rev> --head <rev>) [--body-file <파일>] [--doc <경로> | --doc-ref <rev>]`;

// run is the CLI without process globals, so tests can call it on a
// temporary repository and inject the fork's first commit.
export function run({ argv, cwd = process.cwd(), env = process.env, forkRoot = FORK_ROOT, out = console.log, err = console.error }) {
  const summary = [];
  const say = (line) => {
    out(line);
    summary.push(line);
  };
  const flush = () => {
    if (env.GITHUB_STEP_SUMMARY && summary.length > 0) {
      appendFileSync(env.GITHUB_STEP_SUMMARY, `### LADO upstream sync doc\n\n${summary.map(line => (line.startsWith('- ') ? line : `${line}\n`)).join('\n')}\n`);
    }
  };
  try {
    const { values } = parseArgs({
      args: argv,
      options: {
        event: { type: 'string' },
        pr: { type: 'string' },
        base: { type: 'string' },
        head: { type: 'string' },
        'body-file': { type: 'string' },
        doc: { type: 'string' },
        'doc-ref': { type: 'string' },
        help: { type: 'boolean' },
      },
      strict: true,
    });
    if (values.help) {
      out(USAGE);
      return 0;
    }
    let pr = null;
    let base = null;
    let head = null;
    let body = '';
    if (values.event) {
      const event = JSON.parse(readFileSync(values.event, 'utf8'));
      const pull = event.pull_request;
      if (!pull) throw new UsageError(`${values.event} 에 pull_request 가 없다`);
      pr = String(pull.number);
      base = pull.base?.sha ?? null;
      head = pull.head?.sha ?? null;
      body = pull.body ?? '';
    }
    if (values.pr) pr = values.pr;
    if (values.base) base = values.base;
    if (values.head) head = values.head;
    if (values['body-file']) body = readFileSync(values['body-file'], 'utf8');
    if (!pr || !/^[1-9][0-9]*$/.test(pr) || !base || !head) throw new UsageError(USAGE);
    if (values.doc && values['doc-ref']) throw new UsageError('--doc 와 --doc-ref 는 함께 쓰지 않는다');

    const git = gitRunner(cwd, env);
    const baseSha = resolveCommit(git, base, 'base');
    const headSha = resolveCommit(git, head, 'head');
    const mergeBase = git.run(['merge-base', baseSha, headSha]).trim();

    const sync = syncMerge(git, { base: baseSha, head: headSha, mergeBase, forkRoot });
    if (sync) {
      say(`upstream-sync 검사: PR #${pr} 는 upstream 동기화 PR 로 보고 건너뛴다 — 병합 커밋 ${sync.merge} 의 부모 ${sync.parent} 는 base 에 없고 포크 첫 커밋 ${forkRoot.slice(0, 10)} 을 품지 않는다(upstream 이력)`);
      flush();
      return 0;
    }

    let markdown;
    if (values['doc-ref']) {
      try {
        markdown = git.run(['show', `${values['doc-ref']}:${DOC_PATH}`]);
      } catch {
        throw new UsageError(`--doc-ref '${values['doc-ref']}' 에서 ${DOC_PATH} 를 읽지 못했다`);
      }
    } else {
      const docPath = path.resolve(cwd, values.doc ?? DOC_PATH);
      try {
        markdown = readFileSync(docPath, 'utf8');
      } catch {
        throw new UsageError(`${docPath} 를 읽지 못했다`);
      }
    }
    const doc = parseDoc(markdown);
    const files = changedFiles(git, mergeBase, headSha);
    const upstream = upstreamLookup(git, doc, forkRoot);
    const result = evaluate({ pr: Number(pr), files, doc, body, upstreamHas: upstream.has });

    const where = upstream.commit ? `upstream 기준 ${upstream.commit.slice(0, 10)}` : 'upstream 기준 커밋 없음';
    say(`upstream-sync 검사: PR #${pr} (${mergeBase.slice(0, 10)}..${headSha.slice(0, 10)}, 바뀐 파일 ${files.length}개, 대상 ${result.targets.length}개, ${where})`);
    for (const note of result.notes) say(`- ${note}`);
    if (result.ok) {
      say(result.targets.length === 0 ? '통과: LADO 전용·생성 파일·삭제만 바뀌어 검사할 파일이 없다' : '통과: 대상 파일이 모두 공유 파일 표에 있고 기능 점검표에 행이 있다');
      flush();
      return 0;
    }
    say(`실패: ${DOC_PATH} 에 빠진 것 ${result.problems.length}개`);
    for (const problem of result.problems) say(`- ${problem.message}`);
    say(`PR 을 연 뒤 번호를 채워 다시 push 하면 검사가 다시 돈다. 로컬 재현: node scripts/lado-upstream-sync-check.mjs --pr ${pr} --base ${base} --head ${head}`);
    if (env.GITHUB_ACTIONS) {
      for (const problem of result.problems) out(`::error file=${DOC_PATH}::${annotate(problem.message)}`);
    }
    flush();
    return 1;
  } catch (error) {
    if (error instanceof UsageError || error?.code === 'ERR_PARSE_ARGS_UNKNOWN_OPTION' || error?.code === 'ERR_PARSE_ARGS_INVALID_OPTION_VALUE' || error instanceof SyntaxError) {
      err(`upstream-sync 검사: ${error.message}`);
    } else {
      err(`upstream-sync 검사: git 오류 — ${(error?.stderr || error?.message || String(error)).toString().trim()}`);
    }
    if (env.GITHUB_ACTIONS) out(`::error::${annotate(`upstream-sync 검사를 돌리지 못했다: ${error.message}`)}`);
    return 2;
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  process.exitCode = run({ argv: process.argv.slice(2) });
}
