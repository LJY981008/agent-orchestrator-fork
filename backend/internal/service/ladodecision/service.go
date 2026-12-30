// Package ladodecision measures the developer's decisions over a period
// (issue #280): how long each kind of decision waited, how often consecutive
// decisions changed project, and how many messages asked how work stood. It
// reads only records LADO and AO already keep and stores nothing.
package ladodecision

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// Wait kinds, in the order Metrics.Waits lists them.
const (
	WaitPlanApproval        = "plan_approval"
	WaitIntegrationApproval = "integration_approval"
	WaitAsk                 = "ask"
	WaitDBChange            = "db_change"
)

const (
	handledPlanApproval        = domain.LadoMyTurnSubjectPlanApproval
	handledIntegrationApproval = domain.LadoMyTurnSubjectIntegrationApproval
	handledAskAnswer           = domain.LadoMyTurnSubjectAskAnswer
	handledDBChangeRun         = domain.LadoMyTurnSubjectDBChangeRun
)

// StatusWords are the phrases that mark a message as asking how work stands.
var StatusWords = []string{
	"어떻게 됐", "어떻게 되고", "진행 상황", "진행상황", "어디까지", "왜 멈", "끝났나", "다 됐어", "뭐 하고 있", "뭐하고 있",
	"현황", "멈췄어?", "막혔어?", "끝났어?", "끝난거", "끝난 거", "끝난건가", "끝난 건가", "됐어?", "됐나",
	"진행됐", "진행중인", "진행 중인", "어케된", "어케 된", "뭐남았", "뭐 남았", "아직도",
	"상태야", "상태지", "상태인건가", "상태인 건가",
	"what's the status", "what is the status", "any progress", "how is it going", "how's it going",
	"are you stuck", "is it done",
}

// statusMessageEnds start the text appended after what the developer typed.
var statusMessageEnds = []string{"<ao-worker-reports>", "Attached files (read"}

const (
	statusMessageMaxRunes = 200
	ladoNoticePrefix      = "LADO 알림"
)

// PlanApproval is one plan approval with its revision and approval bundle.
type PlanApproval struct {
	ID                string
	ProjectID         domain.ProjectID
	ApprovedAt        time.Time
	RevisionCreatedAt time.Time
	BundleID          string
}

// IntegrationApproval is one integration approval with the time its
// execution was verified (zero when it never was).
type IntegrationApproval struct {
	ID         string
	ProjectID  domain.ProjectID
	ApprovedAt time.Time
	VerifiedAt time.Time
}

// AskAnswer is one record of the Ask list closing a question.
type AskAnswer struct {
	ID        string
	ProjectID domain.ProjectID
	SessionID domain.SessionID
	AskKey    string
	Kind      domain.LadoAskKind
	Outcome   domain.LadoAskOutcome
	CreatedAt time.Time
}

// NeedsInputReport is a needs_input report of a session.
type NeedsInputReport struct {
	SessionID domain.SessionID
	Note      string
	CreatedAt time.Time
}

// ChatRequest is a chat activity that carried a permission or input request.
type ChatRequest struct {
	SessionID domain.SessionID
	RequestID string
	CreatedAt time.Time
}

// ReportQuestion is a question a worker reported.
type ReportQuestion struct {
	ID        string
	CreatedAt time.Time
}

// DBChangeRequest is one confirmed DB change apply: the run it applied and
// when its presence proof was used (zero when unknown).
type DBChangeRequest struct {
	At           time.Time
	RunID        string
	ProjectID    domain.ProjectID
	RunCreatedAt time.Time
	UsedAt       time.Time
}

// Handled is one my_turn.handled record.
type Handled struct {
	SubjectKind string
	SubjectID   string
}

// UserMessage is a message a person wrote, outside Ask answers.
type UserMessage struct {
	CreatedAt time.Time
	Text      string
}

// Store reads the records the metrics come from. Periods are [from, to).
type Store interface {
	ListLadoDecisionPlanApprovals(ctx context.Context, from, to time.Time) ([]PlanApproval, error)
	ListLadoDecisionIntegrationApprovals(ctx context.Context, from, to time.Time) ([]IntegrationApproval, error)
	ListLadoDecisionAskAnswers(ctx context.Context, from, to time.Time) ([]AskAnswer, error)
	ListLadoDecisionNeedsInputReports(ctx context.Context, sessions []domain.SessionID, to time.Time) ([]NeedsInputReport, error)
	ListLadoDecisionChatRequests(ctx context.Context, sessions []domain.SessionID, requestIDs []string) ([]ChatRequest, error)
	ListLadoDecisionReportQuestions(ctx context.Context, ids []string) ([]ReportQuestion, error)
	ListLadoDecisionDBChangeRequests(ctx context.Context, from, to time.Time) ([]DBChangeRequest, error)
	ListLadoDecisionHandled(ctx context.Context, from time.Time) ([]Handled, error)
	ListLadoDecisionUserMessages(ctx context.Context, from, to time.Time) ([]UserMessage, error)
}

