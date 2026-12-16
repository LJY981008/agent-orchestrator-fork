package ladotask

// LADO fork: the tasks of a repository harness split (issue #119,
// service/ladosetup repo_split*.go). The cleanup task's pull request removes
// what moved to LADO from the repository, and the revert task's puts it
// back. The issue text names paths, keys, sha256 hashes, versions and the
// base commit only, never the moved content: a key's value or a changed
// skill may hold what the tracker must not publish. A revert entry that
// changed in LADO names the owner-only local file the daemon wrote its
// content to, which the worker reads on this computer. The task goes
// through the same path as the New Task composer, with an empty source, so
// the marker, the lost-answer search and the pending-task cleanup work
// alike, and its plan is requested right away.

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladosetup"
)

// SetupSplitInput is a split task to create, with the developer's response
// language, which the issue is written in.
type SetupSplitInput struct {
	Language domain.LadoResponseLanguage
	Request  ladosetup.SplitTaskRequest
}

// SetupSplitRepositories lists the repositories a project's split task may
// be created in: the project's repositories while it is in LADO mode. It
// fails with LADO_MODE_OFF outside LADO mode, and with
// LADO_REPOSITORY_NOT_CONNECTED when the project has none.
func (s *Service) SetupSplitRepositories(ctx context.Context, projectID domain.ProjectID) ([]ProjectRepo, error) {
	return s.ladoRepos(ctx, projectID)
}

// CreateFromSetupSplit creates the issue and the task of a split's cleanup
// or revert, then requests its plan. A plan request that fails is only
// logged: the task exists, and the developer can ask for its plan again. It
// fails like CreateFromLog: when the issue may exist while the task stays
// pending (LADO_ISSUE_CREATE_UNCONFIRMED, LADO_TASK_LINK_FAILED), it also
// returns the pending task, so the split can keep its id and does not create
// a second issue.
func (s *Service) CreateFromSetupSplit(ctx context.Context, in SetupSplitInput) (domain.LadoTask, error) {
	req := in.Request
	if req.Split.ProjectID == "" || req.Split.ID == "" {
		return domain.LadoTask{}, apierr.Invalid("LADO_SETUP_SPLIT_INVALID", "The split names no project.", nil)
	}
	var title, body string
	switch req.Kind {
	case ladosetup.SplitTaskCleanup:
		title, body = setupSplitCleanupText(in.Language, req)
	case ladosetup.SplitTaskRevert:
		title, body = setupSplitRevertText(in.Language, req)
	default:
		return domain.LadoTask{}, apierr.Invalid("LADO_SETUP_SPLIT_INVALID", fmt.Sprintf("Unknown split task kind %q.", req.Kind), nil)
	}
	task, err := s.create(ctx, newTask{
		ProjectID: req.Split.ProjectID,
		Title:     logCut(strings.Join(strings.Fields(title), " "), maxTitleRunes),
		Body:      logCut(strings.TrimSpace(body), maxBodyRunes),
	})
	if err != nil {
		return task, err
	}
	if _, err := s.RequestPlan(ctx, PlanRequestInput{TaskID: task.ID}); err != nil {
		s.deps.Log.Warn("LADO created a repository split task but could not request its plan; ask for it in the task",
			"task", task.ID, "split", req.Split.ID, "kind", req.Kind, "err", err)
	}
	return task, nil
}

// splitKorean reports whether the issue is written in Korean: for ko and
// for a language Valid refuses, as LADO's other notices.
func splitKorean(lang domain.LadoResponseLanguage) bool {
	return lang == domain.LadoResponseLanguageKorean || !lang.Valid()
}

// splitCode puts s in a Markdown code span on one table cell: no backtick,
// pipe or control character, and "-" for nothing.
func splitCode(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '`' || r == '|' || unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	if s = strings.Join(strings.Fields(s), " "); s == "" {
		return "-"
	}
	return "`" + s + "`"
}

// splitFolder reports whether an entry is a folder: a skill.
func splitFolder(e ladosetup.SplitTaskEntry) bool {
	return e.Kind == domain.LadoSetupKindSkill
}

