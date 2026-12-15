// Package ladobundle keeps approval bundles (issue #141,
// docs/LJY-PRD/adr/0021-approval-bundles.md): a live Chat orchestrator of a
// project in LADO mode proposes revisions to approve in stages, the desktop
// app's chat card shows the proposal, and the developer approves the items
// they keep with one presence proof. Proposing approves nothing. An approved
// item of stage k waits for the tasks of every bundle item of an earlier
// stage and of the bundle's after list, until the developer releases a wait;
// the dispatcher starts it once those merged.
package ladobundle

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladorelay"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

const (
	// decidedKeep is how long the list keeps a decided proposal, so the card
	// shows what became of it.
	decidedKeep = 24 * time.Hour
	// issueCheckKeep is how long the card trusts its last read of an issue:
	// it polls every few seconds and the tracker is slow.
	issueCheckKeep = time.Minute
)

// Store keeps the bundles and reads what proposing one checks.
type Store interface {
	GetSession(ctx context.Context, id domain.SessionID) (domain.SessionRecord, bool, error)
	LadoProjectSettings(ctx context.Context, projectID domain.ProjectID) (domain.LadoProjectSettings, error)
	LadoTask(ctx context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error)
	ListLadoTasks(ctx context.Context, projectID domain.ProjectID, includeCancelled bool) ([]domain.LadoTask, error)
	LadoPlanRevision(ctx context.Context, id domain.LadoPlanRevisionID) (domain.LadoPlanRevision, bool, error)
	InsertLadoApprovalBundle(ctx context.Context, b domain.LadoApprovalBundle, proposed domain.LadoAuditEvent,
		superseded func(old domain.LadoApprovalBundleID) domain.LadoAuditEvent) ([]domain.LadoApprovalBundleID, error)
	LadoApprovalBundle(ctx context.Context, id domain.LadoApprovalBundleID) (domain.LadoApprovalBundle, bool, error)
	ListLadoApprovalBundles(ctx context.Context, sessionID domain.SessionID, decidedSince time.Time) ([]domain.LadoApprovalBundle, error)
	DismissLadoApprovalBundle(ctx context.Context, id domain.LadoApprovalBundleID, at time.Time, event domain.LadoAuditEvent) (bool, error)
}

// Tasks approves and reads plans. *ladotask.Service implements it.
type Tasks interface {
	ApprovePlans(ctx context.Context, bundle domain.LadoApprovalBundleID, project domain.ProjectID, items []ladotask.BundleApprovalItem, proof domain.LadoPresenceProof) ([]ladotask.BundleApproval, error)
	Approvability(ctx context.Context, id domain.LadoTaskID) (domain.LadoTask, error)
	PlanFacts(ctx context.Context, revisionID domain.LadoPlanRevisionID) (domain.LadoPlanRisk, int, error)
	IssueCheck(ctx context.Context, task domain.LadoTask) (ladotask.IssueCheck, error)
}

// Deps wires a Service.
type Deps struct {
	Store Store
	Tasks Tasks
	// Clock stamps changes; nil uses time.Now.
	Clock func() time.Time
	// NewID returns a new unique id; nil uses uuid.NewString.
	NewID func() string
	Log   *slog.Logger
}

// Service keeps approval bundles.
type Service struct {
	deps Deps

	mu sync.Mutex
	// issues is the last read of each task's issue, for the card's issue
	// change badge (issueChanged).
	issues map[domain.LadoTaskID]issueRead
}

type issueRead struct {
	sha256 string
	at     time.Time
}

// New returns a Service.
func New(deps Deps) *Service {
	if deps.Clock == nil {
		deps.Clock = time.Now
	}
	if deps.NewID == nil {
		deps.NewID = uuid.NewString
	}
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	return &Service{deps: deps, issues: map[domain.LadoTaskID]issueRead{}}
}

// ProposeInput is an orchestrator's proposal: the tasks of each stage, in
// order, named by task id or issue (#141, 141 or a canonical issue id), the
// tasks outside the bundle every item waits for, and a note.
type ProposeInput struct {
	SessionID domain.SessionID
	Stages    [][]string
	After     []string
	Note      string
}

