package ladoselfwatch

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// The analysis methods: ladotask's analysis loop (ladotask.SelfAnalyses)
// and the worker gate (ladogate.SelfAnalysts) call them.

// analysisMaxCandidates caps each list of duplicate candidates a prompt
// gives: the open LADO tasks' issues and the open issues without a card.
const analysisMaxCandidates = 80

// SelfAnalysisQueue reads the settings of the project with self-watch on,
// its incidents waiting for an analysis, oldest first, and its analyses with
// a session. An analysis without a session (its spawn failed, or the daemon
// stopped before it recorded one) waits again: the loop finds a session AO
// started for it or starts the next attempt. With self-watch off nowhere,
// the settings are off and the running analyses of every project are
// listed, so the loop ends them; the queued incidents wait.
func (s *Service) SelfAnalysisQueue(ctx context.Context) (domain.LadoSelfAnalysisQueue, error) {
	settings, ok, err := s.deps.Store.EnabledLadoSelfWatch(ctx)
	if err != nil {
		return domain.LadoSelfAnalysisQueue{}, errors.Errorf("lado self-watch: read the settings: %w", err)
	}
	if !ok {
		running, err := s.analysisAllRunning(ctx)
		if err != nil {
			return domain.LadoSelfAnalysisQueue{}, err
		}
		return domain.LadoSelfAnalysisQueue{Running: running}, nil
	}
	incidents, err := s.deps.Store.ListLadoSelfIncidentsByState(ctx, settings.ProjectID, []domain.LadoSelfIncidentState{
		domain.LadoSelfIncidentQueued, domain.LadoSelfIncidentAnalyzing,
	})
	if err != nil {
		return domain.LadoSelfAnalysisQueue{}, errors.Errorf("lado self-watch: list the analyses: %w", err)
	}
	slices.SortFunc(incidents, func(a, b domain.LadoSelfIncident) int { return cmp.Compare(a.ID, b.ID) })
	queue := domain.LadoSelfAnalysisQueue{Settings: settings}
	for _, inc := range incidents {
		if inc.State == domain.LadoSelfIncidentAnalyzing && inc.AnalysisSessionID != "" {
			queue.Running = append(queue.Running, inc)
		} else {
			queue.Queued = append(queue.Queued, inc)
		}
	}
	return queue, nil
}

// analysisAllRunning lists the analyzing incidents of every project.
func (s *Service) analysisAllRunning(ctx context.Context) ([]domain.LadoSelfIncident, error) {
	projects, err := s.deps.Store.ListProjects(ctx)
	if err != nil {
		return nil, errors.Errorf("lado self-watch: list the projects: %w", err)
	}
	var running []domain.LadoSelfIncident
	for _, p := range projects {
		incidents, err := s.deps.Store.ListLadoSelfIncidentsByState(ctx, domain.ProjectID(p.ID), []domain.LadoSelfIncidentState{
			domain.LadoSelfIncidentAnalyzing,
		})
		if err != nil {
			return nil, errors.Errorf("lado self-watch: list the analyses of %s: %w", p.ID, err)
		}
		running = append(running, incidents...)
	}
	slices.SortFunc(running, func(a, b domain.LadoSelfIncident) int { return cmp.Compare(a.ID, b.ID) })
	return running, nil
}

