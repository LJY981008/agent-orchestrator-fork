package ladoselfwatch

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

func fileRequireInvalid(t *testing.T, err error, field string) {
	t.Helper()
	var invalid *domain.LadoSelfWatchInvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("err = %v, want an invalid report", err)
	}
	if invalid.Field != field {
		t.Fatalf("field = %q, want %q (%v)", invalid.Field, field, err)
	}
}

func TestFileReportCreatesOneIssueAndRequestsThePlan(t *testing.T) {
	h := fileNewHarness(t)
	h.analyzing(1)
	inc, err := h.svc.SubmitReport(context.Background(), 1, fileSession, fileReport(1, "", false))
	if err != nil {
		t.Fatalf("SubmitReport: %v", err)
	}
	if got := h.tasks.createCount(); got != 1 {
		t.Fatalf("creates = %d, want 1", got)
	}
	in := h.tasks.lastCreate(t)
	if !strings.Contains(in.Body, "## 원인 후보") || !strings.Contains(in.Body, "backend/internal/service/chat/send.go:42") {
		t.Fatalf("body lacks the causes and their file:line:\n%s", in.Body)
	}
	if in.Repository != fileSelfRepo || in.ProjectID != fileSelfProject {
		t.Fatalf("issue input = %+v", in)
	}
	if strings.HasPrefix(in.Title, "[upstream 후보]") || !strings.HasPrefix(in.Title, "자가 개선: ") {
		t.Fatalf("title = %q", in.Title)
	}
	if inc.State != domain.LadoSelfIncidentFiled || inc.TaskID != "self-task-1" || inc.IssueRef != "github:example-owner/lado-fork#101" {
		t.Fatalf("incident = %+v", inc)
	}
	if got := h.plans.count(); got != 1 {
		t.Fatalf("plan requests = %d, want 1", got)
	}
	if h.plans.requests[0].TaskID != "self-task-1" {
		t.Fatalf("plan request = %+v", h.plans.requests[0])
	}
	if inc.AutoPlanRequestedAt.IsZero() || inc.AutoPlanHeld != "" {
		t.Fatalf("auto plan = %v %q", inc.AutoPlanRequestedAt, inc.AutoPlanHeld)
	}
	if keys := h.notices.keys(); !slices.Equal(keys, []string{"self:1:github:example-owner/lado-fork#101"}) {
		t.Fatalf("notices = %v", keys)
	}

	// The loop files nothing more.
	for range 3 {
		h.svc.svcTick(context.Background())
	}
	if got := h.tasks.createCount(); got != 1 {
		t.Fatalf("creates after the loop = %d, want 1", got)
	}
	if got := h.plans.count(); got != 1 {
		t.Fatalf("plan requests after the loop = %d, want 1", got)
	}
}

func TestFileAutoPlanOffRequestsNoPlan(t *testing.T) {
	h := fileNewHarness(t)
	h.store.setSettings(func(s *domain.LadoSelfWatchSettings) { s.AutoPlan = false })
	h.analyzing(1)
	inc, err := h.svc.SubmitReport(context.Background(), 1, fileSession, fileReport(1, "", false))
	if err != nil {
		t.Fatalf("SubmitReport: %v", err)
	}
	if got := h.plans.count(); got != 0 {
		t.Fatalf("plan requests = %d, want 0", got)
	}
	if inc.AutoPlanHeld != domain.LadoLogAutoPlanHeldOff || !inc.AutoPlanRequestedAt.IsZero() {
		t.Fatalf("auto plan = %v %q, want held off", inc.AutoPlanRequestedAt, inc.AutoPlanHeld)
	}
	if got := len(h.notices.keys()); got != 1 {
		t.Fatalf("notices = %d, want 1", got)
	}
}