// splitTargetText says where an entry moved: a LADO project item, the
// project's instructions, or a project connector.
func splitTargetText(ko bool, e ladosetup.SplitTaskEntry) string {
	t := func(k, en string) string {
		if ko {
			return k
		}
		return en
	}
	switch e.Target {
	case domain.LadoSetupRepoSplitTargetInstructions:
		var who string
		switch e.InstructionTarget {
		case domain.LadoSetupInstructionWorker:
			who = t("워커", "workers")
		case domain.LadoSetupInstructionOrchestrator:
			who = t("오케스트레이터", "orchestrator")
		default:
			who = t("워커·오케스트레이터", "workers and orchestrator")
		}
		return t("프로젝트 지시(", "project instructions (") + who + ")"
	case domain.LadoSetupRepoSplitTargetConnector:
		return t("프로젝트 커넥터 ", "project connector ") + splitCode(e.ConnectorKey)
	}
	return t("LADO 프로젝트 항목 ", "LADO project item ") + splitCode(string(e.Kind)+" "+e.Name)
}

// splitHeader writes the table of the split, its base and its counts.
func splitHeader(b *strings.Builder, ko bool, split domain.LadoSetupRepoSplit, rows [][2]string) {
	if ko {
		b.WriteString("| 항목 | 값 |\n| --- | --- |\n")
		fmt.Fprintf(b, "| 분리 | %s |\n", splitCode(string(split.ID)))
		fmt.Fprintf(b, "| 프로젝트 | %s |\n", splitCode(string(split.ProjectID)))
		fmt.Fprintf(b, "| base | %s @ %s |\n", splitCode(split.BaseRef), splitCode(split.BaseCommit))
	} else {
		b.WriteString("| Item | Value |\n| --- | --- |\n")
		fmt.Fprintf(b, "| split | %s |\n", splitCode(string(split.ID)))
		fmt.Fprintf(b, "| project | %s |\n", splitCode(string(split.ProjectID)))
		fmt.Fprintf(b, "| base | %s @ %s |\n", splitCode(split.BaseRef), splitCode(split.BaseCommit))
	}
	for _, row := range rows {
		fmt.Fprintf(b, "| %s | %s |\n", row[0], row[1])
	}
}

// splitProtectedNote is the protected paths a split task changes.
func splitProtectedNote(ko bool) string {
	if ko {
		return "이 경로들은 LADO 보호 경로(`CLAUDE.md`·`AGENTS.md`·`.claude/**`·`.codex/**`·`.mcp.json`)입니다. 계획의 `affected_paths` 에 바꿀 경로를 모두 적습니다."
	}
	return "These are LADO protected paths (`CLAUDE.md`, `AGENTS.md`, `.claude/**`, `.codex/**`, `.mcp.json`). Name every path you change in the plan's `affected_paths`."
}

