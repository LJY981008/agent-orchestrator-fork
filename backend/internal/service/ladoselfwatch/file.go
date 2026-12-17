package ladoselfwatch

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladologwatch"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// fileInlineRunes caps a one-line value in an issue or a prompt.
const fileInlineRunes = 200

// SubmitReport takes an analysis session's report of an incident. The
// session must be the one analyzing it; a report of another session, or of
// an incident whose analysis ended, fails with
// domain.ErrLadoSelfIncidentChanged. duplicate_of must be one of the
// candidates the attempt's prompt listed, as they were recorded: the
// tracker is not read again. Then the incident is filed: linked to the
// duplicate, or held by the daily issue cap, or an issue and its task are
// created and their plan requested. A failed filing is logged and left to
// the loop; the report is kept.
func (s *Service) SubmitReport(ctx context.Context, id domain.LadoSelfIncidentID, session domain.SessionID, content string) (domain.LadoSelfIncident, error) {
	r, err := domain.ParseLadoSelfAnalysisReport(content)
	if err != nil {
		return domain.LadoSelfIncident{}, err
	}
	if r.Incident != id {
		return domain.LadoSelfIncident{}, &domain.LadoSelfWatchInvalidError{
			Field:   "incident",
			Message: fmt.Sprintf("보고서의 incident(%d)가 보고하는 사건(%d)과 다릅니다", int64(r.Incident), int64(id)),
		}
	}
	inc, err := s.svcIncident(ctx, id)
	if err != nil {
		return domain.LadoSelfIncident{}, err
	}
	if session == "" || inc.State != domain.LadoSelfIncidentAnalyzing || inc.AnalysisSessionID != session {
		return domain.LadoSelfIncident{}, errors.Errorf("lado self-watch: incident %d waits for no report of session %s: %w",
			int64(id), session, domain.ErrLadoSelfIncidentChanged)
	}
	if r.DuplicateOf != "" {
		ref, ok := fileCandidate(inc.DuplicateCandidates, r.DuplicateOf)
		if !ok {
			return domain.LadoSelfIncident{}, &domain.LadoSelfWatchInvalidError{
				Field:   "duplicate_of",
				Message: fmt.Sprintf("%s 는 지시문의 중복 후보가 아닙니다. 목록의 ref 나 none 을 적어 주세요", r.DuplicateOf),
			}
		}
		r.DuplicateOf = ref
	}
	if err := s.deps.Store.FinishLadoSelfAnalysis(ctx, id, session, r, s.svcNow()); err != nil {
		return domain.LadoSelfIncident{}, errors.Errorf("lado self-watch: keep the report of incident %d: %w", int64(id), err)
	}
	s.mu.Lock()
	delete(s.candidates, id)
	s.mu.Unlock()
	s.fileSettle(context.WithoutCancel(ctx), id)
	return s.svcIncident(ctx, id)
}

// fileCandidate finds ref among the recorded candidates, without case.
func fileCandidate(candidates []domain.IssueID, ref domain.IssueID) (domain.IssueID, bool) {
	for _, c := range candidates {
		if strings.EqualFold(string(c), string(ref)) {
			return c, true
		}
	}
	return "", false
}

// fileSettle files an incident after its analysis: an analyzed one, or one
// held after it without a task. It does nothing for an incident with a
// task, an ignored one or one in another state. One filing runs at a time.
func (s *Service) fileSettle(ctx context.Context, id domain.LadoSelfIncidentID) {
	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	inc, err := s.svcIncident(ctx, id)
	if err != nil {
		s.svcWarn(ctx, "lado self-watch: read an incident to file", err, "incident", id)
		return
	}
	s.mu.Lock()
	pending, unlinked := s.unlinked[id]
	s.mu.Unlock()
	if unlinked && inc.TaskID == "" {
		// A task was created and its link not written: write it, never a
		// second task.
		s.fileLink(ctx, inc, pending)
		return
	}
	if inc.TaskID != "" || inc.Ignored {
		return
	}
	if inc.State != domain.LadoSelfIncidentAnalyzed && !svcRefile(inc) {
		return
	}
	settings, ok, err := s.deps.Store.EnabledLadoSelfWatch(ctx)
	if err != nil {
		s.svcWarn(ctx, "lado self-watch: read the settings", err)
		return
	}
	if !ok || settings.ProjectID != inc.ProjectID || !s.svcModeOn(ctx, inc.ProjectID) {
		s.fileHold(ctx, inc, domain.LadoSelfHoldModeOff)
		return
	}
	now := s.svcNow()
	if inc.Analysis == "" && inc.AnalysisAttempts < domain.LadoSelfAnalysisMaxAttempts {
		s.fileRequeue(ctx, settings, inc, now)
		return
	}
	if inc.DuplicateOf != "" {
		s.fileLinkDuplicate(ctx, inc, now)
		return
	}
	issues, err := s.deps.Store.CountLadoSelfIssuesSince(ctx, inc.ProjectID, now.Add(-svcDay))
	if err != nil {
		s.svcWarn(ctx, "lado self-watch: count the day's issues", err, "project", inc.ProjectID)
		return
	}
	if issues >= settings.DailyIssueCap {
		s.fileHold(ctx, inc, domain.LadoSelfHoldIssueCap)
		s.svcNotice(ctx, domain.LadoOrchestratorNotice{
			ProjectID:  inc.ProjectID,
			Key:        "self_cap:" + string(inc.ProjectID) + ":" + now.Format(time.DateOnly),
			Text:       domain.LadoNoticeSelfCapIn(s.svcLanguage(ctx), settings.DailyIssueCap),
			OccurredAt: now,
		})
		return
	}
	s.fileCreate(ctx, settings, inc)
}

