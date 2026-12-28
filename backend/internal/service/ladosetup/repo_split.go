package ladosetup

// LADO fork: what happens to a repository harness split after its approval
// (issue #119, plan decisions 6, 7, 14 and 15). DriveRepoSplits, which the
// daemon runs every minute, follows each open split's task: when the
// cleanup task completed (its PR merged), it activates the split in an
// order that is safe to run again — connectors, then instruction blocks,
// then the items, entries and audit event in one transaction — and when the
// revert task completed, it takes everything away again. A revert shows the
// original and the current content and creates the revert task; a split
// that never got its cleanup task can be discarded.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/connectors"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopresence"
)

// splitTaskGrace is how long a split may wait for the task its approval or
// revert creates before LADO gives up on it: the daemon stopped in between.
const splitTaskGrace = 5 * time.Minute

// maxSplitViewContent is how much of an entry's content a view shows.
const maxSplitViewContent = 64 << 10

// splitLoopActor is the audit actor of what the split loop does.
const splitLoopActor = "lado"

// RepoSplitView is a split as the app shows it
// (GET /lado/setup/repo-splits/{splitId}).
type RepoSplitView struct {
	domain.LadoSetupRepoSplit
	// TaskState and IssueURL are the cleanup task's state and issue, empty
	// without a task; RevertTaskState and RevertIssueURL the revert task's.
	TaskState       domain.LadoTaskState
	IssueURL        string
	RevertTaskState domain.LadoTaskState
	RevertIssueURL  string
	// InstructionsMissing tells that a block of an activated split is no
	// longer in the project's instructions: someone saved them without it.
	InstructionsMissing bool
	Entries             []RepoSplitViewEntry
	// StillInRepo are the moved paths (with "#<key>" for a key) the main
	// checkout still holds after activation: it was not pulled yet.
	StillInRepo []string
}

// RepoSplitViewEntry is one entry of a split with its stored content.
type RepoSplitViewEntry struct {
	domain.LadoSetupRepoSplitEntry
	// Content is the moved content as text, at most 64 KiB; Truncated tells
	// that there is more. A folder shows its manifest.
	Content   string
	Truncated bool
}

// RepoSplit returns a split with its entries and their content.
func (s *Service) RepoSplit(ctx context.Context, id domain.LadoSetupRepoSplitID) (RepoSplitView, error) {
	if s.deps.Store == nil {
		return RepoSplitView{}, apierr.Unavailable(CodeUnavailable, "LADO's local setup is not available in this daemon.")
	}
	split, entries, ok, err := s.deps.Store.LadoSetupRepoSplit(ctx, id)
	if err != nil {
		return RepoSplitView{}, err
	}
	if !ok {
		return RepoSplitView{}, apierr.NotFound(CodeSplitNotFound, "Unknown repository split")
	}
	return s.splitView(ctx, split, entries)
}

// splitView builds the view of a split; entries nil reads them.
func (s *Service) splitView(ctx context.Context, split domain.LadoSetupRepoSplit, entries []domain.LadoSetupRepoSplitEntry) (RepoSplitView, error) {
	if entries == nil {
		var err error
		if _, entries, _, err = s.deps.Store.LadoSetupRepoSplit(ctx, split.ID); err != nil {
			return RepoSplitView{}, err
		}
	}
	view := RepoSplitView{LadoSetupRepoSplit: split, Entries: make([]RepoSplitViewEntry, 0, len(entries)), StillInRepo: []string{}}
	var err error
	if view.TaskState, view.IssueURL, err = s.taskOf(ctx, split.TaskID); err != nil {
		return RepoSplitView{}, err
	}
	if view.RevertTaskState, view.RevertIssueURL, err = s.taskOf(ctx, split.RevertTaskID); err != nil {
		return RepoSplitView{}, err
	}
	for _, e := range entries {
		ve := RepoSplitViewEntry{LadoSetupRepoSplitEntry: e}
		if s.deps.Blobs != nil {
			if data, err := s.deps.Blobs.Get(e.ContentSHA256, maxBlobBytes); err == nil {
				if e.ContentKind == domain.LadoSetupContentJSON {
					data = []byte(indentJSON(data))
				}
				if len(data) > maxSplitViewContent {
					data, ve.Truncated = data[:maxSplitViewContent], true
				}
				ve.Content = strings.ToValidUTF8(string(data), "")
			}
		}
		view.Entries = append(view.Entries, ve)
	}
	if split.State == domain.LadoSetupRepoSplitActive || split.State == domain.LadoSetupRepoSplitReverting {
		view.InstructionsMissing = s.instructionsMissing(ctx, split, entries)
		view.StillInRepo = s.stillInRepo(ctx, split.ProjectID, entries)
	}
	return view, nil
}

// taskOf reads a task's state and issue URL; an empty id has neither.
func (s *Service) taskOf(ctx context.Context, id domain.LadoTaskID) (domain.LadoTaskState, string, error) {
	if id == "" {
		return "", "", nil
	}
	task, ok, err := s.deps.Store.LadoTask(ctx, id)
	if err != nil || !ok {
		return "", "", err
	}
	return task.StateAt(s.now()), task.Issue.URL, nil
}