// setupSplitCleanupText is the title and body of a split's cleanup issue.
func setupSplitCleanupText(lang domain.LadoResponseLanguage, req ladosetup.SplitTaskRequest) (string, string) {
	ko := splitKorean(lang)
	split, base := req.Split, splitCode(req.Split.BaseCommit)
	var b strings.Builder
	var title string
	if ko {
		title = fmt.Sprintf("저장소 하네스 정리: LADO 로 옮긴 %d개 항목 제거", len(req.Entries))
		b.WriteString("개발자가 승인한 저장소 하네스 분리의 정리 이슈입니다. 아래 항목은 LADO 로 옮겨졌고, 이 작업의 PR 이 병합되면 LADO 가 그 프로젝트의 세션에 넣습니다. 그 전에는 넣지 않으므로 같은 내용이 두 번 들어가지 않습니다. 이 PR 은 저장소에서 그 항목들을 지웁니다.\n\n")
		splitHeader(&b, ko, split, [][2]string{{"항목 수", fmt.Sprint(len(req.Entries))}})
		b.WriteString("\n### 지울 것\n\n| # | 경로 | 키 | 옮긴 곳 | sha256 |\n| --- | --- | --- | --- | --- |\n")
	} else {
		title = fmt.Sprintf("Repository harness cleanup: remove %d items moved to LADO", len(req.Entries))
		b.WriteString("This is the cleanup issue of a repository harness split the developer approved. The entries below moved to LADO, which gives them to the project's sessions once this task's pull request merges, and not before, so nothing is delivered twice. The pull request removes them from the repository.\n\n")
		splitHeader(&b, ko, split, [][2]string{{"entries", fmt.Sprint(len(req.Entries))}})
		b.WriteString("\n### Remove\n\n| # | Path | Key | Moved to | sha256 |\n| --- | --- | --- | --- | --- |\n")
	}
	for i, e := range req.Entries {
		fmt.Fprintf(&b, "| %d | %s | %s | %s | %s |\n", i+1, splitCode(e.RepoPath), splitCode(e.Key), splitTargetText(ko, e), splitCode(e.OriginalSHA256))
	}
	if ko {
		b.WriteString("\n### 절차\n\n")
		fmt.Fprintf(&b, "1. base 커밋 %s 뒤에 바뀐 경로가 있는지 먼저 봅니다: `git diff --stat %s HEAD -- <경로>`. 바뀐 경로가 있거나 경로·키가 없으면 멈추고 묻습니다.\n", base, strings.Trim(base, "`"))
		b.WriteString("2. sha256 은 base 커밋의 내용입니다. 파일은 파일 바이트, 키는 파일에 쓰인 그대로의 JSON 값, 폴더는 LADO 의 폴더 목록(manifest)의 해시입니다. 파일과 키의 해시가 다르면 멈추고 묻습니다.\n")
		b.WriteString("3. 키가 `-` 인 행은 그 파일이나 폴더를 지웁니다. 키가 적힌 행은 그 파일에서 그 키만 지우고(`.mcp.json` 은 `mcpServers` 아래의 그 서버) 다른 키와 형식은 그대로 둡니다. 키를 지운 뒤 남은 키가 없는 파일은 지웁니다.\n")
		b.WriteString("4. 표에 없는 하네스 파일과 키는 건드리지 않습니다. 저장소의 다른 파일에서 지운 경로를 가리키는 부분이 있으면 고치지 말고 PR 설명에 적습니다.\n")
		b.WriteString("5. " + splitProtectedNote(ko) + "\n")
		return title, b.String()
	}
	b.WriteString("\n### Procedure\n\n")
	fmt.Fprintf(&b, "1. First check whether a path changed after the base commit %s: `git diff --stat %s HEAD -- <path>`. If one changed, or a path or key is gone, stop and ask.\n", base, strings.Trim(base, "`"))
	b.WriteString("2. Each sha256 is the content at the base commit: a file's bytes, a key's JSON value as the file writes it, a folder's LADO manifest. If a file's or key's hash differs, stop and ask.\n")
	b.WriteString("3. A row whose key is `-` removes that file or folder. A row with a key removes only that key from the file (for `.mcp.json`, that server under `mcpServers`) and keeps the other keys and the formatting. Remove a file that has no key left.\n")
	b.WriteString("4. Do not touch harness files or keys the table does not list. If another file refers to a removed path, do not change it; note it in the pull request description.\n")
	b.WriteString("5. " + splitProtectedNote(ko) + "\n")
	return title, b.String()
}

