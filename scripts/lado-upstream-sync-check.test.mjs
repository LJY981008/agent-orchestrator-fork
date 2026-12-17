import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { after, describe, test } from 'node:test';
import { fileURLToPath } from 'node:url';

import {
  ADDED_TABLE,
  MODIFIED_TABLE,
  evaluate,
  exemptionOf,
  isGenerated,
  isLadoOnly,
  parseDoc,
  pathMatches,
  prHas,
  run,
  splitRow,
} from './lado-upstream-sync-check.mjs';

const SCRIPT = path.join(path.dirname(fileURLToPath(import.meta.url)), 'lado-upstream-sync-check.mjs');

function docText({ pin = 'abcdef1234', modified = [], added = [], checklist = [] } = {}) {
  return [
    '# 문서',
    '',
    '## 기준 커밋',
    '',
    '| 무엇 | 커밋 | 날짜 |',
    '|---|---|---|',
    '| 공통 조상 | `1111111111` | 2026-10-19 |',
    `| 병합할 upstream(고정) | \`${pin}\` | 2026-12-08 |`,
    '',
    '### 포크가 고친 upstream 파일 (190)',
    '',
    '설명 문단.',
    '',
    '| 파일 | 포크 커밋(PR) | 종류 | upstream 쪽 |',
    '|---|---|---|---|',
    ...modified.map(([file, prs]) => `| \`${file}\` | ${prs} | 포크 기능 | 수정 |`),
    '',
    '### 포크가 더한 lado 접두어 없는 파일 (176)',
    '',
    '| 파일 | 포크 커밋(PR) | 종류 | upstream 쪽 |',
    '|---|---|---|---|',
    ...added.map(([file, prs]) => `| \`${file}\` | ${prs} | 포크 기능 | 없음(포크만) |`),
    '',
    '## 기능 점검표',
    '',
    '### 점검표',
    '',
    '| 행 | 묶음 | 기능 | PR | 확인 방법 | 결과 |',
    '|---|---|---|---|---|---|',
    ...checklist,
    '',
  ].join('\n');
}

const BASE_DOC = docText({
  modified: [
    ['frontend/src/preload.ts', '#3, #18'],
    ['backend/internal/daemon/daemon.go', '#5, #183'],
  ],
  added: [
    ['docs/work-history/2026-1*-lado-*.md` (82개, 묶음)', '#9'],
    ['frontend/src/renderer/hooks/useLado.ts', '#6, #183'],
  ],
  checklist: [
    "| 1 | 기반 | 포크 기본값 | #2 | `go test -run '^(A\\|B)$'` | 통과 |",
    '| 82 | 계획 | 묶음 \\| 이스케이프 | #183 (#122) | `x` | 통과 |',
  ],
});