// instructionsMissing reports whether an active instruction entry's block is
// missing from the project's instructions it went to.
func (s *Service) instructionsMissing(ctx context.Context, split domain.LadoSetupRepoSplit, entries []domain.LadoSetupRepoSplitEntry) bool {
	ports := s.splitPorts()
	if ports.instructions == nil {
		return false
	}
	var agent, orch string
	read := false
	for _, e := range entries {
		if e.Target != domain.LadoSetupRepoSplitTargetInstructions || e.State != domain.LadoSetupRepoSplitEntryActive {
			continue
		}
		if !read {
			var err error
			if agent, orch, err = ports.instructions.ProjectRules(ctx, split.ProjectID); err != nil {
				s.deps.Log.Warn("LADO could not read a project's instructions", "project", split.ProjectID, "err", err)
				return false
			}
			read = true
		}
		if e.InstructionTarget.Worker() && !domain.LadoRepoSplitHasInstructionBlock(agent, split.ID, e.RepoPath) ||
			e.InstructionTarget.Orchestrator() && !domain.LadoRepoSplitHasInstructionBlock(orch, split.ID, e.RepoPath) {
			return true
		}
	}
	return false
}

// stillInRepo lists the moved paths and keys the project's main checkout
// still holds.
func (s *Service) stillInRepo(ctx context.Context, project domain.ProjectID, entries []domain.LadoSetupRepoSplitEntry) []string {
	out := []string{}
	if s.deps.Projects == nil {
		return out
	}
	records, err := s.deps.Projects.ListProjects(ctx)
	if err != nil {
		return out
	}
	i := slices.IndexFunc(records, func(p domain.ProjectRecord) bool { return domain.ProjectID(p.ID) == project })
	if i < 0 || records[i].Path == "" {
		return out
	}
	dir := records[i].Path
	files := map[string]map[string]json.RawMessage{}
	for _, e := range entries {
		if e.State != domain.LadoSetupRepoSplitEntryActive && e.State != domain.LadoSetupRepoSplitEntrySkipped {
			continue
		}
		p := filepath.Join(dir, filepath.FromSlash(e.RepoPath))
		if e.Key == "" {
			if _, err := os.Lstat(p); err == nil {
				out = append(out, e.RepoPath)
			}
			continue
		}
		members, seen := files[e.RepoPath]
		if !seen {
			if data, err := readRegular(p); err == nil {
				members, _ = jsonObject(data)
				if e.RepoPath == splitMCPJSON && members != nil {
					members, _ = jsonObject(members[claudeMCPKey])
				}
			}
			files[e.RepoPath] = members
		}
		if _, ok := members[e.Key]; ok {
			out = append(out, e.RepoPath+"#"+e.Key)
		}
	}
	return out
}

// DiscardRepoSplit ends a split pending_merge without a cleanup task, as
// when the daemon stopped before it created the task. Nothing was created,
// so it needs no confirmation. Any other split is refused with
// LADO_SETUP_SPLIT_STATE.
func (s *Service) DiscardRepoSplit(ctx context.Context, id domain.LadoSetupRepoSplitID) (RepoSplitView, error) {
	if s.deps.Store == nil {
		return RepoSplitView{}, apierr.Unavailable(CodeUnavailable, "LADO's local setup is not available in this daemon.")
	}
	event := s.changeEvent(approval{actor: actorHuman}, domain.LadoAuditSetupRepoSplitAbandoned, domain.LadoAuditSubjectSetupRepoSplit, string(id),
		map[string]any{"reason": string(domain.LadoSetupRepoSplitDiscarded)})
	err := s.deps.Store.AbandonLadoSetupRepoSplit(ctx, id, domain.LadoSetupRepoSplitDiscarded, s.now(), event)
	if errors.Is(err, domain.ErrLadoSetupRepoSplitState) {
		return RepoSplitView{}, splitState409("Only a split still waiting for its cleanup task can be discarded.")
	}
	if err != nil {
		return RepoSplitView{}, err
	}
	return s.RepoSplit(ctx, id)
}

func splitState409(message string) error {
	return apierr.Conflict(CodeSplitState, message, nil)
}

// loopEvent is an audit event of the split loop.
func (s *Service) loopEvent(action string, id domain.LadoSetupRepoSplitID, payload map[string]any) domain.LadoAuditEvent {
	data, _ := json.Marshal(payload)
	return domain.LadoAuditEvent{At: s.now(), Actor: splitLoopActor, Action: action, SubjectKind: domain.LadoAuditSubjectSetupRepoSplit, SubjectID: string(id), Payload: data}
}