// Deps are the service's dependencies. Location sets the day boundaries and
// defaults to the daemon's local time zone.
type Deps struct {
	Store    Store
	Location *time.Location
}

// Service computes the metrics.
type Service struct{ deps Deps }

// New makes the service.
func New(deps Deps) *Service {
	if deps.Location == nil {
		deps.Location = time.Local
	}
	return &Service{deps: deps}
}

// Query is the period to measure, [From, To).
type Query struct {
	From time.Time
	To   time.Time
}

// Metrics are the decision metrics of a period.
type Metrics struct {
	From            time.Time
	To              time.Time
	Decisions       Decisions
	Waits           []Wait
	ProjectSwitches ProjectSwitches
	StatusMessages  StatusMessages
}

// Decisions counts decisions; per-day values are over days with a decision.
type Decisions struct {
	Count           int
	PerDayMedian    float64
	PerDayMax       int
	WithinOneMinute int
}

// Wait is how long one kind of decision waited for the developer.
type Wait struct {
	Kind          string
	Count         int
	MedianSeconds float64
	P90Seconds    float64
}

// ProjectSwitches are the changes of project between consecutive decisions
// of a day, averaged over days with a decision.
type ProjectSwitches struct {
	PerDayAverage              float64
	OutsideMyTurnPerDayAverage float64
	ProjectsPerDayMedian       float64
}

// StatusMessages counts messages asking how work stands; the average is over
// every calendar day of the period.
type StatusMessages struct {
	Count         int
	PerDayAverage float64
}

type decision struct {
	at      time.Time
	project domain.ProjectID
	handled bool
}

// Metrics computes the metrics of q's period.
func (s *Service) Metrics(ctx context.Context, q Query) (Metrics, error) {
	if q.From.IsZero() || q.To.IsZero() {
		return Metrics{}, apierr.Invalid("INVALID_QUERY", "from and to are required", nil)
	}
	if q.From.After(q.To) {
		return Metrics{}, apierr.Invalid("INVALID_QUERY", "from must not be later than to", nil)
	}
	handled, err := s.deps.Store.ListLadoDecisionHandled(ctx, q.From)
	if err != nil {
		return Metrics{}, err
	}
	isHandled := map[Handled]bool{}
	for _, h := range handled {
		isHandled[h] = true
	}
	var decisions []decision
	waits := map[string][]time.Duration{}
	addWait := func(kind string, start, end time.Time) {
		if !start.IsZero() && !end.IsZero() && !end.Before(start) {
			waits[kind] = append(waits[kind], end.Sub(start))
		}
	}

	plans, err := s.deps.Store.ListLadoDecisionPlanApprovals(ctx, q.From, q.To)
	if err != nil {
		return Metrics{}, err
	}
	for _, g := range planDecisions(plans) {
		decisions = append(decisions, decision{at: g.at, project: g.project, handled: anyHandled(isHandled, handledPlanApproval, g.ids)})
		addWait(WaitPlanApproval, g.since, g.at)
	}

	integrations, err := s.deps.Store.ListLadoDecisionIntegrationApprovals(ctx, q.From, q.To)
	if err != nil {
		return Metrics{}, err
	}
	seen := map[string]bool{}
	for _, a := range integrations {
		if seen[a.ID] {
			continue
		}
		seen[a.ID] = true
		decisions = append(decisions, decision{at: a.ApprovedAt, project: a.ProjectID, handled: isHandled[Handled{handledIntegrationApproval, a.ID}]})
		addWait(WaitIntegrationApproval, a.VerifiedAt, a.ApprovedAt)
	}

	asks, err := s.askDecisions(ctx, q)
	if err != nil {
		return Metrics{}, err
	}
	for _, a := range asks {
		decisions = append(decisions, decision{at: a.answer.CreatedAt, project: a.answer.ProjectID, handled: isHandled[Handled{handledAskAnswer, a.answer.ID}]})
		addWait(WaitAsk, a.askedAt, a.answer.CreatedAt)
	}

	applies, err := s.deps.Store.ListLadoDecisionDBChangeRequests(ctx, q.From, q.To)
	if err != nil {
		return Metrics{}, err
	}
	for _, a := range applies {
		at := a.UsedAt
		if at.IsZero() {
			at = a.At
		}
		decisions = append(decisions, decision{at: at, project: a.ProjectID, handled: isHandled[Handled{handledDBChangeRun, a.RunID}]})
		addWait(WaitDBChange, a.RunCreatedAt, a.UsedAt)
	}

	messages, err := s.deps.Store.ListLadoDecisionUserMessages(ctx, q.From, q.To)
	if err != nil {
		return Metrics{}, err
	}
	statusCount := countStatusMessages(messages)

	m := Metrics{From: q.From, To: q.To}
	m.Decisions, m.ProjectSwitches = s.dayStats(decisions)
	for _, kind := range []string{WaitPlanApproval, WaitIntegrationApproval, WaitAsk, WaitDBChange} {
		values := waits[kind]
		m.Waits = append(m.Waits, Wait{
			Kind:          kind,
			Count:         len(values),
			MedianSeconds: domain.MedianLado(values).Seconds(),
			P90Seconds:    p90(values).Seconds(),
		})
	}
	m.StatusMessages.Count = statusCount
	if days := calendarDays(q.From, q.To, s.deps.Location); days > 0 {
		m.StatusMessages.PerDayAverage = float64(statusCount) / float64(days)
	}
	return m, nil
}