// BeginSelfAnalysis counts one start of an incident's analysis and returns
// the attempt. It records on the attempt the duplicate candidates the last
// SelfAnalysisPrompt of the incident listed. An analysis left without a
// session is failed first (spawn_failed), so the new attempt has a request
// id of its own.
func (s *Service) BeginSelfAnalysis(ctx context.Context, id domain.LadoSelfIncidentID) (int, error) {
	inc, err := s.svcIncident(ctx, id)
	if err != nil {
		return 0, err
	}
	now := s.svcNow()
	if inc.State == domain.LadoSelfIncidentAnalyzing && inc.AnalysisSessionID == "" {
		if err := s.deps.Store.FailLadoSelfAnalysis(ctx, id, domain.LadoSelfAnalysisSpawnFailed, now); err != nil {
			return 0, errors.Errorf("lado self-watch: end the analysis left without a session: %w", err)
		}
		if inc, err = s.svcIncident(ctx, id); err != nil {
			return 0, err
		}
		if inc.State == domain.LadoSelfIncidentAnalyzed {
			s.fileSettle(ctx, id)
			return 0, errors.Errorf("lado self-watch: incident %d ran out of attempts: %w", int64(id), domain.ErrLadoSelfIncidentChanged)
		}
	}
	attempt, err := s.deps.Store.BeginLadoSelfAnalysis(ctx, id, now)
	if err != nil {
		return 0, errors.Errorf("lado self-watch: begin the analysis of incident %d: %w", int64(id), err)
	}
	s.mu.Lock()
	refs, ok := s.candidates[id]
	delete(s.candidates, id)
	s.mu.Unlock()
	if ok {
		if err := s.deps.Store.SetLadoSelfDuplicateCandidates(ctx, id, attempt, refs); err != nil {
			// The analysis goes on; its report can name no duplicate.
			s.svcWarn(ctx, "lado self-watch: record the duplicate candidates", err, "incident", id, "attempt", attempt)
		}
	}
	return attempt, nil
}

// StartSelfAnalysis records the session an attempt started.
func (s *Service) StartSelfAnalysis(ctx context.Context, id domain.LadoSelfIncidentID, attempt int, session domain.SessionID) error {
	if err := s.deps.Store.SetLadoSelfAnalysisSession(ctx, id, attempt, session); err != nil {
		return errors.Errorf("lado self-watch: record the analysis session of incident %d: %w", int64(id), err)
	}
	return nil
}

// FailSelfAnalysis ends an incident's analysis attempt with code. A failed
// attempt before the last one queues the incident again; the last one
// leaves it analyzed with its failure only, and it is filed as an issue of
// the evidence ('분석하지 못했다: <code>'), or held while self-watch or the
// LADO mode is off. A queued incident the loop could not start is held
// while self-watch or the LADO mode is off (disabled, mode_off) and counts
// a failed attempt otherwise. An incident that moved on is left as it is.
func (s *Service) FailSelfAnalysis(ctx context.Context, id domain.LadoSelfIncidentID, code, detail string) error {
	inc, err := s.svcIncident(ctx, id)
	if err != nil {
		return err
	}
	now := s.svcNow()
	switch inc.State {
	case domain.LadoSelfIncidentAnalyzing:
	case domain.LadoSelfIncidentQueued:
		if code == domain.LadoSelfAnalysisDisabled || code == domain.LadoSelfAnalysisModeOff {
			if err := s.deps.Store.HoldLadoSelfIncident(ctx, id, domain.LadoSelfHoldModeOff, now); err != nil {
				return errors.Errorf("lado self-watch: hold incident %d: %w", int64(id), err)
			}
			return nil
		}
		if _, err := s.deps.Store.BeginLadoSelfAnalysis(ctx, id, now); err != nil {
			return errors.Errorf("lado self-watch: count the failed start of incident %d: %w", int64(id), err)
		}
	default:
		return nil
	}
	if err := s.deps.Store.FailLadoSelfAnalysis(ctx, id, code, now); err != nil {
		return errors.Errorf("lado self-watch: end the analysis of incident %d: %w", int64(id), err)
	}
	s.mu.Lock()
	delete(s.candidates, id)
	s.mu.Unlock()
	s.log.Info("lado self-watch: an analysis failed", "incident", id, "code", code, "detail", detail)
	inc, err = s.svcIncident(ctx, id)
	if err != nil {
		return err
	}
	if inc.State == domain.LadoSelfIncidentAnalyzed {
		s.fileSettle(ctx, id)
	}
	return nil
}