// DriveRepoSplits moves every open split one step on: it activates a split
// whose cleanup task completed, abandons one whose cleanup task was
// cancelled or closed unmerged or never recorded, completes a revert whose
// task completed and cancels one whose task was cancelled. A split whose
// step fails keeps its error and is tried again on the next call. It
// returns the first error that kept a split from moving on.
func (s *Service) DriveRepoSplits(ctx context.Context) error {
	if s.deps.Store == nil {
		return nil
	}
	splits, err := s.deps.Store.ListOpenLadoSetupRepoSplits(ctx)
	if err != nil {
		return err
	}
	var first error
	for _, split := range splits {
		if err := s.driveSplit(ctx, split); err != nil {
			s.deps.Log.Warn("LADO could not move a repository split on", "split", split.ID, "state", split.State, "err", err)
			if setErr := s.deps.Store.SetLadoSetupRepoSplitError(ctx, split.ID, err.Error(), s.now()); setErr != nil {
				s.deps.Log.Warn("LADO could not record a repository split's error", "split", split.ID, "err", setErr)
			}
			if first == nil {
				first = err
			}
			continue
		}
		if split.Error != "" {
			if err := s.deps.Store.SetLadoSetupRepoSplitError(ctx, split.ID, "", s.now()); err != nil {
				s.deps.Log.Warn("LADO could not clear a repository split's error", "split", split.ID, "err", err)
			}
		}
	}
	return first
}

func (s *Service) driveSplit(ctx context.Context, split domain.LadoSetupRepoSplit) error {
	switch split.State {
	case domain.LadoSetupRepoSplitPendingMerge:
		return s.drivePending(ctx, split)
	case domain.LadoSetupRepoSplitReverting:
		return s.driveReverting(ctx, split)
	}
	return nil
}

// drivePending follows a split's cleanup task.
func (s *Service) drivePending(ctx context.Context, split domain.LadoSetupRepoSplit) error {
	abandon := func(reason domain.LadoSetupRepoSplitAbandonReason) error {
		event := s.loopEvent(domain.LadoAuditSetupRepoSplitAbandoned, split.ID, map[string]any{"reason": string(reason), "taskId": string(split.TaskID)})
		err := s.deps.Store.AbandonLadoSetupRepoSplit(ctx, split.ID, reason, s.now(), event)
		if errors.Is(err, domain.ErrLadoSetupRepoSplitState) {
			// A discard or another loop ended it first.
			return nil
		}
		return err
	}
	if split.TaskID == "" {
		if s.now().Sub(split.CreatedAt) > splitTaskGrace {
			return abandon(domain.LadoSetupRepoSplitTaskMissing)
		}
		return nil
	}
	task, ok, err := s.deps.Store.LadoTask(ctx, split.TaskID)
	if err != nil {
		return err
	}
	if !ok {
		return errors.Errorf("the cleanup task %s is not in the store", split.TaskID)
	}
	switch task.StateAt(s.now()) {
	case domain.LadoTaskCompleted:
		return s.activateSplit(ctx, split)
	case domain.LadoTaskCancelled:
		return abandon(domain.LadoSetupRepoSplitTaskCancelled)
	case domain.LadoTaskClosedUnmerged:
		return abandon(domain.LadoSetupRepoSplitTaskClosedUnmerged)
	}
	// A failed task keeps the split waiting: the developer approves its plan
	// again or cancels the task. The view shows its state.
	return nil
}

// activateSplit creates what a split moved, in an order that is safe to run
// again after any step fails: the connectors (each recorded as soon as it
// exists, found again by key and project when it was not), the instruction
// blocks (skipped where their marker is), then the items, the entries and
// the audit event in one transaction.
func (s *Service) activateSplit(ctx context.Context, split domain.LadoSetupRepoSplit) error {
	ports := s.splitPorts()
	if !ports.ready() {
		return errors.New("repository split ports are not wired")
	}
	_, entries, ok, err := s.deps.Store.LadoSetupRepoSplit(ctx, split.ID)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	if entries, err = s.activateConnectors(ctx, ports.connectors, split, entries); err != nil {
		return err
	}
	activated, err := s.addInstructionBlocks(ctx, ports.instructions, split, entries)
	if err != nil {
		return err
	}
	now := s.now()
	var items []domain.LadoSetupItemWithVersion
	for _, e := range entries {
		if e.State != domain.LadoSetupRepoSplitEntryPending {
			continue
		}
		switch e.Target {
		case domain.LadoSetupRepoSplitTargetItem:
			item := domain.LadoSetupItem{
				ID: domain.LadoSetupItemID(s.deps.NewID()), Tool: e.Tool, Kind: e.Kind, Name: e.Name,
				ProjectID: split.ProjectID, CreatedAt: now,
			}
			items = append(items, domain.LadoSetupItemWithVersion{Item: item, Version: domain.LadoSetupItemVersion{
				ID: domain.LadoSetupItemVersionID(s.deps.NewID()), ItemID: item.ID, Version: 1,
				ContentKind: e.ContentKind, SHA256: e.ContentSHA256, Size: e.Size, Executable: e.Executable,
				Actor: split.Actor, CreatedAt: now,
			}})
			activated = append(activated, domain.LadoSetupRepoSplitEntry{Position: e.Position, ItemID: item.ID})
		case domain.LadoSetupRepoSplitTargetConnector:
			activated = append(activated, domain.LadoSetupRepoSplitEntry{Position: e.Position})
		}
	}
	event := s.loopEvent(domain.LadoAuditSetupRepoSplitActivated, split.ID, map[string]any{
		"projectId": string(split.ProjectID), "taskId": string(split.TaskID), "items": len(items), "entries": len(activated),
	})
	if err := s.deps.Store.ActivateLadoSetupRepoSplit(ctx, split.ID, now, items, activated, event); err != nil {
		return err
	}
	for _, iv := range items {
		if err := s.writeManaged(iv); err != nil {
			s.deps.Log.Warn("LADO could not write a moved item into the managed folder", "item", iv.Item.Name, "err", err)
		}
	}
	s.rescan(ctx)
	return nil
}

