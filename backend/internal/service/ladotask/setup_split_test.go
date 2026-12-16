package ladotask

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladosetup"
)

const (
	splitBase    = "0123456789abcdef0123456789abcdef01234567"
	splitSumA    = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	splitSumB    = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	splitSumC    = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	splitSecret  = "ghp_Lado0123456789abcdefghijklmnopqrstuv"
	splitContent = "You review every change against the house style."
)

func splitRequest(kind ladosetup.SplitTaskKind, entries ...ladosetup.SplitTaskEntry) ladosetup.SplitTaskRequest {
	return ladosetup.SplitTaskRequest{
		Kind: kind,
		Split: domain.LadoSetupRepoSplit{
			ID: "lado-split-1", ProjectID: "demo", State: domain.LadoSetupRepoSplitPendingMerge,
			BaseRef: "origin/main", BaseCommit: splitBase,
		},
		Entries: entries,
	}
}

func splitEntries() []ladosetup.SplitTaskEntry {
	return []ladosetup.SplitTaskEntry{
		{Target: domain.LadoSetupRepoSplitTargetItem, Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindAgent,
			Name: "reviewer.md", RepoPath: ".claude/agents/reviewer.md", OriginalSHA256: splitSumA, Version: 1},
		{Target: domain.LadoSetupRepoSplitTargetItem, Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindSetting,
			Name: "model", RepoPath: ".claude/settings.json", Key: "model", OriginalSHA256: splitSumB, Version: 1},
		{Target: domain.LadoSetupRepoSplitTargetItem, Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindSkill,
			Name: "chain", RepoPath: ".claude/skills/chain", OriginalSHA256: splitSumC, Version: 1},
		{Target: domain.LadoSetupRepoSplitTargetInstructions, Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindInstructions,
			Name: "CLAUDE.md", RepoPath: "CLAUDE.md", OriginalSHA256: splitSumA, InstructionTarget: domain.LadoSetupInstructionBoth, Version: 1},
		{Target: domain.LadoSetupRepoSplitTargetConnector, Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindMCPServer,
			Name: "docs", RepoPath: ".mcp.json", Key: "docs", OriginalSHA256: splitSumB, ConnectorKey: "docs", Version: 1},
	}
}

func TestCreateFromSetupSplitCleanupNamesPathsNotContent(t *testing.T) {
	pf := newPlanFixture(t)
	ctx := context.Background()
	task, err := pf.svc.CreateFromSetupSplit(ctx, SetupSplitInput{
		Language: domain.LadoResponseLanguageKorean,
		Request:  splitRequest(ladosetup.SplitTaskCleanup, splitEntries()...),
	})
	if err != nil {
		t.Fatalf("CreateFromSetupSplit: %v", err)
	}
	if task.Source != "" || task.IssueRef == "" || task.ProjectID != "demo" {
		t.Fatalf("task = %+v, want a linked task with an empty source", task)
	}
	issue := pf.tracker.issues[strings.TrimPrefix(string(task.IssueRef), "github:")]
	if issue.Title != "저장소 하네스 정리: LADO 로 옮긴 5개 항목 제거" {
		t.Fatalf("title = %q", issue.Title)
	}
	for _, want := range []string{
		"`lado-split-1`", "`origin/main` @ `" + splitBase + "`",
		"| 1 | `.claude/agents/reviewer.md` | - | LADO 프로젝트 항목 `agent reviewer.md` | `" + splitSumA + "` |",
		"| 2 | `.claude/settings.json` | `model` |",
		"| 4 | `CLAUDE.md` | - | 프로젝트 지시(워커·오케스트레이터) |",
		"| 5 | `.mcp.json` | `docs` | 프로젝트 커넥터 `docs` |",
		"git diff --stat " + splitBase + " HEAD",
		"멈추고 묻습니다", "affected_paths", "`.mcp.json`",
		domain.LadoTaskMarker(task.ID),
	} {
		if !strings.Contains(issue.Body, want) {
			t.Fatalf("body misses %q:\n%s", want, issue.Body)
		}
	}
	if strings.Contains(issue.Body, splitContent) {
		t.Fatalf("body holds moved content:\n%s", issue.Body)
	}

	// The plan was requested right away.
	requests, err := pf.store.ListLadoPlanRequests(ctx, task.ID)
	if err != nil || len(requests) != 1 || requests[0].Kind != domain.LadoPlanRequestWorker {
		t.Fatalf("plan requests = %+v, %v; want one worker request", requests, err)
	}

	// Another language gets the English text.
	task, err = pf.svc.CreateFromSetupSplit(ctx, SetupSplitInput{
		Language: domain.LadoResponseLanguageEnglish,
		Request:  splitRequest(ladosetup.SplitTaskCleanup, splitEntries()[:2]...),
	})
	issue = pf.tracker.issues[strings.TrimPrefix(string(task.IssueRef), "github:")]
	if err != nil || issue.Title != "Repository harness cleanup: remove 2 items moved to LADO" || !strings.Contains(issue.Body, "stop and ask") {
		t.Fatalf("English: %+v, %v, title %q\n%s", task, err, issue.Title, issue.Body)
	}
}