describe('pure functions', () => {
  test('isLadoOnly follows the "만든 방법" rule', () => {
    for (const file of [
      'backend/internal/service/ladotask/lado_x.go',
      'frontend/src/renderer/components/lado/LadoX.tsx',
      'frontend/src/renderer/components/LadoX.tsx',
      'docs/LJY-PRD/a.md',
      'LADO-NOTES.md',
      'backend/internal/storage/sqlite/migrations_lado/0001.sql',
    ]) {
      assert.equal(isLadoOnly(file), true, file);
    }
    for (const file of [
      'frontend/src/renderer/hooks/useLado.ts',
      'frontend/src/renderer/components/settings/RunsSection.tsx',
      'frontend/src/renderer/i18n/ko.json',
      'docs/work-history/2026-11-lado-x.md',
    ]) {
      assert.equal(isLadoOnly(file), false, file);
    }
  });

  test('isGenerated names the regenerated files', () => {
    assert.equal(isGenerated('backend/internal/httpd/apispec/openapi.yaml'), true);
    assert.equal(isGenerated('frontend/src/api/schema.ts'), true);
    assert.equal(isGenerated('backend/internal/storage/sqlite/gen/models.go'), true);
    assert.equal(isGenerated('frontend/src/main/tray-catalog.generated.ts'), true);
    assert.equal(isGenerated('frontend/scripts/sync-tray-catalog.mjs'), false);
    assert.equal(isGenerated('backend/internal/storage/sqlite/store/x.go'), false);
  });

  test('a glob row matches by segment', () => {
    assert.equal(pathMatches('docs/work-history/2026-1*-lado-*.md', 'docs/work-history/2026-11-lado-x.md'), true);
    assert.equal(pathMatches('docs/work-history/2026-1*-lado-*.md', 'docs/work-history/a/2026-11-lado-x.md'), false);
    assert.equal(pathMatches('docs/**/x.md', 'docs/a/b/x.md'), true);
    assert.equal(pathMatches('a.go', 'a.go'), true);
    assert.equal(pathMatches('a.go', 'b/a.go'), false);
  });

  test('prHas tells #18 from #183', () => {
    assert.equal(prHas('#3, #18', 183), false);
    assert.equal(prHas('#3, #183', 18), false);
    assert.equal(prHas('#3, #183', 183), true);
    assert.equal(prHas('#183 (#122)', 122), true);
    assert.equal(prHas('#1830', 183), false);
  });

  test('splitRow keeps an escaped pipe inside its cell', () => {
    assert.deepEqual(splitRow('| 82 | 묶음 \\| 이스케이프 | #183 |'), ['82', '묶음 | 이스케이프', '#183']);
  });

  test('parseDoc reads the tables, the count tail and the upstream pin', () => {
    const doc = parseDoc(BASE_DOC);
    assert.deepEqual(doc.missing, []);
    assert.equal(doc.upstreamPin, 'abcdef1234');
    assert.deepEqual(doc.modified.map(row => row.pattern), ['frontend/src/preload.ts', 'backend/internal/daemon/daemon.go']);
    assert.equal(doc.added[0].pattern, 'docs/work-history/2026-1*-lado-*.md');
    assert.deepEqual(doc.checklist, [
      { row: 1, prs: '#2' },
      { row: 82, prs: '#183 (#122)' },
    ]);
  });

  test('exemptionOf needs a reason of five characters', () => {
    assert.deepEqual(exemptionOf('본문\nupstream-sync-check: no-feature-row 오타만 고친 PR\n'), { line: true, reason: '오타만 고친 PR' });
    assert.deepEqual(exemptionOf('upstream-sync-check: no-feature-row'), { line: true, reason: null });
    assert.deepEqual(exemptionOf('upstream-sync-check: no-feature-row 짧음'), { line: true, reason: null });
    assert.deepEqual(exemptionOf('본문만'), { line: false, reason: null });
  });
});