// activateConnectors creates the connector of each pending connector entry
// that has none recorded yet, and skips the ones the connector rules refuse
// now. It returns the entries as they are after.
func (s *Service) activateConnectors(ctx context.Context, conns ProjectConnectors, split domain.LadoSetupRepoSplit, entries []domain.LadoSetupRepoSplitEntry) ([]domain.LadoSetupRepoSplitEntry, error) {
	var existing []connectors.Connector
	listed := false
	for i, e := range entries {
		if e.Target != domain.LadoSetupRepoSplitTargetConnector || e.State != domain.LadoSetupRepoSplitEntryPending || e.ConnectorID != "" {
			continue
		}
		if !listed {
			var err error
			if existing, err = conns.List(ctx); err != nil {
				return nil, errors.Errorf("list the connectors: %w", err)
			}
			listed = true
		}
		// An earlier try may have created it and stopped before it recorded
		// the id.
		if j := slices.IndexFunc(existing, func(c connectors.Connector) bool {
			return c.Key == e.ConnectorKey && c.ProjectID == string(split.ProjectID)
		}); j >= 0 {
			if err := s.deps.Store.SetLadoSetupRepoSplitEntryConnector(ctx, split.ID, e.Position, existing[j].ID); err != nil {
				return nil, err
			}
			entries[i].ConnectorID = existing[j].ID
			continue
		}
		def, err := s.deps.Blobs.Get(e.ContentSHA256, maxBlobBytes)
		if err != nil {
			return nil, errors.Errorf("read the definition of server %s: %w", e.Name, err)
		}
		in, _, err := connectors.LadoServerInput(e.Name, def, string(split.ProjectID))
		reason := connectorReason(err)
		if reason == "" {
			in.Key = e.ConnectorKey
			// The workers used these servers from the repository's .mcp.json;
			// they keep them (LADO fork, #253).
			in.Receivers = connectors.ReceiversAll
			_, err = conns.LadoValidate(ctx, in)
			reason = connectorReason(err)
		}
		if reason != "" {
			event := s.loopEvent(domain.LadoAuditSetupRepoSplitEntrySkipped, split.ID, map[string]any{
				"position": e.Position, "name": e.Name, "connectorKey": e.ConnectorKey, "reason": string(reason),
			})
			if err := s.deps.Store.SkipLadoSetupRepoSplitEntry(ctx, split.ID, e.Position, reason, event); err != nil {
				return nil, err
			}
			entries[i].State, entries[i].SkipReason = domain.LadoSetupRepoSplitEntrySkipped, reason
			continue
		}
		created, err := conns.Create(ctx, in)
		if err != nil {
			return nil, errors.Errorf("create the connector %s: %w", e.ConnectorKey, err)
		}
		if err := s.deps.Store.SetLadoSetupRepoSplitEntryConnector(ctx, split.ID, e.Position, created.ID); err != nil {
			return nil, err
		}
		entries[i].ConnectorID = created.ID
	}
	return entries, nil
}

// addInstructionBlocks appends the block of each pending instruction entry
// to the project's instructions it goes to, where its marker is not yet,
// and returns those entries with the instructions' hashes around them. The
// text that is there stays byte for byte; the instructions are written
// right after they are read.
func (s *Service) addInstructionBlocks(ctx context.Context, rules ProjectInstructions, split domain.LadoSetupRepoSplit, entries []domain.LadoSetupRepoSplitEntry) ([]domain.LadoSetupRepoSplitEntry, error) {
	var pending []domain.LadoSetupRepoSplitEntry
	for _, e := range entries {
		if e.Target == domain.LadoSetupRepoSplitTargetInstructions && e.State == domain.LadoSetupRepoSplitEntryPending {
			pending = append(pending, e)
		}
	}
	if len(pending) == 0 {
		return nil, nil
	}
	texts := make([]string, len(pending))
	for i, e := range pending {
		data, err := s.deps.Blobs.Get(e.ContentSHA256, maxBlobBytes)
		if err != nil {
			return nil, errors.Errorf("read the moved %s: %w", e.RepoPath, err)
		}
		texts[i] = string(data)
	}
	agent, orch, err := rules.ProjectRules(ctx, split.ProjectID)
	if err != nil {
		return nil, errors.Errorf("read the project's instructions: %w", err)
	}
	startAgent, startOrch := agent, orch
	out := make([]domain.LadoSetupRepoSplitEntry, 0, len(pending))
	for i, e := range pending {
		before := domain.LadoProjectRulesSHA256(agent, orch)
		if e.InstructionTarget.Worker() {
			if agent, _, err = domain.LadoRepoSplitAppendInstructionBlock(agent, split.ID, e.RepoPath, texts[i]); err != nil {
				return nil, err
			}
		}
		if e.InstructionTarget.Orchestrator() {
			if orch, _, err = domain.LadoRepoSplitAppendInstructionBlock(orch, split.ID, e.RepoPath, texts[i]); err != nil {
				return nil, err
			}
		}
		out = append(out, domain.LadoSetupRepoSplitEntry{
			Position: e.Position, RulesBeforeSHA256: before, RulesAfterSHA256: domain.LadoProjectRulesSHA256(agent, orch),
		})
	}
	var setAgent, setOrch *string
	if agent != startAgent {
		setAgent = &agent
	}
	if orch != startOrch {
		setOrch = &orch
	}
	if setAgent != nil || setOrch != nil {
		if err := rules.SetProjectRules(ctx, split.ProjectID, setAgent, setOrch); err != nil {
			return nil, errors.Errorf("write the project's instructions: %w", err)
		}
	}
	return out, nil
}