// fileRequeue queues again an incident whose analysis failed before its
// last attempt and was held (the analysis cap held it while it waited),
// unless the day's analyses still reach the cap.
func (s *Service) fileRequeue(ctx context.Context, settings domain.LadoSelfWatchSettings, inc domain.LadoSelfIncident, now time.Time) {
	if inc.State != domain.LadoSelfIncidentHeld {
		return
	}
	analyses, err := s.deps.Store.CountLadoSelfAnalysesSince(ctx, inc.ProjectID, now.Add(-svcDay))
	if err != nil {
		s.svcWarn(ctx, "lado self-watch: count the day's analyses", err, "project", inc.ProjectID)
		return
	}
	if analyses >= settings.AnalysisDailyCap {
		return
	}
	if err := s.deps.Store.QueueLadoSelfIncident(ctx, inc.ID, now); err != nil {
		s.svcWarn(ctx, "lado self-watch: queue an incident again", err, "incident", inc.ID)
	}
}

// fileHold holds an analyzed incident. A held one stays as it is.
func (s *Service) fileHold(ctx context.Context, inc domain.LadoSelfIncident, held domain.LadoSelfHold) {
	if inc.State != domain.LadoSelfIncidentAnalyzed {
		return
	}
	if err := s.deps.Store.HoldLadoSelfIncident(ctx, inc.ID, held, s.svcNow()); err != nil {
		s.svcWarn(ctx, "lado self-watch: hold an incident", err, "incident", inc.ID, "held", held)
	}
}

// fileLinkDuplicate links an incident to the open issue its analysis named:
// to the live task of that issue, or to none when the issue has no card. No
// comment is written on the issue.
func (s *Service) fileLinkDuplicate(ctx context.Context, inc domain.LadoSelfIncident, now time.Time) {
	tasks, err := s.deps.Store.ListLadoTasks(ctx, inc.ProjectID, false)
	if err != nil {
		s.svcWarn(ctx, "lado self-watch: list the tasks", err, "project", inc.ProjectID)
		return
	}
	var task domain.LadoTaskID
	for _, t := range tasks {
		if t.CancelledAt.IsZero() && strings.EqualFold(string(t.IssueRef), string(inc.DuplicateOf)) {
			task = t.ID
			break
		}
	}
	if err := s.deps.Store.LinkLadoSelfIncidentDuplicate(ctx, inc.ID, task, now); err != nil {
		s.svcWarn(ctx, "lado self-watch: link an incident to its duplicate", err, "incident", inc.ID, "issue", inc.DuplicateOf)
		return
	}
	s.log.Info("lado self-watch: an incident was linked to an open issue", "incident", inc.ID, "issue", inc.DuplicateOf, "task", task)
	s.svcNotice(ctx, domain.LadoOrchestratorNotice{
		ProjectID:  inc.ProjectID,
		Key:        "self_linked:" + inc.ID.String() + ":" + string(inc.DuplicateOf),
		Text:       domain.LadoNoticeSelfLinkedTo(s.svcLanguage(ctx), fileIssueNumber(inc.DuplicateOf), inc.Kind, inc.CycleCount),
		OccurredAt: now,
	})
}

// fileCreate creates the incident's issue and task. A task that came back,
// even pending without an issue ref and with an error, files the incident;
// only no task at all holds it (create_failed), and the loop tries again.
func (s *Service) fileCreate(ctx context.Context, settings domain.LadoSelfWatchSettings, inc domain.LadoSelfIncident) {
	title, body := s.fileIssueText(ctx, settings, inc)
	task, err := s.deps.Tasks.CreateFromSelfWatch(ctx, domain.LadoSelfIssueInput{
		ProjectID:  inc.ProjectID,
		Repository: settings.Repository,
		Title:      title,
		Body:       body,
	})
	if err != nil {
		s.svcWarn(ctx, "lado self-watch: create an incident's issue", err, "incident", inc.ID, "task", task.ID)
	}
	if task.ID == "" {
		s.fileHold(ctx, inc, domain.LadoSelfHoldCreateFailed)
		return
	}
	s.fileLink(ctx, inc, task)
}