// View is a bundle as the chat card shows it.
type View struct {
	Bundle domain.LadoApprovalBundle
	After  []TaskRef
	Items  []ItemView
}

// TaskRef is a task the card names: an after task.
type TaskRef struct {
	TaskID domain.LadoTaskID
	Issue  domain.IssueID
	Title  string
	State  domain.LadoTaskState
}

// ItemView is one item of a bundle with what the card shows of it.
type ItemView struct {
	Item           domain.LadoApprovalBundleItem
	Issue          domain.IssueID
	Title          string
	State          domain.LadoTaskState
	RevisionNumber int
	Risk           domain.LadoPlanRisk
	Parts          int
	// IssueChanged says the issue reads otherwise than the plan expects;
	// approving it anyway sends the task back to review at dispatch.
	IssueChanged bool
	// Current says the item's revision is still its task's latest, and
	// Approvable that it may be approved now.
	Current    bool
	Approvable bool
}

// Propose stores a proposal of a live Chat orchestrator of a project in LADO
// mode. Each task must have a latest revision that may be approved now; the
// item pins it. Proposing approves and queues nothing; it supersedes the
// session's open proposal.
func (s *Service) Propose(ctx context.Context, in ProposeInput) (View, error) {
	project, err := s.orchestratorProject(ctx, in.SessionID)
	if err != nil {
		return View{}, err
	}
	note := strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(note) > domain.LadoApprovalBundleMaxNoteRunes {
		return View{}, apierr.Invalid(domain.LadoBundleNoteTooLong,
			fmt.Sprintf("Keep the note within %d characters.", domain.LadoApprovalBundleMaxNoteRunes),
			map[string]any{"max": domain.LadoApprovalBundleMaxNoteRunes})
	}
	if len(in.After) > domain.LadoApprovalBundleMaxAfter {
		return View{}, apierr.Invalid(domain.LadoBundleTooMany,
			fmt.Sprintf("A bundle waits for at most %d other tasks.", domain.LadoApprovalBundleMaxAfter), nil)
	}
	tasks, err := s.deps.Store.ListLadoTasks(ctx, project, true)
	if err != nil {
		s.deps.Log.Error("LADO could not list tasks for a bundle", "project", project, "err", err)
		return View{}, apierr.Internal(domain.LadoBundleLoadFailed, "Failed to read the project's tasks")
	}
	b := domain.LadoApprovalBundle{
		ID:                    domain.LadoApprovalBundleID("lado-bundle-" + s.deps.NewID()),
		ProjectID:             project,
		OrchestratorSessionID: in.SessionID,
		Note:                  note,
		State:                 domain.LadoApprovalBundleProposed,
		CreatedAt:             s.deps.Clock().UTC(),
	}
	for i, stage := range in.Stages {
		if len(stage) == 0 {
			return View{}, apierr.Invalid(domain.LadoBundleStageInvalid, fmt.Sprintf("Stage %d names no task.", i+1), nil)
		}
		for _, ref := range stage {
			task, err := resolve(tasks, ref)
			if err != nil {
				return View{}, err
			}
			current, err := s.deps.Tasks.Approvability(ctx, task.ID)
			if err != nil {
				return View{}, notApprovable(ref, task.ID, err)
			}
			b.Items = append(b.Items, domain.LadoApprovalBundleItem{
				BundleID:       b.ID,
				Position:       len(b.Items),
				TaskID:         task.ID,
				RevisionID:     current.Plan.Latest.ID,
				RevisionSHA256: current.Plan.Latest.SHA256,
				Stage:          i + 1,
			})
		}
	}
	if err := domain.ValidateLadoApprovalBundleItems(b.Items); err != nil {
		var itemsErr *domain.LadoApprovalBundleItemsError
		if errors.As(err, &itemsErr) {
			return View{}, apierr.Invalid(itemsErr.Code, itemsErr.Message, nil)
		}
		return View{}, err
	}
	for _, ref := range in.After {
		task, err := resolve(tasks, ref)
		if err != nil {
			return View{}, err
		}
		switch {
		case slices.ContainsFunc(b.Items, func(item domain.LadoApprovalBundleItem) bool { return item.TaskID == task.ID }):
			return View{}, apierr.Invalid(domain.LadoBundleInvalid,
				fmt.Sprintf("%s is a task of the bundle; put it in an earlier stage instead of after.", ref), map[string]any{"task": ref})
		case !task.CancelledAt.IsZero():
			return View{}, apierr.Conflict(domain.LadoBundleWaitTaskInvalid, fmt.Sprintf("%s was cancelled; nothing can wait for it.", ref), map[string]any{"task": ref})
		case slices.Contains(b.After, task.ID):
			continue
		}
		b.After = append(b.After, task.ID)
	}
	payload, _ := json.Marshal(proposalAudit(b))
	proposed := domain.LadoAuditEvent{
		At: b.CreatedAt, Actor: "orchestrator:" + string(in.SessionID), Action: domain.LadoBundleAuditProposed,
		SubjectKind: "approval_bundle", SubjectID: string(b.ID), Payload: payload,
	}
	superseded := func(old domain.LadoApprovalBundleID) domain.LadoAuditEvent {
		payload, _ := json.Marshal(map[string]any{"bundle": string(old), "supersededBy": string(b.ID), "session": string(in.SessionID)})
		return domain.LadoAuditEvent{
			At: b.CreatedAt, Actor: "orchestrator:" + string(in.SessionID), Action: domain.LadoBundleAuditSuperseded,
			SubjectKind: "approval_bundle", SubjectID: string(old), Payload: payload,
		}
	}
	replaced, err := s.deps.Store.InsertLadoApprovalBundle(ctx, b, proposed, superseded)
	if err != nil {
		s.deps.Log.Error("LADO could not save an approval bundle", "session", in.SessionID, "err", err)
		return View{}, apierr.Internal(domain.LadoBundleSaveFailed, "Failed to save the bundle")
	}
	b.SupersededCount = len(replaced)
	return s.view(ctx, b), nil
}

