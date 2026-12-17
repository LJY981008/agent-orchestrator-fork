package ladoselfwatch

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

func analysisIDs(incidents []domain.LadoSelfIncident) []domain.LadoSelfIncidentID {
	var ids []domain.LadoSelfIncidentID
	for _, inc := range incidents {
		ids = append(ids, inc.ID)
	}
	return ids
}

func analysisQueued(id domain.LadoSelfIncidentID, project domain.ProjectID) domain.LadoSelfIncident {
	return domain.LadoSelfIncident{
		ID: id, ProjectID: project, State: domain.LadoSelfIncidentQueued,
		Source: domain.LadoSelfSourceDaemonLog, Level: domain.LadoSelfLevelError,
		Kind: "chat: send failed", Samples: []string{"chat: send failed"}, CycleCount: 3, Count: 3,
	}
}

func TestAnalysisQueueSplitsRunningFromWaiting(t *testing.T) {
	h := fileNewHarness(t)
	h.store.put(analysisQueued(3, fileSelfProject))
	h.analyzing(2)
	noSession := analysisQueued(1, fileSelfProject)
	noSession.State, noSession.AnalysisAttempts = domain.LadoSelfIncidentAnalyzing, 1
	h.store.put(noSession)
	h.store.put(analysisQueued(4, fileOtherProject))

	queue, err := h.svc.SelfAnalysisQueue(context.Background())
	if err != nil {
		t.Fatalf("SelfAnalysisQueue: %v", err)
	}
	if !queue.Settings.Enabled || queue.Settings.ProjectID != fileSelfProject {
		t.Fatalf("settings = %+v", queue.Settings)
	}
	if got := analysisIDs(queue.Queued); !slices.Equal(got, []domain.LadoSelfIncidentID{1, 3}) {
		t.Fatalf("queued = %v, want [1 3]", got)
	}
	if got := analysisIDs(queue.Running); !slices.Equal(got, []domain.LadoSelfIncidentID{2}) {
		t.Fatalf("running = %v, want [2]", got)
	}
}

func TestAnalysisQueueOffListsEveryRunningAnalysis(t *testing.T) {
	h := fileNewHarness(t)
	h.store.setSettings(func(s *domain.LadoSelfWatchSettings) { s.Enabled = false })
	h.analyzing(1)
	other := analysisQueued(2, fileOtherProject)
	other.State, other.AnalysisSessionID = domain.LadoSelfIncidentAnalyzing, "s-2"
	h.store.put(other)
	h.store.put(analysisQueued(3, fileSelfProject))

	queue, err := h.svc.SelfAnalysisQueue(context.Background())
	if err != nil {
		t.Fatalf("SelfAnalysisQueue: %v", err)
	}
	if queue.Settings.Enabled || len(queue.Queued) != 0 {
		t.Fatalf("queue = %+v, want off with nothing queued", queue)
	}
	if got := analysisIDs(queue.Running); !slices.Equal(got, []domain.LadoSelfIncidentID{1, 2}) {
		t.Fatalf("running = %v, want [1 2]", got)
	}
}