// fileLink files the incident with its task. A link that cannot be written
// is kept, so the next filing writes it instead of creating a second task.
func (s *Service) fileLink(ctx context.Context, inc domain.LadoSelfIncident, task domain.LadoTask) {
	ctx = context.WithoutCancel(ctx)
	if err := s.deps.Store.LinkLadoSelfIncidentIssue(ctx, inc.ID, task.ID, task.IssueRef, s.svcNow()); err != nil {
		s.mu.Lock()
		s.unlinked[inc.ID] = task
		s.mu.Unlock()
		s.log.Error("lado self-watch: link an incident to its task", "incident", inc.ID, "task", task.ID, "err", err)
		return
	}
	s.mu.Lock()
	delete(s.unlinked, inc.ID)
	s.mu.Unlock()
	s.log.Info("lado self-watch: an incident was filed", "incident", inc.ID, "task", task.ID, "issue", task.IssueRef)
	if task.IssueRef == "" {
		// The task waits for its issue; the loop copies the ref.
		return
	}
	inc.TaskID, inc.IssueRef = task.ID, task.IssueRef
	s.fileAnnounce(ctx, inc)
}

// fileCopyIssueRef copies the issue ref a filed incident's task got after
// it was filed without one, then requests the plan and sends the notice.
func (s *Service) fileCopyIssueRef(ctx context.Context, settings domain.LadoSelfWatchSettings, inc domain.LadoSelfIncident) {
	if inc.ProjectID != settings.ProjectID {
		return
	}
	task, ok, err := s.deps.Store.LadoTask(ctx, inc.TaskID)
	if err != nil {
		s.svcWarn(ctx, "lado self-watch: read an incident's task", err, "incident", inc.ID, "task", inc.TaskID)
		return
	}
	if !ok || task.IssueRef == "" {
		return
	}
	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	if err := s.deps.Store.LinkLadoSelfIncidentIssue(ctx, inc.ID, inc.TaskID, task.IssueRef, s.svcNow()); err != nil {
		s.svcWarn(ctx, "lado self-watch: copy the issue ref of an incident's task", err, "incident", inc.ID, "task", inc.TaskID)
		return
	}
	inc.IssueRef = task.IssueRef
	s.fileAnnounce(ctx, inc)
}

// fileAnnounce requests the plan of a filed incident's task, when automatic
// plans are on and the day's plans are under the cap, records the outcome
// and sends the orchestrator one line.
func (s *Service) fileAnnounce(ctx context.Context, inc domain.LadoSelfIncident) {
	settings, err := s.apiSettings(ctx, inc.ProjectID)
	if err != nil {
		s.svcWarn(ctx, "lado self-watch: read the settings", err, "project", inc.ProjectID)
		return
	}
	now := s.svcNow()
	requested, held, plan := s.filePlan(ctx, settings, inc, now)
	if err := s.deps.Store.SetLadoSelfAutoPlan(ctx, inc.ID, requested, held); err != nil {
		s.svcWarn(ctx, "lado self-watch: record the plan request", err, "incident", inc.ID)
	}
	s.svcNotice(ctx, domain.LadoOrchestratorNotice{
		ProjectID:  inc.ProjectID,
		Key:        "self:" + inc.ID.String() + ":" + string(inc.IssueRef),
		Text:       domain.LadoNoticeSelfIncidentIn(s.svcLanguage(ctx), fileIssueNumber(inc.IssueRef), inc.Kind, inc.CycleCount, plan),
		OccurredAt: now,
	})
}

// filePlan requests the plan of an incident's task, or says why it did not.
func (s *Service) filePlan(ctx context.Context, settings domain.LadoSelfWatchSettings, inc domain.LadoSelfIncident, now time.Time) (time.Time, domain.LadoLogAutoPlanHold, string) {
	if !settings.AutoPlan {
		return time.Time{}, domain.LadoLogAutoPlanHeldOff, domain.LadoLogPlanOff
	}
	plans, err := s.deps.Store.CountLadoSelfAutoPlansSince(ctx, inc.ProjectID, now.Add(-svcDay))
	if err != nil {
		s.svcWarn(ctx, "lado self-watch: count the day's plan requests", err, "project", inc.ProjectID)
		return time.Time{}, domain.LadoLogAutoPlanHeldFailed, domain.LadoLogPlanFailed
	}
	if plans >= settings.AutoPlanDailyCap {
		return time.Time{}, domain.LadoLogAutoPlanHeldCap, domain.LadoLogPlanHeldCap
	}
	if s.deps.Plans == nil {
		return time.Time{}, domain.LadoLogAutoPlanHeldFailed, domain.LadoLogPlanFailed
	}
	if _, err := s.deps.Plans.RequestPlan(ctx, ladotask.PlanRequestInput{TaskID: inc.TaskID}); err != nil {
		s.svcWarn(ctx, "lado self-watch: request the plan of an incident's task", err, "incident", inc.ID, "task", inc.TaskID)
		return time.Time{}, domain.LadoLogAutoPlanHeldFailed, domain.LadoLogPlanFailed
	}
	return now, "", domain.LadoLogPlanRequested
}