func TestFileAutoPlanCapHoldsThePlan(t *testing.T) {
	h := fileNewHarness(t)
	h.store.extraPlans = 2
	h.analyzing(1)
	inc, err := h.svc.SubmitReport(context.Background(), 1, fileSession, fileReport(1, "", false))
	if err != nil {
		t.Fatalf("SubmitReport: %v", err)
	}
	if h.plans.count() != 0 || inc.AutoPlanHeld != domain.LadoLogAutoPlanHeldCap {
		t.Fatalf("plans = %d, held = %q", h.plans.count(), inc.AutoPlanHeld)
	}
}

func TestFileDuplicateOfAnOpenTaskLinksIt(t *testing.T) {
	h := fileNewHarness(t)
	const ref = "github:example-owner/lado-fork#7"
	h.store.putTask(domain.LadoTask{ID: "open-task", ProjectID: fileSelfProject, IssueRef: ref, Issue: domain.LadoObservedIssue{State: domain.IssueOpen}})
	h.analyzing(1, ref, "github:example-owner/lado-fork#9")
	inc, err := h.svc.SubmitReport(context.Background(), 1, fileSession, fileReport(1, ref, false))
	if err != nil {
		t.Fatalf("SubmitReport: %v", err)
	}
	if inc.State != domain.LadoSelfIncidentLinked || inc.LinkedTaskID != "open-task" || inc.DuplicateOf != ref {
		t.Fatalf("incident = %+v", inc)
	}
	if h.tasks.createCount() != 0 || h.plans.count() != 0 {
		t.Fatalf("creates = %d, plans = %d, want none", h.tasks.createCount(), h.plans.count())
	}
	if keys := h.notices.keys(); !slices.Equal(keys, []string{"self_linked:1:" + ref}) {
		t.Fatalf("notices = %v", keys)
	}
}

func TestFileDuplicateOfAnIssueWithoutACardLinksNoTask(t *testing.T) {
	h := fileNewHarness(t)
	const ref = "github:example-owner/lado-fork#9"
	h.analyzing(1, "github:example-owner/lado-fork#7", ref)
	// The tracker is not read again when the report comes: its failure and
	// the issue's closing do not matter.
	h.tasks.importErr = errors.New("tracker down")
	inc, err := h.svc.SubmitReport(context.Background(), 1, fileSession, fileReport(1, "github:Example-Owner/LADO-fork#9", false))
	if err != nil {
		t.Fatalf("SubmitReport: %v", err)
	}
	if inc.State != domain.LadoSelfIncidentLinked || inc.LinkedTaskID != "" || inc.DuplicateOf != ref {
		t.Fatalf("incident = %+v", inc)
	}
	if h.tasks.createCount() != 0 || h.tasks.importCalls != 0 {
		t.Fatalf("creates = %d, tracker reads = %d, want none", h.tasks.createCount(), h.tasks.importCalls)
	}
}

func TestFileDuplicateOutsideTheCandidatesIsRefused(t *testing.T) {
	h := fileNewHarness(t)
	h.analyzing(1, "github:example-owner/lado-fork#7")
	_, err := h.svc.SubmitReport(context.Background(), 1, fileSession, fileReport(1, "github:example-owner/lado-fork#8", false))
	fileRequireInvalid(t, err, "duplicate_of")
	if inc := h.store.incident(t, 1); inc.State != domain.LadoSelfIncidentAnalyzing {
		t.Fatalf("state = %s, want analyzing", inc.State)
	}
	if h.tasks.createCount() != 0 {
		t.Fatal("an issue was created")
	}
}