func TestAnalysisPromptListsBothCandidateListsAndRecordsThem(t *testing.T) {
	h := fileNewHarness(t)
	ctx := context.Background()
	const taskRef, cardlessRef = "github:example-owner/lado-fork#7", "github:example-owner/lado-fork#9"
	h.store.putTask(domain.LadoTask{ID: "open-task", ProjectID: fileSelfProject, IssueRef: taskRef, Issue: domain.LadoObservedIssue{Title: "chat 전송 재시도", State: domain.IssueOpen}})
	h.store.putTask(domain.LadoTask{ID: "closed-task", ProjectID: fileSelfProject, IssueRef: "github:example-owner/lado-fork#3", Issue: domain.LadoObservedIssue{State: domain.IssueDone}})
	h.store.putTask(domain.LadoTask{ID: "cancelled-task", ProjectID: fileSelfProject, IssueRef: "github:example-owner/lado-fork#4", Issue: domain.LadoObservedIssue{State: domain.IssueOpen}, CancelledAt: h.now})
	h.tasks.importable = []ladotask.ImportableIssue{{
		Issue: domain.Issue{
			ID:    domain.TrackerID{Provider: domain.TrackerProviderGitHub, Native: "example-owner/lado-fork#9"},
			Title: "로그 감시 경고", State: domain.IssueOpen,
		},
	}}
	inc := analysisQueued(1, fileSelfProject)
	inc.Samples = []string{"dial 192.0.2.10: connection refused (Acme Corp)"}
	h.store.put(inc)

	prompt, err := h.svc.SelfAnalysisPrompt(ctx, 1)
	if err != nil {
		t.Fatalf("SelfAnalysisPrompt: %v", err)
	}
	for _, want := range []string{taskRef, "작업 open-task", cardlessRef, domain.LadoSelfReportCommandExample(1), "## 원인 후보", "세션 0개, 작업 0개"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt lacks %q:\n%s", want, prompt)
		}
	}
	for _, unwanted := range []string{"lado-fork#3", "lado-fork#4", "192.0.2.10", "Acme Corp", "읽지 못했습니다"} {
		if strings.Contains(prompt, unwanted) {
			t.Fatalf("prompt has %q:\n%s", unwanted, prompt)
		}
	}

	attempt, err := h.svc.BeginSelfAnalysis(ctx, 1)
	if err != nil || attempt != 1 {
		t.Fatalf("BeginSelfAnalysis = %d, %v", attempt, err)
	}
	got := h.store.incident(t, 1).DuplicateCandidates
	if !slices.Equal(got, []domain.IssueID{taskRef, cardlessRef}) {
		t.Fatalf("candidates = %v", got)
	}
}

func TestAnalysisPromptWithoutTheTrackerListsTheTasksOnly(t *testing.T) {
	h := fileNewHarness(t)
	const taskRef = "github:example-owner/lado-fork#7"
	h.store.putTask(domain.LadoTask{ID: "open-task", ProjectID: fileSelfProject, IssueRef: taskRef, Issue: domain.LadoObservedIssue{State: domain.IssueOpen}})
	h.tasks.importErr = errors.New("tracker down")
	h.analyzing(1)

	prompt, err := h.svc.SelfAnalysisPrompt(context.Background(), 1)
	if err != nil {
		t.Fatalf("SelfAnalysisPrompt: %v", err)
	}
	if !strings.Contains(prompt, "읽지 못했습니다") || !strings.Contains(prompt, taskRef) {
		t.Fatalf("prompt does not say the issues could not be read:\n%s", prompt)
	}
	// An attempt already runs: the candidates are recorded at once.
	if got := h.store.incident(t, 1).DuplicateCandidates; !slices.Equal(got, []domain.IssueID{taskRef}) {
		t.Fatalf("candidates = %v", got)
	}
}

func TestAnalysisPromptNoCandidatesSaysNone(t *testing.T) {
	h := fileNewHarness(t)
	h.store.put(analysisQueued(1, fileSelfProject))
	prompt, err := h.svc.SelfAnalysisPrompt(context.Background(), 1)
	if err != nil {
		t.Fatalf("SelfAnalysisPrompt: %v", err)
	}
	if !strings.Contains(prompt, "- 없음") {
		t.Fatalf("prompt:\n%s", prompt)
	}
	if _, err := h.svc.BeginSelfAnalysis(context.Background(), 1); err != nil {
		t.Fatalf("BeginSelfAnalysis: %v", err)
	}
	if got := h.store.incident(t, 1).DuplicateCandidates; len(got) != 0 {
		t.Fatalf("candidates = %v, want none", got)
	}
}

func TestAnalysisBeginAfterALostSessionCountsTheFailedAttempt(t *testing.T) {
	h := fileNewHarness(t)
	inc := analysisQueued(1, fileSelfProject)
	inc.State, inc.AnalysisAttempts = domain.LadoSelfIncidentAnalyzing, 1
	h.store.put(inc)
	attempt, err := h.svc.BeginSelfAnalysis(context.Background(), 1)
	if err != nil || attempt != 2 {
		t.Fatalf("BeginSelfAnalysis = %d, %v, want 2", attempt, err)
	}
	if got := h.store.incident(t, 1); got.State != domain.LadoSelfIncidentAnalyzing || got.AnalysisFailure != domain.LadoSelfAnalysisSpawnFailed {
		t.Fatalf("incident = %s/%q", got.State, got.AnalysisFailure)
	}

	// The last attempt lost too: no third attempt, the evidence is filed.
	_, err = h.svc.BeginSelfAnalysis(context.Background(), 1)
	if !errors.Is(err, domain.ErrLadoSelfIncidentChanged) {
		t.Fatalf("err = %v, want ErrLadoSelfIncidentChanged", err)
	}
	if got := h.tasks.createCount(); got != 1 {
		t.Fatalf("creates = %d, want 1", got)
	}
}