type planGroup struct {
	at      time.Time
	since   time.Time
	project domain.ProjectID
	ids     []string
}

func planDecisions(approvals []PlanApproval) []planGroup {
	groups := map[string]*planGroup{}
	var order []string
	seen := map[string]bool{}
	for _, a := range approvals {
		if seen[a.ID] {
			continue
		}
		seen[a.ID] = true
		key := "a:" + a.ID
		if a.BundleID != "" {
			key = "b:" + a.BundleID
		}
		g, ok := groups[key]
		if !ok {
			g = &planGroup{at: a.ApprovedAt, since: a.RevisionCreatedAt, project: a.ProjectID}
			groups[key] = g
			order = append(order, key)
		}
		if a.ApprovedAt.Before(g.at) {
			g.at, g.project = a.ApprovedAt, a.ProjectID
		}
		if a.RevisionCreatedAt.Before(g.since) {
			g.since = a.RevisionCreatedAt
		}
		g.ids = append(g.ids, a.ID)
	}
	out := make([]planGroup, len(order))
	for i, key := range order {
		out[i] = *groups[key]
	}
	return out
}

func anyHandled(handled map[Handled]bool, kind string, ids []string) bool {
	for _, id := range ids {
		if handled[Handled{kind, id}] {
			return true
		}
	}
	return false
}

type askDecision struct {
	answer  AskAnswer
	askedAt time.Time
}