// List returns a session's open proposals and those decided in the last 24
// hours, newest first.
func (s *Service) List(ctx context.Context, sessionID domain.SessionID) ([]View, error) {
	if strings.TrimSpace(string(sessionID)) == "" {
		return nil, apierr.Invalid(domain.LadoBundleInvalid, "Name the orchestrator session.", map[string]any{"field": "sessionId"})
	}
	bundles, err := s.deps.Store.ListLadoApprovalBundles(ctx, sessionID, s.deps.Clock().UTC().Add(-decidedKeep))
	if err != nil {
		s.deps.Log.Error("LADO could not list approval bundles", "session", sessionID, "err", err)
		return nil, apierr.Internal(domain.LadoBundleLoadFailed, "Failed to read the bundles")
	}
	views := make([]View, 0, len(bundles))
	for _, b := range bundles {
		views = append(views, s.view(ctx, b))
	}
	return views, nil
}

// Get returns one bundle.
func (s *Service) Get(ctx context.Context, id domain.LadoApprovalBundleID) (View, error) {
	b, err := s.bundle(ctx, id)
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, b), nil
}

// Choice is one item the developer approves: its revision and the hashes
// the desktop app read from the daemon, at the stage they chose.
type Choice struct {
	RevisionID   domain.LadoPlanRevisionID
	SHA256       string
	PolicySHA256 string
	Stage        int
}

// ApproveInput is the developer's approval of a bundle: the items they keep
// and the waits they release.
type ApproveInput struct {
	BundleID  domain.LadoApprovalBundleID
	Items     []Choice
	DropWaits []domain.LadoTaskID
	Proof     domain.LadoPresenceProof
}