// driveReverting follows a split's revert task.
func (s *Service) driveReverting(ctx context.Context, split domain.LadoSetupRepoSplit) error {
	cancel := func(reason string) error {
		event := s.loopEvent(domain.LadoAuditSetupRepoSplitRevertCancelled, split.ID, map[string]any{"reason": reason, "taskId": string(split.RevertTaskID)})
		err := s.deps.Store.CancelLadoSetupRepoSplitRevert(ctx, split.ID, s.now(), event)
		if errors.Is(err, domain.ErrLadoSetupRepoSplitState) {
			return nil
		}
		if err == nil {
			s.removeRevertFiles(split.ID)
		}
		return err
	}
	if split.RevertTaskID == "" {
		if s.now().Sub(split.RevertRequestedAt) > splitTaskGrace {
			return cancel(string(domain.LadoSetupRepoSplitTaskMissing))
		}
		return nil
	}
	task, ok, err := s.deps.Store.LadoTask(ctx, split.RevertTaskID)
	if err != nil {
		return err
	}
	if !ok {
		return errors.Errorf("the revert task %s is not in the store", split.RevertTaskID)
	}
	switch task.StateAt(s.now()) {
	case domain.LadoTaskCompleted:
		return s.completeRevert(ctx, split)
	case domain.LadoTaskCancelled:
		return cancel(string(domain.LadoSetupRepoSplitTaskCancelled))
	case domain.LadoTaskClosedUnmerged:
		return cancel(string(domain.LadoSetupRepoSplitTaskClosedUnmerged))
	}
	return nil
}

// completeRevert takes away what a split created once its revert task put
// the files back: the instruction blocks, the connectors, then the items
// with the state change. Each step is safe to run again.
func (s *Service) completeRevert(ctx context.Context, split domain.LadoSetupRepoSplit) error {
	ports := s.splitPorts()
	if !ports.ready() {
		return errors.New("repository split ports are not wired")
	}
	_, entries, ok, err := s.deps.Store.LadoSetupRepoSplit(ctx, split.ID)
	if err != nil || !ok {
		return err
	}
	agent, orch, err := ports.instructions.ProjectRules(ctx, split.ProjectID)
	if err != nil {
		return errors.Errorf("read the project's instructions: %w", err)
	}
	newAgent, removedAgent := domain.LadoRepoSplitRemoveInstructionBlocks(agent, split.ID)
	newOrch, removedOrch := domain.LadoRepoSplitRemoveInstructionBlocks(orch, split.ID)
	if removedAgent > 0 || removedOrch > 0 {
		var setAgent, setOrch *string
		if removedAgent > 0 {
			setAgent = &newAgent
		}
		if removedOrch > 0 {
			setOrch = &newOrch
		}
		if err := ports.instructions.SetProjectRules(ctx, split.ProjectID, setAgent, setOrch); err != nil {
			return errors.Errorf("write the project's instructions: %w", err)
		}
	}
	var ids []string
	for _, e := range entries {
		if e.Target == domain.LadoSetupRepoSplitTargetConnector && e.ConnectorID != "" && e.State == domain.LadoSetupRepoSplitEntryActive {
			ids = append(ids, e.ConnectorID)
		}
	}
	if len(ids) > 0 {
		existing, err := ports.connectors.List(ctx)
		if err != nil {
			return errors.Errorf("list the connectors: %w", err)
		}
		for _, id := range ids {
			if !slices.ContainsFunc(existing, func(c connectors.Connector) bool { return c.ID == id }) {
				continue
			}
			if err := ports.connectors.Delete(ctx, id); err != nil {
				return errors.Errorf("delete the connector %s: %w", id, err)
			}
		}
	}
	items := s.splitItems(ctx, entries)
	event := s.loopEvent(domain.LadoAuditSetupRepoSplitReverted, split.ID, map[string]any{
		"projectId": string(split.ProjectID), "taskId": string(split.RevertTaskID), "items": len(items), "connectors": len(ids),
	})
	if err := s.deps.Store.CompleteLadoSetupRepoSplitRevert(ctx, split.ID, s.now(), event); err != nil {
		return err
	}
	for _, it := range items {
		if err := s.removeManaged(it); err != nil {
			s.deps.Log.Warn("LADO could not take a reverted item out of the managed folder", "item", it.Name, "err", err)
		}
	}
	s.removeRevertFiles(split.ID)
	s.rescan(ctx)
	return nil
}