func TestAnalysisPromptAfterALostStartRecordsTheCandidatesOnTheNewAttempt(t *testing.T) {
	h := fileNewHarness(t)
	ctx := context.Background()
	const taskRef = "github:example-owner/lado-fork#7"
	h.store.putTask(domain.LadoTask{ID: "open-task", ProjectID: fileSelfProject, IssueRef: taskRef, Issue: domain.LadoObservedIssue{State: domain.IssueOpen}})
	// The first attempt began but its session never started.
	inc := analysisQueued(1, fileSelfProject)
	inc.State, inc.AnalysisAttempts = domain.LadoSelfIncidentAnalyzing, 1
	h.store.put(inc)

	prompt, err := h.svc.SelfAnalysisPrompt(ctx, 1)
	if err != nil {
		t.Fatalf("SelfAnalysisPrompt: %v", err)
	}
	if !strings.Contains(prompt, taskRef) {
		t.Fatalf("prompt lacks %q:\n%s", taskRef, prompt)
	}
	attempt, err := h.svc.BeginSelfAnalysis(ctx, 1)
	if err != nil || attempt != 2 {
		t.Fatalf("BeginSelfAnalysis = %d, %v, want 2", attempt, err)
	}
	if got := h.store.incident(t, 1).DuplicateCandidates; !slices.Equal(got, []domain.IssueID{taskRef}) {
		t.Fatalf("candidates of attempt 2 = %v, want [%s]", got, taskRef)
	}
}

func TestAnalysisStartRecordsTheSessionAndGrantsOnlyBefore(t *testing.T) {
	h := fileNewHarness(t)
	ctx := context.Background()
	h.store.put(analysisQueued(1, fileSelfProject))
	attempt, err := h.svc.BeginSelfAnalysis(ctx, 1)
	if err != nil {
		t.Fatalf("BeginSelfAnalysis: %v", err)
	}
	cases := []struct {
		name    string
		project domain.ProjectID
		attempt int
		want    bool
	}{
		{"this attempt", fileSelfProject, attempt, true},
		{"another attempt", fileSelfProject, attempt + 1, false},
		{"another project", fileOtherProject, attempt, false},
	}
	for _, c := range cases {
		got, err := h.svc.SelfAnalysisGranted(ctx, c.project, 1, c.attempt)
		if err != nil || got != c.want {
			t.Fatalf("%s: granted = %t, %v, want %t", c.name, got, err, c.want)
		}
	}
	if err := h.svc.StartSelfAnalysis(ctx, 1, attempt, fileSession); err != nil {
		t.Fatalf("StartSelfAnalysis: %v", err)
	}
	if got := h.store.incident(t, 1).AnalysisSessionID; got != fileSession {
		t.Fatalf("session = %q", got)
	}
	if got, _ := h.svc.SelfAnalysisGranted(ctx, fileSelfProject, 1, attempt); got {
		t.Fatal("granted again after the session was recorded")
	}
	if got, _ := h.svc.SelfAnalysisGranted(ctx, fileSelfProject, 9, 1); got {
		t.Fatal("granted an unknown incident")
	}
	h.store.setSettings(func(s *domain.LadoSelfWatchSettings) { s.Enabled = false })
	h.store.put(analysisQueued(2, fileSelfProject))
	if _, err := h.svc.BeginSelfAnalysis(ctx, 2); err != nil {
		t.Fatalf("BeginSelfAnalysis: %v", err)
	}
	if got, _ := h.svc.SelfAnalysisGranted(ctx, fileSelfProject, 2, 1); got {
		t.Fatal("granted while self-watch is off")
	}
}