// Approve approves the items the developer kept of an open proposal with one
// presence proof. The items must be items of the bundle, each once; the
// waits released must be after tasks or tasks of the bundle. The waits are
// computed over the whole bundle (domain.LadoApprovalBundleWaits): an item
// left out still holds the later stages until its wait is released.
func (s *Service) Approve(ctx context.Context, in ApproveInput) (View, []ladotask.BundleApproval, error) {
	b, err := s.bundle(ctx, in.BundleID)
	if err != nil {
		return View{}, nil, err
	}
	if b.State != domain.LadoApprovalBundleProposed {
		return View{}, nil, notProposed(b)
	}
	if len(in.Items) == 0 {
		return View{}, nil, apierr.Invalid(domain.LadoBundleEmpty, "Keep at least one task of the bundle to approve.", nil)
	}
	byRevision := make(map[domain.LadoPlanRevisionID]domain.LadoApprovalBundleItem, len(b.Items))
	known := make(map[domain.LadoTaskID]bool, len(b.Items)+len(b.After))
	for _, item := range b.Items {
		byRevision[item.RevisionID] = item
		known[item.TaskID] = true
	}
	for _, task := range b.After {
		known[task] = true
	}
	choices := make([]domain.LadoApprovalBundleChoice, 0, len(in.Items))
	seen := map[domain.LadoPlanRevisionID]bool{}
	for _, c := range in.Items {
		if _, ok := byRevision[c.RevisionID]; !ok || seen[c.RevisionID] {
			return View{}, nil, apierr.Invalid(domain.LadoBundleItemUnknown, "Approve only the bundle's own items, each once.",
				map[string]any{"revisionId": string(c.RevisionID)})
		}
		if c.Stage < 1 || c.Stage > domain.LadoApprovalBundleMaxItems {
			return View{}, nil, apierr.Invalid(domain.LadoBundleStageInvalid,
				fmt.Sprintf("Stages are numbered from 1 to %d.", domain.LadoApprovalBundleMaxItems), map[string]any{"revisionId": string(c.RevisionID)})
		}
		seen[c.RevisionID] = true
		choices = append(choices, domain.LadoApprovalBundleChoice{RevisionID: c.RevisionID, Stage: c.Stage})
	}
	for _, task := range in.DropWaits {
		if !known[task] {
			return View{}, nil, apierr.Invalid(domain.LadoBundleWaitUnknown, "Release only the waits the bundle names.",
				map[string]any{"taskId": string(task)})
		}
	}
	waits := domain.LadoApprovalBundleWaits(b.Items, b.After, choices, in.DropWaits)
	items := make([]ladotask.BundleApprovalItem, len(in.Items))
	for i, c := range in.Items {
		items[i] = ladotask.BundleApprovalItem{
			Position:     byRevision[c.RevisionID].Position,
			RevisionID:   c.RevisionID,
			SHA256:       c.SHA256,
			PolicySHA256: c.PolicySHA256,
			Stage:        c.Stage,
			WaitsFor:     waits[i],
		}
	}
	approvals, err := s.deps.Tasks.ApprovePlans(ctx, b.ID, b.ProjectID, items, in.Proof)
	if err != nil {
		return View{}, nil, err
	}
	view, err := s.Get(ctx, b.ID)
	if err != nil {
		return View{}, nil, err
	}
	return view, approvals, nil
}

// Dismiss closes an open proposal without approving any of it.
func (s *Service) Dismiss(ctx context.Context, id domain.LadoApprovalBundleID) (View, error) {
	b, err := s.bundle(ctx, id)
	if err != nil {
		return View{}, err
	}
	if b.State != domain.LadoApprovalBundleProposed {
		return View{}, notProposed(b)
	}
	at := s.deps.Clock().UTC()
	payload, _ := json.Marshal(map[string]any{"bundle": string(b.ID), "session": string(b.OrchestratorSessionID)})
	ok, err := s.deps.Store.DismissLadoApprovalBundle(ctx, b.ID, at, domain.LadoAuditEvent{
		At: at, Actor: "human", Action: domain.LadoBundleAuditDismissed, SubjectKind: "approval_bundle", SubjectID: string(b.ID), Payload: payload,
	})
	if err != nil {
		s.deps.Log.Error("LADO could not dismiss an approval bundle", "bundle", b.ID, "err", err)
		return View{}, apierr.Internal(domain.LadoBundleSaveFailed, "Failed to save the bundle")
	}
	if !ok {
		return View{}, notProposed(b)
	}
	return s.Get(ctx, b.ID)
}