// splitItems reads the items a split's active item entries created.
func (s *Service) splitItems(ctx context.Context, entries []domain.LadoSetupRepoSplitEntry) []domain.LadoSetupItem {
	var out []domain.LadoSetupItem
	for _, e := range entries {
		if e.ItemID == "" || e.State != domain.LadoSetupRepoSplitEntryActive {
			continue
		}
		if it, _, ok, err := s.deps.Store.LadoSetupItem(ctx, e.ItemID); err == nil && ok {
			out = append(out, it)
		}
	}
	return out
}

// revertDir is where a revert keeps the changed content its task reads.
func (s *Service) revertDir(id domain.LadoSetupRepoSplitID) string {
	return filepath.Join(s.deps.StateDir, "lado", "repo-splits", string(id), "revert")
}

func (s *Service) removeRevertFiles(id domain.LadoSetupRepoSplitID) {
	if s.deps.StateDir == "" {
		return
	}
	if err := os.RemoveAll(filepath.Dir(s.revertDir(id))); err != nil {
		s.deps.Log.Warn("LADO could not remove a revert's files", "split", id, "err", err)
	}
}

// RevertRequest previews a revert, or starts it
// (POST /lado/setup/repo-splits/{splitId}/revert).
type RevertRequest struct {
	SplitID domain.LadoSetupRepoSplitID
	DryRun  bool
	// Presence returns the proof of the request; nil when it carried none.
	Presence func(action, subject string) (domain.LadoPresenceProof, error)
}

// RevertEntry is one entry a revert puts back.
type RevertEntry struct {
	Target   domain.LadoSetupRepoSplitTarget
	Name     string
	RepoPath string
	Key      string
	// OriginalSHA256 is the moved content's, CurrentSHA256 what LADO holds
	// now; Version is the item's version, 1 for what is not an item.
	OriginalSHA256 string
	CurrentSHA256  string
	Version        int
	Changed        bool
	// SecretSuspected tells that the changed content looks like it holds a
	// secret, which the revert's commit would publish.
	SecretSuspected bool

	position int
	current  []byte
	entry    domain.LadoSetupRepoSplitEntry
}

// RevertPreview is the dry run of a revert.
type RevertPreview struct {
	SplitID      domain.LadoSetupRepoSplitID
	Entries      []RevertEntry
	ChangedCount int
}

// RevertResult answers a revert: the dry run, or the split now reverting.
type RevertResult struct {
	Preview  *RevertPreview
	Applied  bool
	Split    *RepoSplitView
	Warnings []string
}