// setupSplitRevertText is the title and body of a split's revert issue. An
// entry that did not change since the move goes back as the base commit has
// it; one that changed names the local file holding its content now.
func setupSplitRevertText(lang domain.LadoResponseLanguage, req ladosetup.SplitTaskRequest) (string, string) {
	ko := splitKorean(lang)
	split, base := req.Split, strings.Trim(splitCode(req.Split.BaseCommit), "`")
	changed := 0
	for _, e := range req.Entries {
		if e.Changed {
			changed++
		}
	}
	var b strings.Builder
	var title string
	if ko {
		title = fmt.Sprintf("저장소 하네스 되돌리기: LADO 로 옮긴 %d개 항목을 저장소에 다시 넣음", len(req.Entries))
		b.WriteString("개발자가 승인한 저장소 하네스 분리를 되돌리는 이슈입니다. 이 PR 은 LADO 로 옮겼던 아래 항목을 저장소에 다시 넣습니다. PR 이 병합되면 LADO 가 그 프로젝트 항목·지시 블록·커넥터를 지웁니다.\n\n")
		splitHeader(&b, ko, split, [][2]string{{"항목 수", fmt.Sprint(len(req.Entries))}, {"LADO 에서 바뀐 항목", fmt.Sprint(changed)}})
		b.WriteString("\n### 되돌릴 것\n\n| # | 경로 | 키 | 되돌릴 내용 | sha256 |\n| --- | --- | --- | --- | --- |\n")
	} else {
		title = fmt.Sprintf("Repository harness revert: put %d items moved to LADO back in the repository", len(req.Entries))
		b.WriteString("This issue reverts a repository harness split the developer approved. The pull request puts the entries below, which moved to LADO, back in the repository. Once it merges, LADO removes their project items, instruction blocks and connectors.\n\n")
		splitHeader(&b, ko, split, [][2]string{{"entries", fmt.Sprint(len(req.Entries))}, {"changed in LADO", fmt.Sprint(changed)}})
		b.WriteString("\n### Put back\n\n| # | Path | Key | Content | sha256 |\n| --- | --- | --- | --- | --- |\n")
	}
	for i, e := range req.Entries {
		source, sum := revertSource(ko, base, e), e.OriginalSHA256
		if e.Changed {
			sum = e.CurrentSHA256
		}
		fmt.Fprintf(&b, "| %d | %s | %s | %s | %s |\n", i+1, splitCode(e.RepoPath), splitCode(e.Key), source, splitCode(sum))
	}
	if ko {
		b.WriteString("\n### 절차\n\n")
		b.WriteString("1. 저장소에 그 경로(키가 적힌 행은 그 파일의 그 키)가 이미 있으면 멈추고 묻습니다.\n")
		b.WriteString("2. 바뀌지 않은 항목은 base 커밋의 내용 그대로 되돌립니다. 키가 적힌 행은 base 커밋의 그 파일에서 그 키의 값만 가져와 지금 파일에 더하고(`.mcp.json` 은 `mcpServers` 아래), 파일이 없으면 그 키 하나로 만듭니다.\n")
		b.WriteString("3. 바뀐 항목은 이 컴퓨터의 로컬 파일 내용으로 되돌립니다. 먼저 그 파일의 sha256 이 표와 같은지 확인하고, 다르거나 파일이 없으면 멈추고 묻습니다. 키 항목의 로컬 파일은 그 키의 JSON 값이고, 폴더 항목은 폴더째입니다(sha256 은 LADO 의 폴더 목록 해시). 로컬 파일의 내용을 이슈·PR 설명·코멘트에 옮겨 적지 않습니다.\n")
		b.WriteString("4. 지시 파일(`CLAUDE.md`·`AGENTS.md`)을 되돌려도 프로젝트 지시의 LADO 블록은 건드리지 않습니다. LADO 가 병합 뒤 지웁니다.\n")
		b.WriteString("5. " + splitProtectedNote(ko) + "\n")
		return title, b.String()
	}
	b.WriteString("\n### Procedure\n\n")
	b.WriteString("1. If the repository already holds a path (for a row with a key, that key in the file), stop and ask.\n")
	b.WriteString("2. Put an entry that did not change back as the base commit has it. For a row with a key, take only that key's value from the file at the base commit and add it to the file now (for `.mcp.json`, under `mcpServers`); without the file, make it with that one key.\n")
	b.WriteString("3. Put a changed entry back with the content of its local file on this computer. First check that the file's sha256 matches the table; if it differs or the file is gone, stop and ask. A key's local file holds the key's JSON value, and a folder's is a folder (its sha256 is LADO's folder manifest hash). Never copy a local file's content into the issue, the pull request description or a comment.\n")
	b.WriteString("4. Putting an instruction file (`CLAUDE.md`, `AGENTS.md`) back leaves the LADO block in the project's instructions alone: LADO removes it after the merge.\n")
	b.WriteString("5. " + splitProtectedNote(ko) + "\n")
	return title, b.String()
}

// revertSource says where a revert entry's content comes from: the base
// commit for an unchanged entry, the local file for a changed one.
func revertSource(ko bool, base string, e ladosetup.SplitTaskEntry) string {
	if e.Changed {
		if ko {
			return fmt.Sprintf("바뀜(버전 %d) → 로컬 파일 %s", e.Version, splitCode(e.LocalPath))
		}
		return fmt.Sprintf("changed (version %d) → local file %s", e.Version, splitCode(e.LocalPath))
	}
	var cmd string
	switch {
	case splitFolder(e) && e.Key == "":
		cmd = splitCode("git restore --source=" + base + " -- " + e.RepoPath)
	case e.Target == domain.LadoSetupRepoSplitTargetConnector:
		cmd = splitCode("git show "+base+":"+e.RepoPath) + " mcpServers." + strings.Trim(splitCode(e.Key), "`")
	case e.Key != "":
		cmd = splitCode("git show "+base+":"+e.RepoPath) + " ." + strings.Trim(splitCode(e.Key), "`")
	default:
		cmd = splitCode("git show " + base + ":" + e.RepoPath)
	}
	if ko {
		return "바뀌지 않음 → " + cmd
	}
	return "unchanged → " + cmd
}