// orchestratorProject returns the project of a live Chat orchestrator of a
// project in LADO mode, the only sessions that may propose: the card lives
// in the orchestrator's chat.
func (s *Service) orchestratorProject(ctx context.Context, id domain.SessionID) (domain.ProjectID, error) {
	rec, ok, err := s.deps.Store.GetSession(ctx, id)
	if err != nil {
		s.deps.Log.Error("LADO could not read a session proposing a bundle", "session", id, "err", err)
		return "", apierr.Internal(domain.LadoBundleLoadFailed, "Failed to read the session")
	}
	if !ok || rec.Kind != domain.KindOrchestrator || rec.ProjectID == "" || rec.IsTerminated || rec.Activity.State == domain.ActivityExited {
		return "", apierr.New(apierr.KindForbidden, domain.LadoBundleNotOrchestrator,
			"Only a live orchestrator of a LADO project can propose an approval bundle.", map[string]any{"sessionId": string(id)})
	}
	if domain.NormalizeSessionMode(rec.Mode) != domain.SessionModeChat {
		return "", apierr.Conflict(domain.LadoBundleTerminalOrchestrator,
			"The approval card shows in a Chat orchestrator's conversation; a terminal orchestrator has none. Ask the developer to approve the plans on the board.",
			map[string]any{"sessionId": string(id)})
	}
	settings, err := s.deps.Store.LadoProjectSettings(ctx, rec.ProjectID)
	if err != nil {
		s.deps.Log.Error("LADO could not read a project's settings for a bundle", "project", rec.ProjectID, "err", err)
		return "", apierr.Internal(domain.LadoBundleLoadFailed, "Failed to read the project's settings")
	}
	if !settings.LadoMode {
		return "", apierr.Conflict(domain.LadoBundleNotLadoProject, "This project is not in LADO mode.", map[string]any{"projectId": string(rec.ProjectID)})
	}
	return rec.ProjectID, nil
}

func (s *Service) bundle(ctx context.Context, id domain.LadoApprovalBundleID) (domain.LadoApprovalBundle, error) {
	b, ok, err := s.deps.Store.LadoApprovalBundle(ctx, id)
	if err != nil {
		s.deps.Log.Error("LADO could not read an approval bundle", "bundle", id, "err", err)
		return domain.LadoApprovalBundle{}, apierr.Internal(domain.LadoBundleLoadFailed, "Failed to read the bundle")
	}
	if !ok {
		return domain.LadoApprovalBundle{}, apierr.NotFound(domain.LadoBundleNotFound, "Unknown approval bundle")
	}
	return b, nil
}

// view reads what the card shows of b's items and after tasks. A read that
// fails leaves the item as not approvable rather than failing the list.
func (s *Service) view(ctx context.Context, b domain.LadoApprovalBundle) View {
	v := View{Bundle: b, After: make([]TaskRef, 0, len(b.After)), Items: make([]ItemView, 0, len(b.Items))}
	for _, id := range b.After {
		ref := TaskRef{TaskID: id}
		if task, ok, err := s.deps.Store.LadoTask(ctx, id); err == nil && ok {
			ref.Issue, ref.Title, ref.State = task.IssueRef, task.Issue.Title, task.State()
		}
		v.After = append(v.After, ref)
	}
	open := b.State == domain.LadoApprovalBundleProposed
	for _, item := range b.Items {
		iv := ItemView{Item: item}
		if rev, ok, err := s.deps.Store.LadoPlanRevision(ctx, item.RevisionID); err == nil && ok {
			iv.RevisionNumber = rev.Number
		}
		if risk, parts, err := s.deps.Tasks.PlanFacts(ctx, item.RevisionID); err == nil {
			iv.Risk, iv.Parts = risk, parts
		}
		task, err := s.deps.Tasks.Approvability(ctx, item.TaskID)
		if task.ID == "" {
			if t, ok, readErr := s.deps.Store.LadoTask(ctx, item.TaskID); readErr == nil && ok {
				task = t
			}
		}
		iv.Issue, iv.Title, iv.State = task.IssueRef, task.Issue.Title, task.State()
		iv.Current = task.Plan.Latest.ID == item.RevisionID && task.Plan.Latest.SHA256 == item.RevisionSHA256
		iv.Approvable = open && err == nil && iv.Current
		if open && iv.Current && task.ID != "" {
			iv.IssueChanged = s.issueChanged(ctx, task)
		}
		v.Items = append(v.Items, iv)
	}
	return v
}