func TestFileReportOfAnotherSessionIsClosed(t *testing.T) {
	h := fileNewHarness(t)
	h.analyzing(1)
	_, err := h.svc.SubmitReport(context.Background(), 1, "other-session", fileReport(1, "", false))
	if !errors.Is(err, domain.ErrLadoSelfIncidentChanged) {
		t.Fatalf("err = %v, want ErrLadoSelfIncidentChanged", err)
	}
	h.store.put(domain.LadoSelfIncident{ID: 2, ProjectID: fileSelfProject, State: domain.LadoSelfIncidentQueued})
	if _, err := h.svc.SubmitReport(context.Background(), 2, fileSession, fileReport(2, "", false)); !errors.Is(err, domain.ErrLadoSelfIncidentChanged) {
		t.Fatalf("queued incident: err = %v, want ErrLadoSelfIncidentChanged", err)
	}
	if _, err := h.svc.SubmitReport(context.Background(), 3, fileSession, fileReport(3, "", false)); !errors.Is(err, domain.ErrLadoSelfIncidentNotFound) {
		t.Fatalf("unknown incident: err = %v, want ErrLadoSelfIncidentNotFound", err)
	}
	if h.tasks.createCount() != 0 {
		t.Fatal("an issue was created")
	}
}

func TestFileReportOfAnotherIncidentIsInvalid(t *testing.T) {
	h := fileNewHarness(t)
	h.analyzing(1)
	_, err := h.svc.SubmitReport(context.Background(), 1, fileSession, fileReport(5, "", false))
	fileRequireInvalid(t, err, "incident")
	_, err = h.svc.SubmitReport(context.Background(), 1, fileSession, "no front matter")
	fileRequireInvalid(t, err, "content")
}

func TestFilePendingTaskIsFiledOnceAndGetsItsRefLater(t *testing.T) {
	h := fileNewHarness(t)
	h.tasks.create = func(n int, in domain.LadoSelfIssueInput) (domain.LadoTask, error) {
		task, _ := fileCreateWithRef(n, in)
		task.IssueRef = ""
		return task, errors.New("issue creation is still pending")
	}
	h.analyzing(1)
	inc, err := h.svc.SubmitReport(context.Background(), 1, fileSession, fileReport(1, "", false))
	if err != nil {
		t.Fatalf("SubmitReport: %v", err)
	}
	if inc.State != domain.LadoSelfIncidentFiled || inc.TaskID != "self-task-1" || inc.IssueRef != "" {
		t.Fatalf("incident = %+v, want filed with its task and no ref", inc)
	}
	for range 4 {
		h.svc.svcTick(context.Background())
	}
	if got := h.tasks.createCount(); got != 1 {
		t.Fatalf("creates = %d, want 1", got)
	}
	if h.plans.count() != 0 || len(h.notices.keys()) != 0 {
		t.Fatalf("plans = %d, notices = %v before the ref", h.plans.count(), h.notices.keys())
	}

	task, _, _ := h.store.LadoTask(context.Background(), "self-task-1")
	task.IssueRef = "github:example-owner/lado-fork#140"
	h.store.putTask(task)
	h.svc.svcTick(context.Background())
	h.svc.svcTick(context.Background())
	inc = h.store.incident(t, 1)
	if inc.IssueRef != task.IssueRef {
		t.Fatalf("issue ref = %q, want %q", inc.IssueRef, task.IssueRef)
	}
	if got := h.tasks.createCount(); got != 1 {
		t.Fatalf("creates = %d, want 1", got)
	}
	if got := h.plans.count(); got != 1 {
		t.Fatalf("plan requests = %d, want 1", got)
	}
	if keys := h.notices.keys(); !slices.Equal(keys, []string{"self:1:github:example-owner/lado-fork#140"}) {
		t.Fatalf("notices = %v", keys)
	}
}

func TestFileNoTaskHoldsAndTheLoopCreatesAgain(t *testing.T) {
	h := fileNewHarness(t)
	h.tasks.create = func(int, domain.LadoSelfIssueInput) (domain.LadoTask, error) {
		return domain.LadoTask{}, errors.New("tracker down")
	}
	h.analyzing(1)
	inc, err := h.svc.SubmitReport(context.Background(), 1, fileSession, fileReport(1, "", false))
	if err != nil {
		t.Fatalf("SubmitReport: %v", err)
	}
	if inc.State != domain.LadoSelfIncidentHeld || inc.Held != domain.LadoSelfHoldCreateFailed {
		t.Fatalf("incident = %s/%s, want held create_failed", inc.State, inc.Held)
	}
	h.tasks.create = nil
	h.svc.svcTick(context.Background())
	inc = h.store.incident(t, 1)
	if inc.State != domain.LadoSelfIncidentFiled || inc.TaskID == "" {
		t.Fatalf("incident = %+v, want filed", inc)
	}
	if got := h.tasks.createCount(); got != 2 {
		t.Fatalf("creates = %d, want 2", got)
	}
}