// RevertRepoSplit previews putting an active split's entries back in the
// repository, or starts it: the split becomes reverting, the changed
// content is written for the revert task to read, and the task is created.
// The moved setup is delivered until the task completes.
func (s *Service) RevertRepoSplit(ctx context.Context, req RevertRequest) (RevertResult, error) {
	if s.deps.Store == nil || s.deps.Blobs == nil {
		return RevertResult{}, apierr.Unavailable(CodeUnavailable, "LADO's local setup is not available in this daemon.")
	}
	split, entries, ok, err := s.deps.Store.LadoSetupRepoSplit(ctx, req.SplitID)
	if err != nil {
		return RevertResult{}, err
	}
	if !ok {
		return RevertResult{}, apierr.NotFound(CodeSplitNotFound, "Unknown repository split")
	}
	if split.State != domain.LadoSetupRepoSplitActive {
		return RevertResult{}, splitState409("Only an active split can be put back.")
	}
	ports := s.splitPorts()
	preview, err := s.revertPreview(ctx, ports, split, entries)
	if err != nil {
		return RevertResult{}, err
	}
	if req.DryRun {
		return RevertResult{Preview: &preview}, nil
	}
	if !ports.ready() || s.deps.StateDir == "" {
		return RevertResult{}, apierr.NotImplemented(CodeSplitUnavailable, "Repository harness splits are not available in this daemon.")
	}
	if err := s.refusePendingSplit(ctx, split.ProjectID); err != nil {
		return RevertResult{}, err
	}
	var secrets []map[string]any
	for _, e := range preview.Entries {
		if e.SecretSuspected {
			secrets = append(secrets, map[string]any{"target": string(e.Target), "name": e.Name, "repoPath": e.RepoPath, "key": e.Key})
		}
	}
	if len(secrets) > 0 {
		return RevertResult{}, apierr.Conflict(CodeSplitRevertSecret,
			"A changed entry looks like it holds a secret, which the pull request would publish. Remove the value in LADO, then put the harness back again.",
			map[string]any{"entries": secrets})
	}
	if req.Presence == nil {
		return RevertResult{}, apierr.Forbidden("LADO_PRESENCE_REQUIRED",
			"Put the harness back in the AO desktop app. It asks you to confirm, then sends the revert itself.")
	}
	proof, err := req.Presence(domain.LadoPresenceSetupRepoSplitRevert, string(split.ID))
	if err != nil {
		return RevertResult{}, err
	}
	used, err := s.deps.Store.LadoPresenceProofUsed(ctx, proof.Nonce)
	if err != nil {
		return RevertResult{}, err
	}
	if used {
		return RevertResult{}, ladopresence.Replayed()
	}
	ap := approvalOf(proof)
	if err := s.lockWrite(ctx); err != nil {
		return RevertResult{}, err
	}
	defer s.unlockWrite()
	ctx = context.WithoutCancel(ctx)

	taskEntries, err := s.writeRevertFiles(split.ID, preview.Entries)
	if err != nil {
		s.removeRevertFiles(split.ID)
		return RevertResult{}, err
	}
	event := s.changeEvent(ap, domain.LadoAuditSetupRepoSplitRevertRequested, domain.LadoAuditSubjectSetupRepoSplit, string(split.ID), map[string]any{
		"projectId": string(split.ProjectID), "entries": len(preview.Entries), "changed": preview.ChangedCount,
	})
	err = s.deps.Store.BeginLadoSetupRepoSplitRevert(ctx, split.ID, s.now(), event, ap.storedProof())
	switch {
	case errors.Is(err, domain.ErrLadoSetupRepoSplitPending):
		s.removeRevertFiles(split.ID)
		return RevertResult{}, splitPending("")
	case errors.Is(err, domain.ErrLadoSetupRepoSplitState):
		s.removeRevertFiles(split.ID)
		return RevertResult{}, splitState409("Only an active split can be put back.")
	case errors.Is(err, domain.ErrLadoPresenceReplayed):
		s.removeRevertFiles(split.ID)
		return RevertResult{}, ladopresence.Replayed()
	case err != nil:
		s.removeRevertFiles(split.ID)
		return RevertResult{}, err
	}
	split.State = domain.LadoSetupRepoSplitReverting
	res := RevertResult{Applied: true}
	taskID, err := ports.tasks.CreateSetupSplitTask(ctx, SplitTaskRequest{Kind: SplitTaskRevert, Split: split, Entries: taskEntries})
	if taskID == "" {
		if err == nil {
			err = errors.New("the task service returned no task")
		}
		cancelEvent := s.loopEvent(domain.LadoAuditSetupRepoSplitRevertCancelled, split.ID, map[string]any{"reason": "task_not_created", "error": err.Error()})
		if cancelErr := s.deps.Store.CancelLadoSetupRepoSplitRevert(ctx, split.ID, s.now(), cancelEvent); cancelErr != nil {
			s.deps.Log.Warn("LADO could not cancel a revert without its task", "split", split.ID, "err", cancelErr)
		}
		s.removeRevertFiles(split.ID)
		return RevertResult{}, err
	}
	if setErr := s.deps.Store.SetLadoSetupRepoSplitRevertTask(ctx, split.ID, taskID, s.now()); setErr != nil {
		return RevertResult{}, setErr
	}
	if err != nil {
		var apiErr *apierr.Error
		if errors.As(err, &apiErr) {
			res.Warnings = append(res.Warnings, apiErr.Code)
		} else {
			res.Warnings = append(res.Warnings, err.Error())
		}
	}
	view, err := s.RepoSplit(ctx, split.ID)
	if err != nil {
		return RevertResult{}, err
	}
	res.Split = &view
	return res, nil
}