func (s *Service) askDecisions(ctx context.Context, q Query) ([]askDecision, error) {
	records, err := s.deps.Store.ListLadoDecisionAskAnswers(ctx, q.From, q.To)
	if err != nil {
		return nil, err
	}
	type askID struct {
		session domain.SessionID
		key     string
	}
	previous := map[askID]time.Time{}
	var out []askDecision
	var niSessions, chatSessions []domain.SessionID
	var requestIDs, questionIDs []string
	chatPrefix, rqPrefix := domain.LadoChatAskKey(""), domain.LadoReportQuestionAskKey("")
	for _, r := range records {
		id := askID{r.SessionID, r.AskKey}
		prev := previous[id]
		previous[id] = r.CreatedAt
		if r.Outcome != domain.LadoAskAnswered || r.CreatedAt.Before(q.From) || !r.CreatedAt.Before(q.To) {
			continue
		}
		out = append(out, askDecision{answer: r, askedAt: prev})
		switch {
		case r.Kind == domain.LadoAskNeedsInput:
			niSessions = append(niSessions, r.SessionID)
		case strings.HasPrefix(r.AskKey, chatPrefix):
			chatSessions = append(chatSessions, r.SessionID)
			requestIDs = append(requestIDs, strings.TrimPrefix(r.AskKey, chatPrefix))
		case strings.HasPrefix(r.AskKey, rqPrefix):
			questionIDs = append(questionIDs, strings.TrimPrefix(r.AskKey, rqPrefix))
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	var reports []NeedsInputReport
	if len(niSessions) > 0 {
		if reports, err = s.deps.Store.ListLadoDecisionNeedsInputReports(ctx, unique(niSessions), q.To); err != nil {
			return nil, err
		}
	}
	reportKeys := make([]string, len(reports))
	for i, r := range reports {
		reportKeys[i] = domain.LadoNeedsInputAskKey(r.Note)
	}
	chatAt := map[askID]time.Time{}
	if len(requestIDs) > 0 {
		requests, err := s.deps.Store.ListLadoDecisionChatRequests(ctx, unique(chatSessions), unique(requestIDs))
		if err != nil {
			return nil, err
		}
		for _, r := range requests {
			id := askID{r.SessionID, domain.LadoChatAskKey(r.RequestID)}
			if at, ok := chatAt[id]; !ok || r.CreatedAt.Before(at) {
				chatAt[id] = r.CreatedAt
			}
		}
	}
	questionAt := map[string]time.Time{}
	if len(questionIDs) > 0 {
		questions, err := s.deps.Store.ListLadoDecisionReportQuestions(ctx, unique(questionIDs))
		if err != nil {
			return nil, err
		}
		for _, rq := range questions {
			questionAt[rq.ID] = rq.CreatedAt
		}
	}
	for i, d := range out {
		a := d.answer
		var asked time.Time
		switch {
		case a.Kind == domain.LadoAskNeedsInput:
			for j, r := range reports {
				if r.SessionID == a.SessionID && reportKeys[j] == a.AskKey && r.CreatedAt.After(d.askedAt) && !r.CreatedAt.After(a.CreatedAt) {
					asked = r.CreatedAt
					break
				}
			}
		case strings.HasPrefix(a.AskKey, chatPrefix):
			asked = chatAt[askID{a.SessionID, a.AskKey}]
		case strings.HasPrefix(a.AskKey, rqPrefix):
			asked = questionAt[strings.TrimPrefix(a.AskKey, rqPrefix)]
		}
		out[i].askedAt = asked
	}
	return out, nil
}

func unique[T comparable](values []T) []T {
	seen := map[T]bool{}
	var out []T
	for _, v := range values {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func (s *Service) dayStats(decisions []decision) (Decisions, ProjectSwitches) {
	slices.SortStableFunc(decisions, func(a, b decision) int { return a.at.Compare(b.at) })
	var out Decisions
	out.Count = len(decisions)
	type day struct {
		count, switches, outside int
		projects                 map[domain.ProjectID]bool
	}
	var days []*day
	var current *day
	var currentDate string
	for i, d := range decisions {
		date := d.at.In(s.deps.Location).Format(time.DateOnly)
		if current == nil || date != currentDate {
			current = &day{projects: map[domain.ProjectID]bool{}}
			currentDate = date
			days = append(days, current)
		} else if prev := decisions[i-1]; prev.project != d.project {
			current.switches++
			if !prev.handled || !d.handled {
				current.outside++
			}
		}
		if i > 0 && d.at.Sub(decisions[i-1].at) <= time.Minute {
			out.WithinOneMinute++
		}
		current.count++
		current.projects[d.project] = true
	}
	var switches ProjectSwitches
	if len(days) == 0 {
		return out, switches
	}
	counts := make([]float64, len(days))
	projects := make([]float64, len(days))
	var totalSwitches, totalOutside int
	for i, d := range days {
		counts[i] = float64(d.count)
		projects[i] = float64(len(d.projects))
		out.PerDayMax = max(out.PerDayMax, d.count)
		totalSwitches += d.switches
		totalOutside += d.outside
	}
	out.PerDayMedian = medianFloat(counts)
	switches.PerDayAverage = float64(totalSwitches) / float64(len(days))
	switches.OutsideMyTurnPerDayAverage = float64(totalOutside) / float64(len(days))
	switches.ProjectsPerDayMedian = medianFloat(projects)
	return out, switches
}

func medianFloat(values []float64) float64 {
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2]) / 2
}

func p90(values []time.Duration) time.Duration {
	if len(values) == 0 {
		return 0
	}
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	rank := int(math.Ceil(0.9*float64(len(sorted)))) - 1
	return sorted[max(rank, 0)]
}

func calendarDays(from, to time.Time, loc *time.Location) int {
	if !to.After(from) {
		return 0
	}
	start := from.In(loc)
	end := to.Add(-time.Nanosecond).In(loc)
	first := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
	last := time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, time.UTC)
	return int(last.Sub(first).Hours()/24) + 1
}

// IsStatusMessage reports whether text asks how work stands. It reads only
// what the developer typed, and leaves out long texts and LADO notices.
func IsStatusMessage(text string) bool {
	for _, end := range statusMessageEnds {
		if i := strings.Index(text, end); i >= 0 {
			text = text[:i]
		}
	}
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, ladoNoticePrefix) || utf8.RuneCountInString(text) > statusMessageMaxRunes {
		return false
	}
	lower := strings.ToLower(text)
	for _, word := range StatusWords {
		if strings.Contains(lower, word) {
			return true
		}
	}
	return false
}

func countStatusMessages(messages []UserMessage) int {
	type key struct {
		at   int64
		text string
	}
	seen := map[key]bool{}
	n := 0
	for _, m := range messages {
		k := key{m.CreatedAt.UnixNano(), m.Text}
		if seen[k] {
			continue
		}
		seen[k] = true
		if IsStatusMessage(m.Text) {
			n++
		}
	}
	return n
}