func TestFileUnwrittenLinkIsWrittenWithoutASecondTask(t *testing.T) {
	h := fileNewHarness(t)
	h.store.linkErr = errors.New("database is locked")
	h.analyzing(1)
	if _, err := h.svc.SubmitReport(context.Background(), 1, fileSession, fileReport(1, "", false)); err != nil {
		t.Fatalf("SubmitReport: %v", err)
	}
	if inc := h.store.incident(t, 1); inc.State != domain.LadoSelfIncidentAnalyzed {
		t.Fatalf("state = %s, want analyzed", inc.State)
	}
	h.store.linkErr = nil
	h.svc.svcTick(context.Background())
	inc := h.store.incident(t, 1)
	if inc.State != domain.LadoSelfIncidentFiled || inc.TaskID != "self-task-1" {
		t.Fatalf("incident = %+v, want filed with the first task", inc)
	}
	if got := h.tasks.createCount(); got != 1 {
		t.Fatalf("creates = %d, want 1", got)
	}
}

func TestFileUpstreamCandidateTitle(t *testing.T) {
	h := fileNewHarness(t)
	h.analyzing(1)
	if _, err := h.svc.SubmitReport(context.Background(), 1, fileSession, fileReport(1, "", true)); err != nil {
		t.Fatalf("SubmitReport: %v", err)
	}
	in := h.tasks.lastCreate(t)
	if !strings.HasPrefix(in.Title, "[upstream 후보] 자가 개선: ") {
		t.Fatalf("title = %q", in.Title)
	}
	if in.Repository != fileSelfRepo {
		t.Fatalf("repository = %q, want the settings' one", in.Repository)
	}
}

func TestFileDailyIssueCapHoldsAndNotifiesOnce(t *testing.T) {
	h := fileNewHarness(t)
	h.store.extraIssues = 3
	h.analyzing(1)
	inc, err := h.svc.SubmitReport(context.Background(), 1, fileSession, fileReport(1, "", false))
	if err != nil {
		t.Fatalf("SubmitReport: %v", err)
	}
	if inc.State != domain.LadoSelfIncidentHeld || inc.Held != domain.LadoSelfHoldIssueCap {
		t.Fatalf("incident = %s/%s, want held issue_cap", inc.State, inc.Held)
	}
	h.svc.svcTick(context.Background())
	h.svc.svcTick(context.Background())
	if h.tasks.createCount() != 0 || h.plans.count() != 0 {
		t.Fatalf("creates = %d, plans = %d, want none", h.tasks.createCount(), h.plans.count())
	}
	if keys := h.notices.keys(); !slices.Equal(keys, []string{"self_cap:lado-self:2026-12-17"}) {
		t.Fatalf("notices = %v", keys)
	}

	// Under the cap again, the loop files it.
	h.store.extraIssues = 0
	h.svc.svcTick(context.Background())
	if inc := h.store.incident(t, 1); inc.State != domain.LadoSelfIncidentFiled {
		t.Fatalf("state = %s, want filed", inc.State)
	}
}