// fileIssueNumber is an issue ref's number, or 0.
func fileIssueNumber(ref domain.IssueID) int {
	id, err := domain.ParseLadoIssueRef(ref)
	if err != nil {
		return 0
	}
	return domain.LadoIssueNumber(id)
}

// fileIssueText is the title and body of an incident's issue, redacted: the
// incident, the analysis report (or, after the last failed attempt, the
// failure only) and the samples.
func (s *Service) fileIssueText(ctx context.Context, settings domain.LadoSelfWatchSettings, inc domain.LadoSelfIncident) (string, string) {
	red := s.redactSelf(ctx, settings)
	kind := ladologwatch.CleanKind(red.apply(inc.Kind))
	if kind == "" {
		kind = "오류"
	}
	title := "자가 개선: " + kind
	if inc.UpstreamCandidate {
		title = "[upstream 후보] " + title
	}

	var b strings.Builder
	b.WriteString("## 사건\n\n")
	analysisItem(&b, "출처", string(inc.Source)+" ("+string(inc.Level)+")")
	analysisItem(&b, "종류", "`"+fileInline(red.apply(inc.Kind))+"`")
	if inc.Location != "" {
		analysisItem(&b, "위치", "`"+fileInline(red.apply(inc.Location))+"`")
	}
	analysisItem(&b, "횟수", fmt.Sprintf("이번 주기 %d번, 전체 %d번", inc.CycleCount, inc.Count))
	analysisItem(&b, "처음·마지막", fileTime(inc.FirstSeenAt)+" — "+fileTime(inc.LastSeenAt))
	analysisItem(&b, "영향", fmt.Sprintf("세션 %d개, 작업 %d개", len(inc.AffectedSessions), len(inc.AffectedTasks)))
	if inc.PreviousIssueRef != "" {
		analysisItem(&b, "이전 주기의 이슈", string(inc.PreviousIssueRef))
	}
	if inc.UpstreamCandidate {
		analysisItem(&b, "upstream 후보", "원인이 원래 AO 코드에 있을 수 있습니다")
	}
	b.WriteString("\n")
	if analysis := strings.TrimSpace(inc.Analysis); analysis != "" {
		b.WriteString(analysis + "\n")
	} else {
		b.WriteString("## 분석\n\n")
		fmt.Fprintf(&b, "분석하지 못했다: %s\n\n", fileInline(inc.AnalysisFailure))
		fmt.Fprintf(&b, "분석 세션이 %d번 모두 보고 없이 끝나 증거만 적습니다.\n", inc.AnalysisAttempts)
	}
	b.WriteString("\n## 표본\n\n")
	fileSamples(&b, inc.Samples, red)
	fmt.Fprintf(&b, "\n---\nLADO 자가 개선이 사건 %s 의 분석으로 만든 이슈입니다.\n", inc.ID)
	return red.apply(title), red.apply(b.String())
}

// fileSamples writes each sample, redacted, in a fence of its own.
func fileSamples(b *strings.Builder, samples []string, red redactor) {
	if len(samples) == 0 {
		b.WriteString("(표본 없음)\n")
		return
	}
	for i, sample := range samples {
		if i >= domain.LadoSelfIncidentMaxSamples {
			break
		}
		text := strings.TrimRight(red.apply(sample), "\n")
		fence := strings.Repeat("`", max(3, fileLongestBackticks(text)+1))
		b.WriteString(fence + "text\n" + text + "\n" + fence + "\n")
	}
}

// fileInline makes text one line without backticks, cut to fileInlineRunes.
func fileInline(text string) string {
	text = strings.Join(strings.Fields(strings.ReplaceAll(text, "`", "'")), " ")
	if utf8.RuneCountInString(text) > fileInlineRunes {
		text = string([]rune(text)[:fileInlineRunes-1]) + "…"
	}
	return text
}

// fileLongestBackticks is the longest run of backticks in text.
func fileLongestBackticks(text string) int {
	longest, run := 0, 0
	for _, r := range text {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	return longest
}

// fileTaskOpen reports whether a task lives and its issue is open.
func fileTaskOpen(t domain.LadoTask) bool {
	return t.CancelledAt.IsZero() && t.Issue.State != domain.IssueDone && t.Issue.State != domain.IssueCancelled
}