func TestCreateFromSetupSplitRevertKeepsChangedSecretsOut(t *testing.T) {
	pf := newPlanFixture(t)
	ctx := context.Background()
	// The daemon wrote what changed in LADO to an owner-only local file; the
	// issue names the file and its hash, never what it holds.
	local := filepath.Join(t.TempDir(), "revert", "2")
	if err := os.MkdirAll(filepath.Dir(local), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(local, []byte(`{"API_TOKEN":"`+splitSecret+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	entries := splitEntries()
	entries[1].Kind, entries[1].Name, entries[1].Key = domain.LadoSetupKindSetting, "env", "env"
	entries[1].Changed, entries[1].Version, entries[1].CurrentSHA256, entries[1].LocalPath = true, 3, splitSumC, local
	req := splitRequest(ladosetup.SplitTaskRevert, entries...)
	req.Split.State = domain.LadoSetupRepoSplitReverting
	task, err := pf.svc.CreateFromSetupSplit(ctx, SetupSplitInput{Language: domain.LadoResponseLanguageKorean, Request: req})
	if err != nil {
		t.Fatalf("CreateFromSetupSplit: %v", err)
	}
	issue := pf.tracker.issues[strings.TrimPrefix(string(task.IssueRef), "github:")]
	if issue.Title != "저장소 하네스 되돌리기: LADO 로 옮긴 5개 항목을 저장소에 다시 넣음" {
		t.Fatalf("title = %q", issue.Title)
	}
	for _, want := range []string{
		"| LADO 에서 바뀐 항목 | 1 |",
		"| 1 | `.claude/agents/reviewer.md` | - | 바뀌지 않음 → `git show " + splitBase + ":.claude/agents/reviewer.md` | `" + splitSumA + "` |",
		"| 2 | `.claude/settings.json` | `env` | 바뀜(버전 3) → 로컬 파일 `" + local + "` | `" + splitSumC + "` |",
		"바뀌지 않음 → `git restore --source=" + splitBase + " -- .claude/skills/chain`",
		"바뀌지 않음 → `git show " + splitBase + ":CLAUDE.md`",
		"바뀌지 않음 → `git show " + splitBase + ":.mcp.json` mcpServers.docs",
		"옮겨 적지 않습니다",
	} {
		if !strings.Contains(issue.Body, want) {
			t.Fatalf("body misses %q:\n%s", want, issue.Body)
		}
	}
	if strings.Contains(issue.Body, splitSecret) || strings.Contains(issue.Title, splitSecret) {
		t.Fatalf("the changed secret reached the issue:\n%s", issue.Body)
	}

	// English names the same sources.
	task, err = pf.svc.CreateFromSetupSplit(ctx, SetupSplitInput{Language: "en", Request: req})
	issue = pf.tracker.issues[strings.TrimPrefix(string(task.IssueRef), "github:")]
	if err != nil || !strings.HasPrefix(issue.Title, "Repository harness revert: put 5 items") ||
		!strings.Contains(issue.Body, "changed (version 3) → local file `"+local+"`") || strings.Contains(issue.Body, splitSecret) {
		t.Fatalf("English: %+v, %v, title %q\n%s", task, err, issue.Title, issue.Body)
	}
}

func TestCreateFromSetupSplitCellsStayOneLine(t *testing.T) {
	entries := splitEntries()[:1]
	entries[0].RepoPath = ".claude/agents/a|b`c\nd.md"
	_, body := setupSplitCleanupText("en", splitRequest(ladosetup.SplitTaskCleanup, entries...))
	if !strings.Contains(body, "| 1 | `.claude/agents/a b c d.md` |") {
		t.Fatalf("body = %s", body)
	}
}

func TestCreateFromSetupSplitPlanRequestFailureOnlyWarns(t *testing.T) {
	// Without plan workers the task is still created.
	fx := newGitHubTaskFixture(t)
	task, err := fx.svc.CreateFromSetupSplit(context.Background(), SetupSplitInput{
		Request: splitRequest(ladosetup.SplitTaskCleanup, splitEntries()[0]),
	})
	if err != nil || task.IssueRef == "" {
		t.Fatalf("task = %+v, err = %v; want the task despite the plan request", task, err)
	}
	// An empty language writes Korean, LADO's default.
	if title := fx.tracker.issues["acme/demo#1"].Title; !strings.HasPrefix(title, "저장소 하네스 정리") {
		t.Fatalf("title = %q", title)
	}
}

func TestCreateFromSetupSplitReturnsTheUnconfirmedTask(t *testing.T) {
	fx := newGitHubTaskFixture(t)
	fx.tracker.lostAnswer = errors.New("connection reset by peer")
	fx.tracker.listErr = errors.New("rate limited")
	task, err := fx.svc.CreateFromSetupSplit(context.Background(), SetupSplitInput{
		Request: splitRequest(ladosetup.SplitTaskCleanup, splitEntries()[0]),
	})
	if apiCode(err) != "LADO_ISSUE_CREATE_UNCONFIRMED" || task.ID == "" || task.IssueRef != "" {
		t.Fatalf("task = %+v, err = %v; want the pending task with the unconfirmed error", task, err)
	}
}

func TestCreateFromSetupSplitRefusesWhatIsNoSplitTask(t *testing.T) {
	fx := newGitHubTaskFixture(t)
	ctx := context.Background()
	req := splitRequest("other", splitEntries()[0])
	if _, err := fx.svc.CreateFromSetupSplit(ctx, SetupSplitInput{Request: req}); apiCode(err) != "LADO_SETUP_SPLIT_INVALID" {
		t.Fatalf("unknown kind: err = %v", err)
	}
	req = splitRequest(ladosetup.SplitTaskCleanup)
	req.Split.ProjectID = ""
	if _, err := fx.svc.CreateFromSetupSplit(ctx, SetupSplitInput{Request: req}); apiCode(err) != "LADO_SETUP_SPLIT_INVALID" {
		t.Fatalf("no project: err = %v", err)
	}
	if len(fx.tracker.issues) != 0 {
		t.Fatalf("issues = %v, want none", fx.tracker.issues)
	}
}

func TestSetupSplitRepositoriesNeedsLadoMode(t *testing.T) {
	fx := newGitHubTaskFixture(t)
	ctx := context.Background()
	repos, err := fx.svc.SetupSplitRepositories(ctx, "demo")
	if err != nil || len(repos) != 1 || repos[0].Repo.Native != "acme/demo" {
		t.Fatalf("repos = %+v, %v", repos, err)
	}
	if _, err := fx.store.SetLadoMode(ctx, "demo", false, taskEpoch); err != nil {
		t.Fatalf("turn LADO mode off: %v", err)
	}
	if _, err := fx.svc.SetupSplitRepositories(ctx, "demo"); apiCode(err) != "LADO_MODE_OFF" {
		t.Fatalf("LADO mode off: err = %v", err)
	}
}