func TestFileTwoFailedAnalysesFileTheEvidence(t *testing.T) {
	h := fileNewHarness(t)
	ctx := context.Background()
	h.analyzing(1)
	if err := h.svc.FailSelfAnalysis(ctx, 1, domain.LadoSelfAnalysisTimedOut, "30 minutes"); err != nil {
		t.Fatalf("first FailSelfAnalysis: %v", err)
	}
	if inc := h.store.incident(t, 1); inc.State != domain.LadoSelfIncidentQueued {
		t.Fatalf("state after the first failure = %s, want queued", inc.State)
	}
	if h.tasks.createCount() != 0 {
		t.Fatal("an issue was created after the first failure")
	}
	attempt, err := h.svc.BeginSelfAnalysis(ctx, 1)
	if err != nil || attempt != 2 {
		t.Fatalf("BeginSelfAnalysis = %d, %v", attempt, err)
	}
	if err := h.svc.FailSelfAnalysis(ctx, 1, domain.LadoSelfAnalysisNoReport, ""); err != nil {
		t.Fatalf("second FailSelfAnalysis: %v", err)
	}
	if got := h.tasks.createCount(); got != 1 {
		t.Fatalf("creates = %d, want 1", got)
	}
	in := h.tasks.lastCreate(t)
	if !strings.Contains(in.Body, "분석하지 못했다: no_report") {
		t.Fatalf("body lacks the failure:\n%s", in.Body)
	}
	if strings.Contains(in.Body, "## 원인 후보") {
		t.Fatalf("an evidence-only issue has causes:\n%s", in.Body)
	}
	if inc := h.store.incident(t, 1); inc.State != domain.LadoSelfIncidentFiled {
		t.Fatalf("state = %s, want filed", inc.State)
	}
}

func TestFileModeOffHoldsUntilItIsOn(t *testing.T) {
	h := fileNewHarness(t)
	h.store.modeOff[fileSelfProject] = true
	h.analyzing(1)
	inc, err := h.svc.SubmitReport(context.Background(), 1, fileSession, fileReport(1, "", false))
	if err != nil {
		t.Fatalf("SubmitReport: %v", err)
	}
	if inc.State != domain.LadoSelfIncidentHeld || inc.Held != domain.LadoSelfHoldModeOff {
		t.Fatalf("incident = %s/%s, want held mode_off", inc.State, inc.Held)
	}
	h.svc.svcTick(context.Background())
	if h.tasks.createCount() != 0 {
		t.Fatal("an issue was created while the LADO mode was off")
	}
	h.store.mu.Lock()
	h.store.modeOff[fileSelfProject] = false
	h.store.mu.Unlock()
	h.svc.svcTick(context.Background())
	if inc := h.store.incident(t, 1); inc.State != domain.LadoSelfIncidentFiled {
		t.Fatalf("state = %s, want filed", inc.State)
	}
}

func TestFileIgnoredHeldIncidentIsNotFiled(t *testing.T) {
	h := fileNewHarness(t)
	h.store.put(domain.LadoSelfIncident{
		ID: 1, ProjectID: fileSelfProject, State: domain.LadoSelfIncidentHeld, Held: domain.LadoSelfHoldIssueCap,
		Analysis: "## 원인 후보\n1. x", Ignored: true, AnalysisAttempts: 1,
	})
	h.svc.svcTick(context.Background())
	if h.tasks.createCount() != 0 {
		t.Fatal("an ignored incident was filed")
	}
}

func TestFileStartRunsTheLoopUntilStopped(t *testing.T) {
	h := fileNewHarness(t)
	h.store.put(domain.LadoSelfIncident{
		ID: 1, ProjectID: fileSelfProject, Kind: "x", State: domain.LadoSelfIncidentAnalyzed,
		Analysis: "## 원인 후보\n1. x — `a.go:1`", AnalysisAttempts: 1,
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := h.svc.Start(ctx)
	for range 1000 {
		if h.store.incident(t, 1).State == domain.LadoSelfIncidentFiled {
			break
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done
	if inc := h.store.incident(t, 1); inc.State != domain.LadoSelfIncidentFiled {
		t.Fatalf("state = %s, want filed by the first pass", inc.State)
	}
}