// SelfAnalysisGranted reports whether the project's self-watch is analyzing
// the incident in that attempt and has no session for it yet: the worker
// gate grants the analysis session's spawn only then.
func (s *Service) SelfAnalysisGranted(ctx context.Context, project domain.ProjectID, id domain.LadoSelfIncidentID, attempt int) (bool, error) {
	settings, ok, err := s.deps.Store.EnabledLadoSelfWatch(ctx)
	if err != nil {
		return false, errors.Errorf("lado self-watch: read the settings: %w", err)
	}
	if !ok || settings.ProjectID != project {
		return false, nil
	}
	inc, ok, err := s.deps.Store.LadoSelfIncident(ctx, id)
	if err != nil {
		return false, errors.Errorf("lado self-watch: read incident %d: %w", int64(id), err)
	}
	return ok && inc.ProjectID == project && inc.State == domain.LadoSelfIncidentAnalyzing &&
		inc.AnalysisAttempts == attempt && inc.AnalysisSessionID == "", nil
}

// SelfAnalysisPrompt is an analysis session's first message: the incident,
// its redacted samples, the duplicate candidates (the issues of the
// project's open LADO tasks and its open issues without a card), the report
// form and the report command. It keeps the candidates it lists, and
// BeginSelfAnalysis records them on the attempt.
func (s *Service) SelfAnalysisPrompt(ctx context.Context, id domain.LadoSelfIncidentID) (string, error) {
	inc, err := s.svcIncident(ctx, id)
	if err != nil {
		return "", err
	}
	settings, err := s.apiSettings(ctx, inc.ProjectID)
	if err != nil {
		return "", err
	}
	tasks, err := s.analysisOpenTasks(ctx, inc.ProjectID)
	if err != nil {
		return "", err
	}
	issues, unread := s.analysisCardless(ctx, inc.ProjectID)
	red := s.redactSelf(ctx, settings)

	var refs []domain.IssueID
	seen := map[domain.IssueID]bool{}
	var b strings.Builder
	fmt.Fprintf(&b, "당신은 LADO 자가 개선의 읽기 전용 분석 세션입니다. 사건 %d 의 원인 후보를 이 저장소의 코드에서 찾아 근거(`파일:줄`)와 함께 보고합니다.\n\n", int64(inc.ID))
	b.WriteString("규칙:\n")
	b.WriteString("- 파일을 바꾸지 않습니다. 읽는 명령과 아래 보고 명령만 씁니다.\n")
	b.WriteString("- 원인 후보마다 근거로 저장소 안 파일의 `경로:줄` 과 표본의 로그 줄을 적습니다.\n")
	b.WriteString("- 보고는 한 번만 보내고, 보낸 뒤에는 멈춥니다.\n\n")

	b.WriteString("## 사건\n\n")
	analysisItem(&b, "id", inc.ID.String())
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
	if inc.AnalysisFailure != "" {
		analysisItem(&b, "지난 분석", "실패("+inc.AnalysisFailure+")")
	}
	b.WriteString("\n## 표본(가림)\n\n")
	fileSamples(&b, inc.Samples, red)

	b.WriteString("\n## 중복 후보\n\n")
	b.WriteString("이 사건이 아래 이슈 가운데 하나와 같은 문제면 보고서의 duplicate_of 에 그 ref 를 그대로 적습니다. 아니면 none 을 적습니다. 목록 밖의 ref 는 받지 않습니다.\n\n")
	b.WriteString("### 열린 LADO 작업의 이슈\n\n")
	listed := 0
	for _, t := range tasks {
		if listed >= analysisMaxCandidates || seen[t.IssueRef] {
			continue
		}
		seen[t.IssueRef] = true
		refs = append(refs, t.IssueRef)
		listed++
		fmt.Fprintf(&b, "- %s — %s (작업 %s)\n", t.IssueRef, fileInline(t.Issue.Title), t.ID)
	}
	if listed == 0 {
		b.WriteString("- 없음\n")
	}
	b.WriteString("\n### 카드 없는 열린 이슈\n\n")
	listed = 0
	for _, issue := range issues {
		ref := domain.LadoIssueRef(issue.Issue.ID)
		if ref == "" || listed >= analysisMaxCandidates || seen[ref] {
			continue
		}
		seen[ref] = true
		refs = append(refs, ref)
		listed++
		fmt.Fprintf(&b, "- %s — %s\n", ref, fileInline(issue.Issue.Title))
	}
	switch {
	case unread:
		b.WriteString("- 저장소의 열린 이슈 목록을 읽지 못했습니다. 위의 작업 목록만 후보입니다.\n")
	case listed == 0:
		b.WriteString("- 없음\n")
	}

	b.WriteString("\n## 보고서\n\n")
	b.WriteString("머리말의 세 키(incident·duplicate_of·upstream_candidate)는 모두 적습니다. upstream_candidate 는 원인이 LADO 포크의 코드가 아니라 원래 AO 코드에 있으면 true 입니다. 본문에는 내용이 있는 `## 원인 후보` 절이 있어야 하고, `## 영향` 과 `## 확인 방법` 을 이어 적습니다.\n\n")
	b.WriteString("보고 명령(이 형식 그대로, 마지막 줄의 구분자까지):\n\n")
	example := domain.LadoSelfReportCommandExample(inc.ID)
	fence := strings.Repeat("`", max(3, fileLongestBackticks(example)+1))
	b.WriteString(fence + "bash\n" + example + "\n" + fence + "\n")

	if refs == nil {
		refs = []domain.IssueID{}
	}
	if inc.State == domain.LadoSelfIncidentAnalyzing && inc.AnalysisSessionID != "" {
		// An attempt already runs in its session: record the candidates on
		// it now. An analyzing incident without a session is a lost start:
		// BeginSelfAnalysis ends it and begins a new attempt, which takes
		// the candidates kept below.
		if err := s.deps.Store.SetLadoSelfDuplicateCandidates(ctx, id, inc.AnalysisAttempts, refs); err != nil {
			return "", errors.Errorf("lado self-watch: record the duplicate candidates of incident %d: %w", int64(id), err)
		}
		return b.String(), nil
	}
	s.mu.Lock()
	s.candidates[id] = refs
	s.mu.Unlock()
	return b.String(), nil
}