// issueChanged reports whether the task's issue reads otherwise than its
// plan expects, from a read at most issueCheckKeep old. A read that fails
// says nothing changed: the dispatcher checks again before starting.
func (s *Service) issueChanged(ctx context.Context, task domain.LadoTask) bool {
	now := s.deps.Clock()
	s.mu.Lock()
	last, ok := s.issues[task.ID]
	s.mu.Unlock()
	if !ok || now.Sub(last.at) > issueCheckKeep {
		check, err := s.deps.Tasks.IssueCheck(ctx, task)
		if err != nil {
			s.deps.Log.Debug("LADO could not read an issue for an approval card", "task", task.ID, "err", err)
			return false
		}
		last = issueRead{sha256: check.SHA256, at: now}
		s.mu.Lock()
		s.issues[task.ID] = last
		s.mu.Unlock()
	}
	return last.sha256 != task.Plan.ExpectedIssueSHA256()
}

// resolve finds the task ref names among a project's tasks: by task id, or
// by issue, where a live task wins over cancelled ones of the same issue.
func resolve(tasks []domain.LadoTask, ref string) (domain.LadoTask, error) {
	ref = strings.TrimSpace(ref)
	if strings.HasPrefix(ref, "lado-task-") {
		for _, task := range tasks {
			if string(task.ID) == ref {
				return task, nil
			}
		}
		return domain.LadoTask{}, taskNotFound(ref)
	}
	match, ok := ladorelay.MatchIssue(ref)
	if !ok {
		return domain.LadoTask{}, apierr.Invalid(domain.LadoBundleInvalid,
			fmt.Sprintf("%q names no task: give a task id (lado-task-…) or an issue number (#141).", ref), map[string]any{"task": ref})
	}
	var found, live []domain.LadoTask
	for _, task := range tasks {
		if task.IssueRef != "" && match(task.IssueRef) {
			found = append(found, task)
			if task.CancelledAt.IsZero() {
				live = append(live, task)
			}
		}
	}
	if len(live) > 0 {
		found = live
	}
	switch len(found) {
	case 0:
		return domain.LadoTask{}, taskNotFound(ref)
	case 1:
		return found[0], nil
	}
	candidates := make([]map[string]any, 0, len(found))
	for _, task := range found {
		candidates = append(candidates, map[string]any{"taskId": string(task.ID), "issue": string(task.IssueRef)})
	}
	return domain.LadoTask{}, apierr.Conflict(domain.LadoBundleTaskAmbiguous,
		fmt.Sprintf("Issue %s names more than one task of this project; name the task by its id.", ref), map[string]any{"candidates": candidates})
}

func taskNotFound(ref string) error {
	return apierr.NotFound(domain.LadoBundleTaskNotFound, fmt.Sprintf("This project has no LADO task %s.", ref))
}

// notApprovable is the error of a proposal naming a task whose latest
// revision cannot be approved now, with why.
func notApprovable(ref string, task domain.LadoTaskID, err error) error {
	details := map[string]any{"task": ref, "taskId": string(task)}
	message := err.Error()
	var apiErr *apierr.Error
	if errors.As(err, &apiErr) {
		details["reason"] = apiErr.Code
		message = apiErr.Message
	}
	return apierr.Conflict(domain.LadoBundleTaskNotApprovable, fmt.Sprintf("%s cannot be approved now: %s", ref, message), details)
}

func notProposed(b domain.LadoApprovalBundle) error {
	return apierr.Conflict(domain.LadoBundleNotProposed, "This bundle was already approved, dismissed or replaced by a newer proposal.",
		map[string]any{"state": string(b.State), "supersededBy": string(b.SupersededBy)})
}

func proposalAudit(b domain.LadoApprovalBundle) map[string]any {
	items := make([]map[string]any, 0, len(b.Items))
	for _, item := range b.Items {
		items = append(items, map[string]any{"task": item.TaskID, "revision": item.RevisionID, "sha256": item.RevisionSHA256, "stage": item.Stage})
	}
	return map[string]any{
		"bundle": string(b.ID), "project": string(b.ProjectID), "session": string(b.OrchestratorSessionID),
		"items": items, "after": b.After, "noteChars": utf8.RuneCountInString(b.Note),
	}
}