describe('evaluate', () => {
  const messages = result => result.problems.map(problem => problem.message).join('\n');

  test('a PR of LADO-only files passes', () => {
    const result = evaluate({
      pr: 200,
      doc: BASE_DOC,
      files: [
        { status: 'M', path: 'backend/internal/service/ladotask/x.go' },
        { status: 'A', path: 'docs/LJY-PRD/adr/0030-x.md' },
        { status: 'A', path: 'backend/internal/storage/sqlite/migrations_lado/0040_x.sql' },
      ],
    });
    assert.equal(result.ok, true);
    assert.equal(result.targets.length, 0);
  });

  test('a PR of generated files only passes', () => {
    const result = evaluate({
      pr: 200,
      doc: BASE_DOC,
      files: [
        { status: 'M', path: 'frontend/src/api/schema.ts' },
        { status: 'M', path: 'backend/internal/storage/sqlite/gen/models.go' },
      ],
    });
    assert.equal(result.ok, true);
  });

  test('a deleted shared file is not checked', () => {
    const result = evaluate({ pr: 200, doc: BASE_DOC, files: [{ status: 'D', path: 'frontend/src/preload.ts' }] });
    assert.equal(result.ok, true);
    assert.equal(result.targets.length, 0);
  });

  test('a row without the PR number fails and names the table', () => {
    const result = evaluate({ pr: 183, doc: BASE_DOC, files: [{ status: 'M', path: 'frontend/src/preload.ts' }] });
    assert.equal(result.ok, false);
    assert.match(messages(result), /frontend\/src\/preload\.ts/);
    assert.match(messages(result), new RegExp(MODIFIED_TABLE));
    assert.match(messages(result), /PR 열에 #183 을 더한다/);
  });

  test('rows that carry the number pass, checklist included', () => {
    const result = evaluate({
      pr: 183,
      doc: BASE_DOC,
      files: [
        { status: 'M', path: 'backend/internal/daemon/daemon.go' },
        { status: 'M', path: 'frontend/src/renderer/hooks/useLado.ts' },
      ],
    });
    assert.deepEqual(result.problems, []);
    assert.equal(result.ok, true);
  });

  test('a glob row covers a matching file', () => {
    const doc = docText({ added: [['docs/work-history/2026-1*-lado-*.md` (82개, 묶음)', '#9, #200']], checklist: ['| 1 | a | b | #200 | `x` | 통과 |'] });
    const result = evaluate({ pr: 200, doc, files: [{ status: 'A', path: 'docs/work-history/2026-12-lado-y.md' }] });
    assert.equal(result.ok, true);
  });

  test('a file without a row is sent to the table upstream decides', () => {
    const file = { status: 'M', path: 'frontend/src/renderer/i18n/ru.json' };
    const inUpstream = messages(evaluate({ pr: 183, doc: BASE_DOC, files: [file], upstreamHas: () => true }));
    assert.match(inUpstream, /i18n\/ru\.json: 공유 파일 표에 행이 없다/);
    assert.match(inUpstream, new RegExp(MODIFIED_TABLE));
    assert.doesNotMatch(inUpstream, new RegExp(ADDED_TABLE));

    // A file the fork added after #130 and a later PR modifies (M) is still
    // a fork-added file.
    const forkAdded = { status: 'M', path: 'frontend/src/renderer/hooks/useLadoReviewMetrics.ts' };
    const notInUpstream = messages(evaluate({ pr: 183, doc: BASE_DOC, files: [forkAdded], upstreamHas: () => false }));
    assert.match(notInUpstream, /useLadoReviewMetrics\.ts/);
    assert.match(notInUpstream, new RegExp(ADDED_TABLE));
    assert.doesNotMatch(notInUpstream, new RegExp(MODIFIED_TABLE));

    const unknown = messages(evaluate({ pr: 183, doc: BASE_DOC, files: [file], upstreamHas: () => null }));
    assert.match(unknown, new RegExp(MODIFIED_TABLE));
    assert.match(unknown, new RegExp(ADDED_TABLE));
  });

  test('a missing checklist row fails', () => {
    const doc = docText({ modified: [['a.go', '#300']] });
    const result = evaluate({ pr: 300, doc, files: [{ status: 'M', path: 'a.go' }] });
    assert.equal(result.ok, false);
    assert.equal(result.problems.length, 1);
    assert.match(messages(result), /점검표/);
    assert.match(messages(result), /#300/);
  });

  test('the exemption line waives the checklist only', () => {
    const doc = docText({ modified: [['a.go', '#300']] });
    const body = '요약\n\nupstream-sync-check: no-feature-row 훅 없는 버그 수정이다\n';
    const waived = evaluate({ pr: 300, doc, body, files: [{ status: 'M', path: 'a.go' }] });
    assert.equal(waived.ok, true);
    assert.match(waived.notes.join('\n'), /훅 없는 버그 수정이다/);

    const stillShared = evaluate({ pr: 300, doc, body, files: [{ status: 'M', path: 'a.go' }, { status: 'M', path: 'b.go' }] });
    assert.equal(stillShared.ok, false);
    assert.match(messages(stillShared), /b\.go/);
    assert.doesNotMatch(messages(stillShared), /점검표/);
  });

  test('an exemption line without a reason does not waive', () => {
    const doc = docText({ modified: [['a.go', '#300']] });
    const result = evaluate({ pr: 300, doc, body: 'upstream-sync-check: no-feature-row', files: [{ status: 'M', path: 'a.go' }] });
    assert.equal(result.ok, false);
    assert.match(messages(result), /점검표/);
    assert.match(messages(result), /이유가 없거나/);
  });

  test('a document without the table headings fails', () => {
    const result = evaluate({ pr: 300, doc: '# 문서\n\n표가 없다.\n', files: [] });
    assert.equal(result.ok, false);
    assert.match(messages(result), /표를 못 찾았다/);
    assert.match(messages(result), new RegExp(MODIFIED_TABLE));
    assert.match(messages(result), /### 점검표/);
  });
});

// --- temporary repositories ---

const tempDirs = [];
after(() => {
  for (const dir of tempDirs) rmSync(dir, { recursive: true, force: true });
});

// The runner's and this machine's git config and the Actions environment
// must not reach the repositories or the script.
const ENV = { ...process.env };
for (const key of Object.keys(ENV)) {
  if (key.startsWith('GIT_') || key.startsWith('GITHUB_')) delete ENV[key];
}
Object.assign(ENV, {
  GIT_AUTHOR_NAME: 't',
  GIT_AUTHOR_EMAIL: 't@example.invalid',
  GIT_COMMITTER_NAME: 't',
  GIT_COMMITTER_EMAIL: 't@example.invalid',
  GIT_CONFIG_GLOBAL: '/dev/null',
  GIT_CONFIG_NOSYSTEM: '1',
});

function makeRepo() {
  const dir = mkdtempSync(path.join(tmpdir(), 'lado-usc-'));
  tempDirs.push(dir);
  const git = (...args) => execFileSync('git', ['-c', 'commit.gpgsign=false', ...args], { cwd: dir, env: ENV, encoding: 'utf8' }).trim();
  git('init', '-q', '-b', 'main');
  const commit = (file, text) => {
    writeFileSync(path.join(dir, file), text);
    git('add', '--', file);
    git('commit', '-q', '-m', `edit ${file}`);
    return git('rev-parse', 'HEAD');
  };
  const merge = (onto, other) => {
    git('checkout', '-q', '--detach', onto);
    git('merge', '-q', '--no-ff', '--no-edit', other);
    return git('rev-parse', 'HEAD');
  };
  return { dir, git, commit, merge };
}

function runIn(dir, argv, forkRoot) {
  const lines = [];
  const code = run({ argv, cwd: dir, env: ENV, forkRoot, out: line => lines.push(line), err: line => lines.push(line) });
  return { code, output: lines.join('\n') };
}

describe('git history', () => {
  // upstream: U0 -> U1 (new upstream commit). fork: U0 -> F0 (fork root) -> ...
  const repo = makeRepo();
  const u0 = repo.commit('shared.go', 'upstream 0\n');
  const u1 = repo.commit('upstream-only.go', 'upstream 1\n');
  repo.git('checkout', '-q', '--detach', u0);
  const forkRoot = repo.commit('fork.go', 'fork root\n');
  const docPath = path.join(repo.dir, 'doc.md');
  writeFileSync(docPath, docText({ pin: u1, modified: [['shared.go', '#5']] }));

  test('a merge of upstream history is exempt', () => {
    repo.git('checkout', '-q', '--detach', forkRoot);
    const work = repo.commit('shared.go', 'fork edit\n');
    const sync = repo.merge(work, u1);
    const { code, output } = runIn(repo.dir, ['--pr', '9', '--base', forkRoot, '--head', sync, '--doc', docPath], forkRoot);
    assert.equal(code, 0, output);
    assert.match(output, /upstream 동기화 PR/);
    assert.match(output, new RegExp(sync));
    assert.match(output, new RegExp(u1));
  });

  test('a merge of a part branch that contains the fork root is not exempt', () => {
    repo.git('checkout', '-q', '--detach', forkRoot);
    const part = repo.commit('shared.go', 'part edit\n');
    repo.git('checkout', '-q', '--detach', forkRoot);
    const integration = repo.commit('other.go', 'integration\n');
    const merged = repo.merge(integration, part);
    const { code, output } = runIn(repo.dir, ['--pr', '9', '--base', forkRoot, '--head', merged, '--doc', docPath], forkRoot);
    assert.equal(code, 1, output);
    assert.doesNotMatch(output, /동기화 PR/);
    assert.match(output, /shared\.go/);
  });

  test('a merge of main back into the branch is not exempt', () => {
    repo.git('checkout', '-q', '--detach', forkRoot);
    const feature = repo.commit('shared.go', 'feature edit\n');
    repo.git('checkout', '-q', '--detach', forkRoot);
    const mainNext = repo.commit('main-next.go', 'main moves\n');
    const merged = repo.merge(feature, mainNext);
    for (const base of [mainNext, forkRoot]) {
      const { code, output } = runIn(repo.dir, ['--pr', '9', '--base', base, '--head', merged, '--doc', docPath], forkRoot);
      assert.equal(code, 1, output);
      assert.doesNotMatch(output, /동기화 PR/);
    }
  });

  test('the upstream pin decides the table of a file without a row', () => {
    repo.git('checkout', '-q', '--detach', forkRoot);
    repo.commit('upstream-only.go', 'fork takes over an upstream file\n');
    const head = repo.commit('fork-new.go', 'a new fork file\n');
    const { code, output } = runIn(repo.dir, ['--pr', '9', '--base', forkRoot, '--head', head, '--doc', docPath], forkRoot);
    assert.equal(code, 1, output);
    assert.match(output, new RegExp(`upstream-only\\.go: 공유 파일 표에 행이 없다 → '${MODIFIED_TABLE}'`));
    assert.match(output, new RegExp(`fork-new\\.go: 공유 파일 표에 행이 없다 → '${ADDED_TABLE}'`));
  });

  test('the CLI exits 1 with the path, the table and the checklist', () => {
    repo.git('checkout', '-q', '--detach', forkRoot);
    const head = repo.commit('shared.go', 'cli edit\n');
    const result = spawnSync(process.execPath, [SCRIPT, '--pr', '9', '--base', forkRoot, '--head', head, '--doc', 'doc.md'], { cwd: repo.dir, env: ENV, encoding: 'utf8' });
    const output = result.stdout + result.stderr;
    assert.equal(result.status, 1, output);
    assert.match(output, /shared\.go/);
    assert.match(output, new RegExp(MODIFIED_TABLE));
    assert.match(output, /점검표/);
  });

  test('the CLI reads the PR from an event file and honours the body', () => {
    writeFileSync(path.join(repo.dir, 'doc-ok.md'), docText({ pin: u1, modified: [['shared.go', '#5, #9']] }));
    repo.git('checkout', '-q', '--detach', forkRoot);
    const head = repo.commit('shared.go', 'event edit\n');
    const eventPath = path.join(repo.dir, 'event.json');
    writeFileSync(eventPath, JSON.stringify({
      pull_request: { number: 9, base: { sha: forkRoot }, head: { sha: head }, body: 'upstream-sync-check: no-feature-row 문서 정리만 했다' },
    }));
    const result = spawnSync(process.execPath, [SCRIPT, '--event', eventPath, '--doc', 'doc-ok.md'], { cwd: repo.dir, env: ENV, encoding: 'utf8' });
    assert.equal(result.status, 0, result.stdout + result.stderr);
    assert.match(result.stdout, /문서 정리만 했다/);
  });

  test('the CLI exits 2 on a missing --doc-ref', () => {
    const result = spawnSync(process.execPath, [SCRIPT, '--pr', '9', '--base', forkRoot, '--head', forkRoot, '--doc-ref', 'no-such-ref'], { cwd: repo.dir, env: ENV, encoding: 'utf8' });
    assert.equal(result.status, 2, result.stdout + result.stderr);
  });

  test('the CLI exits 2 without a PR number', () => {
    const result = spawnSync(process.execPath, [SCRIPT, '--base', forkRoot, '--head', forkRoot], { cwd: repo.dir, env: ENV, encoding: 'utf8' });
    assert.equal(result.status, 2, result.stdout + result.stderr);
  });
});