// analysisOpenTasks lists the project's live LADO tasks with an open issue.
func (s *Service) analysisOpenTasks(ctx context.Context, project domain.ProjectID) ([]domain.LadoTask, error) {
	all, err := s.deps.Store.ListLadoTasks(ctx, project, false)
	if err != nil {
		return nil, errors.Errorf("lado self-watch: list the open tasks: %w", err)
	}
	open := make([]domain.LadoTask, 0, len(all))
	for _, t := range all {
		if fileTaskOpen(t) && t.IssueRef != "" {
			open = append(open, t)
		}
	}
	slices.SortFunc(open, func(a, b domain.LadoTask) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return open, nil
}

// analysisCardless lists the project's open issues without a card. unread
// reports whether a repository could not be read, so the prompt says the
// list is the tasks' only.
func (s *Service) analysisCardless(ctx context.Context, project domain.ProjectID) (issues []ladotask.ImportableIssue, unread bool) {
	if s.deps.Tasks == nil {
		return nil, true
	}
	list, failures, err := s.deps.Tasks.ImportableIssues(ctx, project)
	if err != nil {
		s.svcWarn(ctx, "lado self-watch: list the open issues without a card", err, "project", project)
		return nil, true
	}
	for _, f := range failures {
		s.log.Debug("lado self-watch: a repository's issues could not be read", "project", project, "repo", f.Repo.Name, "problem", f.Problem)
	}
	for _, item := range list {
		if item.Issue.State == domain.IssueDone || item.Issue.State == domain.IssueCancelled {
			continue
		}
		issues = append(issues, item)
	}
	return issues, len(failures) > 0
}

func analysisItem(b *strings.Builder, label, value string) {
	b.WriteString("- " + label + ": " + value + "\n")
}

// fileTime is a time in UTC to the second, or "-".
func fileTime(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.UTC().Format("2006-01-02 15:04:05Z")
}