// revertPreview compares each active entry's moved content with what LADO
// holds now: an item's latest version, the text of an instruction block. A
// connector always goes back as .mcp.json defined it.
func (s *Service) revertPreview(ctx context.Context, ports repoSplitPorts, split domain.LadoSetupRepoSplit, entries []domain.LadoSetupRepoSplitEntry) (RevertPreview, error) {
	preview := RevertPreview{SplitID: split.ID, Entries: []RevertEntry{}}
	var agent, orch string
	rulesRead := false
	for _, e := range entries {
		if e.State != domain.LadoSetupRepoSplitEntryActive {
			continue
		}
		re := RevertEntry{
			Target: e.Target, Name: e.Name, RepoPath: e.RepoPath, Key: e.Key,
			OriginalSHA256: e.OriginalSHA256, CurrentSHA256: e.ContentSHA256, Version: 1,
			position: e.Position, entry: e,
		}
		switch e.Target {
		case domain.LadoSetupRepoSplitTargetItem:
			_, versions, ok, err := s.deps.Store.LadoSetupItem(ctx, e.ItemID)
			if err != nil {
				return RevertPreview{}, err
			}
			if ok && len(versions) > 0 {
				latest := versions[0]
				for _, v := range versions {
					if v.Version > latest.Version {
						latest = v
					}
				}
				re.Version, re.CurrentSHA256 = latest.Version, latest.SHA256
				if latest.SHA256 != e.ContentSHA256 {
					re.Changed = true
					current, err := s.revertContent(ctx, e, latest)
					if err != nil {
						return RevertPreview{}, err
					}
					re.current = current
					re.SecretSuspected = s.secretInContent(latest.ContentKind, current)
				}
			}
		case domain.LadoSetupRepoSplitTargetInstructions:
			if ports.instructions == nil {
				break
			}
			if !rulesRead {
				var err error
				if agent, orch, err = ports.instructions.ProjectRules(ctx, split.ProjectID); err != nil {
					return RevertPreview{}, errors.Errorf("read the project's instructions: %w", err)
				}
				rulesRead = true
			}
			original, err := s.deps.Blobs.Get(e.ContentSHA256, maxBlobBytes)
			if err != nil {
				return RevertPreview{}, errors.Errorf("read the moved %s: %w", e.RepoPath, err)
			}
			text, found := blockText(agent, split.ID, e.RepoPath)
			if !found {
				text, found = blockText(orch, split.ID, e.RepoPath)
			}
			// A block someone took out goes back as it moved.
			if found && text != strings.TrimSuffix(strings.TrimSuffix(string(original), "\n"), "\r") {
				current := []byte(text + "\n")
				re.Changed, re.CurrentSHA256, re.current = true, sha256Hex(current), current
				re.SecretSuspected = textHasLiteralSecret(text)
			}
		}
		if re.Changed {
			preview.ChangedCount++
		}
		preview.Entries = append(preview.Entries, re)
	}
	return preview, nil
}

// blockText returns the text of the split's block of a file in rules.
func blockText(rules string, id domain.LadoSetupRepoSplitID, repoPath string) (string, bool) {
	for _, b := range domain.LadoRepoSplitInstructionBlocks(rules) {
		if b.SplitID == id && b.RepoPath == repoPath {
			return b.Text, true
		}
	}
	return "", false
}

// revertContent is the stored content of an item's version: a file's bytes,
// a key's value, or a folder's manifest, whose files writeRevertFiles
// writes.
func (s *Service) revertContent(_ context.Context, e domain.LadoSetupRepoSplitEntry, v domain.LadoSetupItemVersion) ([]byte, error) {
	data, err := s.deps.Blobs.Get(v.SHA256, maxBlobBytes)
	if err != nil {
		return nil, errors.Errorf("read the current %s: %w", e.Name, err)
	}
	return data, nil
}

// secretInContent reports whether changed content looks like it holds a
// secret: any secret in a JSON value (env, headers and permissions values
// included), a token shape or bearer credential in a text file or in any
// file of a folder. A folder LADO cannot read counts as one.
func (s *Service) secretInContent(contentKind domain.LadoSetupContentKind, data []byte) bool {
	switch contentKind {
	case domain.LadoSetupContentJSON:
		return jsonHasLiteralSecret(data)
	case domain.LadoSetupContentTree:
		var tree domain.LadoSetupTree
		if json.Unmarshal(data, &tree) != nil {
			return true
		}
		for _, f := range tree.Entries {
			file, err := s.deps.Blobs.Get(f.SHA256, maxBlobBytes)
			if err != nil || textHasLiteralSecret(string(file)) {
				return true
			}
		}
		return false
	}
	return textHasLiteralSecret(string(data))
}

// writeRevertFiles writes the current content of each changed entry under
// the split's revert folder, owner-only, and returns the task
// entries: a changed one names its file. A changed folder is written as a
// folder.
func (s *Service) writeRevertFiles(id domain.LadoSetupRepoSplitID, entries []RevertEntry) ([]SplitTaskEntry, error) {
	dir := s.revertDir(id)
	out := make([]SplitTaskEntry, 0, len(entries))
	for _, re := range entries {
		e := re.entry
		te := SplitTaskEntry{
			Target: e.Target, Tool: e.Tool, Kind: e.Kind, Name: e.Name, RepoPath: e.RepoPath, Key: e.Key,
			OriginalSHA256: e.OriginalSHA256, InstructionTarget: e.InstructionTarget, ConnectorKey: e.ConnectorKey,
			Version: re.Version, Changed: re.Changed, CurrentSHA256: re.CurrentSHA256,
		}
		if re.Changed {
			if err := os.MkdirAll(dir, privateDir); err != nil {
				return nil, err
			}
			p := filepath.Join(dir, strconv.Itoa(re.position))
			if e.Target == domain.LadoSetupRepoSplitTargetItem && e.ContentKind == domain.LadoSetupContentTree {
				var tree domain.LadoSetupTree
				if err := json.Unmarshal(re.current, &tree); err != nil {
					return nil, errors.Errorf("read the manifest of %s: %w", e.Name, err)
				}
				// The folder's files are written owner-only, as the managed
				// folder's are.
				if err := s.writeTreeFiles(p, tree); err != nil {
					return nil, err
				}
			} else if err := atomicWrite(p, re.current, privateFile, os.Rename); err != nil {
				return nil, err
			}
			te.LocalPath = p
		}
		out = append(out, te)
	}
	return out, nil
}