func TestAnalysisFailOnAQueuedIncident(t *testing.T) {
	h := fileNewHarness(t)
	ctx := context.Background()
	h.store.put(analysisQueued(1, fileSelfProject))
	if err := h.svc.FailSelfAnalysis(ctx, 1, domain.LadoSelfAnalysisModeOff, ""); err != nil {
		t.Fatalf("FailSelfAnalysis: %v", err)
	}
	if got := h.store.incident(t, 1); got.State != domain.LadoSelfIncidentHeld || got.Held != domain.LadoSelfHoldModeOff || got.AnalysisAttempts != 0 {
		t.Fatalf("incident = %s/%s attempts %d, want held mode_off without an attempt", got.State, got.Held, got.AnalysisAttempts)
	}

	h.store.put(analysisQueued(2, fileSelfProject))
	if err := h.svc.FailSelfAnalysis(ctx, 2, domain.LadoSelfAnalysisAgentUnsupported, "codex"); err != nil {
		t.Fatalf("FailSelfAnalysis: %v", err)
	}
	if got := h.store.incident(t, 2); got.State != domain.LadoSelfIncidentQueued || got.AnalysisAttempts != 1 || got.AnalysisFailure != domain.LadoSelfAnalysisAgentUnsupported {
		t.Fatalf("incident = %s attempts %d %q", got.State, got.AnalysisAttempts, got.AnalysisFailure)
	}

	// An incident that moved on is left as it is.
	filed := analysisQueued(3, fileSelfProject)
	filed.State, filed.TaskID = domain.LadoSelfIncidentFiled, "t"
	h.store.put(filed)
	if err := h.svc.FailSelfAnalysis(ctx, 3, domain.LadoSelfAnalysisTimedOut, ""); err != nil {
		t.Fatalf("FailSelfAnalysis: %v", err)
	}
	if got := h.store.incident(t, 3); got.State != domain.LadoSelfIncidentFiled {
		t.Fatalf("state = %s", got.State)
	}
	if err := h.svc.FailSelfAnalysis(ctx, 9, domain.LadoSelfAnalysisTimedOut, ""); !errors.Is(err, domain.ErrLadoSelfIncidentNotFound) {
		t.Fatalf("unknown incident: err = %v", err)
	}
}

func TestAnalysisLastFailureWhileOffIsHeldAndFiledLater(t *testing.T) {
	h := fileNewHarness(t)
	ctx := context.Background()
	inc := analysisQueued(1, fileSelfProject)
	inc.State, inc.AnalysisAttempts, inc.AnalysisSessionID = domain.LadoSelfIncidentAnalyzing, 2, fileSession
	h.store.put(inc)
	h.store.setSettings(func(s *domain.LadoSelfWatchSettings) { s.Enabled = false })
	if err := h.svc.FailSelfAnalysis(ctx, 1, domain.LadoSelfAnalysisDisabled, ""); err != nil {
		t.Fatalf("FailSelfAnalysis: %v", err)
	}
	if got := h.store.incident(t, 1); got.State != domain.LadoSelfIncidentHeld || got.Held != domain.LadoSelfHoldModeOff {
		t.Fatalf("incident = %s/%s, want held mode_off", got.State, got.Held)
	}
	h.store.setSettings(func(s *domain.LadoSelfWatchSettings) { s.Enabled = true })
	h.svc.svcTick(ctx)
	if got := h.store.incident(t, 1); got.State != domain.LadoSelfIncidentFiled {
		t.Fatalf("state = %s, want filed", got.State)
	}
	if !strings.Contains(h.tasks.lastCreate(t).Body, "분석하지 못했다: disabled") {
		t.Fatalf("body:\n%s", h.tasks.lastCreate(t).Body)
	}
}

func TestAnalysisHeldFailedAttemptIsQueuedUnderTheCap(t *testing.T) {
	h := fileNewHarness(t)
	inc := analysisQueued(1, fileSelfProject)
	inc.State, inc.Held, inc.AnalysisAttempts, inc.AnalysisFailure = domain.LadoSelfIncidentHeld, domain.LadoSelfHoldAnalysisCap, 1, domain.LadoSelfAnalysisTimedOut
	h.store.put(inc)
	h.store.begins = []time.Time{h.now, h.now, h.now}
	h.svc.svcTick(context.Background())
	if got := h.store.incident(t, 1); got.State != domain.LadoSelfIncidentHeld {
		t.Fatalf("state = %s, want held at the analysis cap", got.State)
	}
	h.store.begins = nil
	h.svc.svcTick(context.Background())
	if got := h.store.incident(t, 1); got.State != domain.LadoSelfIncidentQueued {
		t.Fatalf("state = %s, want queued", got.State)
	}
	if h.tasks.createCount() != 0 {
		t.Fatal("an issue was created before the last attempt")
	}
}
