package ladosetup

// LADO fork: the preview and the approval of a repository harness split
// (issue #119, plan decisions 10 to 14). The preview reads the project's
// harness at the tip of its remote default branch, where the cleanup worker
// starts, classifies it and shows the project's splits. The approval checks
// what holds it back before it reads the desktop app's proof, reads and
// hashes the plan again, stores the moved content as blobs, records the
// split pending_merge with its proof and audit event, and creates the
// cleanup task. Nothing reaches a session before that task's PR merged.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	aoprocess "github.com/aoagents/agent-orchestrator/backend/internal/process"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/connectors"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopresence"
)

// Error codes of repository splits, sent to the renderer.
const (
	// CodeSplitNotMovable is an entry chosen to move that cannot; details
	// name it and its reason.
	CodeSplitNotMovable = "LADO_SETUP_SPLIT_NOT_MOVABLE"
	// CodeSplitPending is a project with a split pending_merge or reverting.
	CodeSplitPending = "LADO_SETUP_SPLIT_PENDING"
	// CodeSplitNoBase is a repository without a remote default branch.
	CodeSplitNoBase = "LADO_SETUP_SPLIT_NO_BASE"
	// CodeSplitRevertSecret is a revert whose changed content looks like a
	// secret; details list the entries.
	CodeSplitRevertSecret = "LADO_SETUP_SPLIT_REVERT_SECRET" //nolint:gosec // G101: an error code, not a credential.
	// CodeSplitState is a split that does not exist or is not in the state
	// the request needs.
	CodeSplitState = "LADO_SETUP_SPLIT_STATE"
	// CodeSplitUnavailable is a daemon whose split ports are not wired.
	CodeSplitUnavailable = "LADO_SETUP_SPLIT_UNAVAILABLE"
	// CodeSplitInvalid is a request that names an unknown entry, one twice,
	// an unknown action or instruction target, or nothing to move.
	CodeSplitInvalid = "LADO_SETUP_SPLIT_INVALID"
	// CodeSplitNotFound is a split id LADO does not know.
	CodeSplitNotFound = "LADO_SETUP_SPLIT_NOT_FOUND"
)

// Limits of reading a repository's harness.
const (
	// maxSplitFileBytes is the largest file the split reads; a larger one
	// cannot move.
	maxSplitFileBytes = 1 << 20
	// splitGitTimeout bounds the git calls of one read.
	splitGitTimeout = 30 * time.Second
)

// RepoSplitPreview is what a project's repository harness split would move
// (GET /lado/projects/{projectId}/setup/repo-split).
type RepoSplitPreview struct {
	ProjectID domain.ProjectID
	// BaseRef and BaseCommit are the remote default branch and its tip, both
	// empty when the repository has none; HeadDiffers tells that the main
	// checkout is elsewhere.
	BaseRef     string
	BaseCommit  string
	HeadDiffers bool
	OS          string
	OSVerified  bool
	// LadoMode and RepositoryConnected are the project's LADO state; an
	// approval needs both.
	LadoMode            bool
	RepositoryConnected bool
	Entries             []RepoSplitEntry
	// Splits are the project's splits, newest first.
	Splits []RepoSplitView
}

// RepoSplitChoice names a preview entry and what to do with it.
type RepoSplitChoice struct {
	Tool   domain.LadoSetupTool
	Kind   domain.LadoSetupKind
	Name   string
	Action domain.LadoSetupRepoSplitAction
	// InstructionTarget is where a moved instruction file goes; empty takes
	// both.
	InstructionTarget domain.LadoSetupInstructionTarget
}

// RepoSplitRequest previews an approval, or approves the plan a preview
// hashed (POST /lado/projects/{projectId}/setup/repo-splits). Entries the
// request does not name stay in the repository.
type RepoSplitRequest struct {
	ProjectID  domain.ProjectID
	Entries    []RepoSplitChoice
	DryRun     bool
	PlanSHA256 string
	// Presence returns the human-presence proof of the request; nil when it
	// carried none.
	Presence func(action, subject string) (domain.LadoPresenceProof, error)
}

// RepoSplitPlanView is the dry run of an approval: what moves where, what
// the cleanup removes from the repository and what holds the approval back.
type RepoSplitPlanView struct {
	PlanSHA256          string
	OS                  string
	OSVerified          bool
	LadoMode            bool
	RepositoryConnected bool
	// Items counts the entries that become project items.
	Items        int
	Instructions []RepoSplitInstructionMove
	Connectors   []RepoSplitConnectorMove
	// Kept counts the entries that stay in the repository.
	Kept int
	// DeletePaths are the files and folders the cleanup removes, EditKeys the
	// keys and servers it removes from a file.
	DeletePaths []string
	EditKeys    []RepoSplitKeyEdit
	Warnings    []RepoSplitWarning
	// Conflicts hold the entries chosen to move that cannot
	// (CodeSplitNotMovable).
	Conflicts []RepoSplitConflict
	// Pending tells that the project has a split pending_merge or reverting.
	Pending bool
}

// RepoSplitInstructionMove is a moved instruction file and where it goes.
type RepoSplitInstructionMove struct {
	RepoPath          string
	InstructionTarget domain.LadoSetupInstructionTarget
}

// RepoSplitConnectorMove is a moved server and its connector key.
type RepoSplitConnectorMove struct {
	Name string
	Key  string
}

// RepoSplitKeyEdit is a key the cleanup removes from a file.
type RepoSplitKeyEdit struct {
	Path string
	Key  string
}

// RepoSplitWarning is a warning about one entry, or about the whole split
// when RepoPath is empty.
type RepoSplitWarning struct {
	RepoPath string
	Key      string
	Code     domain.LadoSetupRepoSplitWarning
}

// RepoSplitConflict is a problem that refuses the approval.
type RepoSplitConflict struct {
	Code    string
	Details map[string]any
}

// RepoSplitResult answers an approval: the dry run, or the recorded split.
type RepoSplitResult struct {
	Preview *RepoSplitPlanView
	Applied bool
	Split   *RepoSplitView
	// Warnings name what went wrong after the split was recorded, such as a
	// cleanup task whose issue LADO could not confirm.
	Warnings []string
}

// repoBase is a project's harness at the tip of its remote default branch.
type repoBase struct {
	Ref         string
	Commit      string
	HeadDiffers bool
	Files       []repoFile
	TopDirs     []string
}

// splitState is everything a preview and an approval read.
type splitState struct {
	project domain.ProjectRecord
	base    repoBase
	entries []RepoSplitEntry
	splits  []domain.LadoSetupRepoSplit
	// readyErr is why the project is not ready for a split: LADO mode off or
	// no repository.
	readyErr            error
	ladoMode, connected bool
}

func (st splitState) pending() bool {
	return slices.ContainsFunc(st.splits, func(sp domain.LadoSetupRepoSplit) bool { return sp.State.Open() })
}

func (s *Service) osVerified() bool {
	return domain.LadoSetupDeliveryVerified(s.deps.GOOS, domain.LadoSetupToolClaudeCode)
}

// RepoSplitPreview reads the project's harness at the tip of its remote
// default branch and classifies it. It writes nothing.
func (s *Service) RepoSplitPreview(ctx context.Context, project domain.ProjectID) (RepoSplitPreview, error) {
	st, err := s.readSplit(ctx, project)
	if err != nil {
		return RepoSplitPreview{}, err
	}
	views := make([]RepoSplitView, 0, len(st.splits))
	for _, sp := range st.splits {
		view, err := s.splitView(ctx, sp, nil)
		if err != nil {
			return RepoSplitPreview{}, err
		}
		views = append(views, view)
	}
	return RepoSplitPreview{
		ProjectID: project, BaseRef: st.base.Ref, BaseCommit: st.base.Commit, HeadDiffers: st.base.HeadDiffers,
		OS: s.deps.GOOS, OSVerified: s.osVerified(), LadoMode: st.ladoMode, RepositoryConnected: st.connected,
		Entries: st.entries, Splits: views,
	}, nil
}

// readSplit finds the project, reads and classifies its harness, and reads
// its splits and LADO state.
func (s *Service) readSplit(ctx context.Context, id domain.ProjectID) (splitState, error) {
	if s.deps.Store == nil || s.deps.Projects == nil {
		return splitState{}, apierr.Unavailable(CodeUnavailable, "LADO's local setup is not available in this daemon.")
	}
	records, err := s.deps.Projects.ListProjects(ctx)
	if err != nil {
		return splitState{}, errors.Errorf("list the projects: %w", err)
	}
	i := slices.IndexFunc(records, func(p domain.ProjectRecord) bool { return domain.ProjectID(p.ID) == id && p.ArchivedAt.IsZero() })
	if i < 0 {
		return splitState{}, apierr.NotFound("PROJECT_NOT_FOUND", "Unknown project")
	}
	st := splitState{project: records[i]}
	if kind := st.project.Kind.WithDefault(); kind != domain.ProjectKindSingleRepo || st.project.Path == "" {
		return splitState{}, apierr.Invalid(CodeSplitInvalid, "Only a project with one repository can move its harness to LADO.",
			map[string]any{"reason": "project_kind", "kind": string(kind)})
	}
	if st.splits, err = s.deps.Store.ListLadoSetupRepoSplits(ctx, id); err != nil {
		return splitState{}, err
	}
	ports := s.splitPorts()
	if ports.tasks != nil {
		st.readyErr = ports.tasks.SetupSplitReady(ctx, id)
		var apiErr *apierr.Error
		switch {
		case st.readyErr == nil:
			st.ladoMode, st.connected = true, true
		case errors.As(st.readyErr, &apiErr) && apiErr.Code == "LADO_REPOSITORY_NOT_CONNECTED":
			st.ladoMode = true
		case errors.As(st.readyErr, &apiErr) && apiErr.Code == "LADO_MODE_OFF":
		default:
			return splitState{}, st.readyErr
		}
	} else {
		st.readyErr = apierr.NotImplemented(CodeSplitUnavailable, "Repository harness splits are not available in this daemon.")
	}
	if st.base, err = readRepoBase(ctx, st.project.Path); err != nil {
		return splitState{}, err
	}
	if st.base.Commit == "" {
		return st, nil
	}
	items, err := s.deps.Store.ListLiveLadoSetupItems(ctx)
	if err != nil {
		return splitState{}, err
	}
	managed := map[string]bool{}
	for _, iv := range items {
		if iv.Item.ProjectID == id {
			managed[splitItemKey(iv.Item.Tool, iv.Item.Kind, iv.Item.Name)] = true
		}
	}
	var rulesFiles []string
	for _, f := range []string{st.project.Config.AgentRulesFile, st.project.Config.OrchestratorRulesFile} {
		if f = strings.TrimSpace(f); f != "" {
			rulesFiles = append(rulesFiles, path.Clean(strings.TrimPrefix(strings.ReplaceAll(f, "\\", "/"), "./")))
		}
	}
	st.entries = classifyRepoSplit(splitInput{
		Files: st.base.Files, TopDirs: st.base.TopDirs, RulesFiles: rulesFiles, Managed: managed,
		Connector: s.connectorCheck(ctx, ports.connectors, id),
	})
	return st, nil
}

// connectorCheck checks an .mcp.json server with the connector rules: the
// import's reading, then Create's checks when the connectors are wired.
func (s *Service) connectorCheck(ctx context.Context, conns ProjectConnectors, project domain.ProjectID) func(string, json.RawMessage) (string, domain.LadoSetupRepoSplitReason) {
	return func(name string, def json.RawMessage) (string, domain.LadoSetupRepoSplitReason) {
		in, _, err := connectors.LadoServerInput(name, def, string(project))
		key := in.Key
		switch {
		case errors.Is(err, connectors.ErrLadoConnectorNeedsValues):
			return key, domain.LadoSetupRepoSplitReasonNeedsConnectorValues
		case err != nil:
			return key, domain.LadoSetupRepoSplitReasonConnectorUnsupported
		case conns == nil:
			return key, ""
		}
		got, err := conns.LadoValidate(ctx, in)
		if got != "" {
			key = got
		}
		return key, connectorReason(err)
	}
}

// connectorReason is the reason a connector check's error gives, empty
// without one.
func connectorReason(err error) domain.LadoSetupRepoSplitReason {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, connectors.ErrLadoConnectorKeyTaken):
		return domain.LadoSetupRepoSplitReasonConnectorKeyTaken
	case errors.Is(err, connectors.ErrLadoConnectorNeedsValues):
		return domain.LadoSetupRepoSplitReasonNeedsConnectorValues
	}
	return domain.LadoSetupRepoSplitReasonConnectorUnsupported
}

// ApproveRepoSplit previews an approval (DryRun), or approves the plan the
// preview hashed: the split is recorded pending_merge and its cleanup task
// created.
func (s *Service) ApproveRepoSplit(ctx context.Context, req RepoSplitRequest) (RepoSplitResult, error) {
	if err := checkSplitChoices(req.Entries); err != nil {
		return RepoSplitResult{}, err
	}
	if req.DryRun {
		st, err := s.readSplit(ctx, req.ProjectID)
		if err != nil {
			return RepoSplitResult{}, err
		}
		if st.base.Commit == "" {
			return RepoSplitResult{}, noBase()
		}
		pl, err := s.splitPlan(st, req.Entries)
		if err != nil {
			return RepoSplitResult{}, err
		}
		return RepoSplitResult{Preview: &pl.view}, nil
	}
	// What holds the approval back is checked before the proof is read, so
	// the desktop app never asks for a split the daemon refuses.
	ports := s.splitPorts()
	if !ports.ready() || s.available() != nil {
		return RepoSplitResult{}, apierr.NotImplemented(CodeSplitUnavailable, "Repository harness splits are not available in this daemon.")
	}
	if err := ports.tasks.SetupSplitReady(ctx, req.ProjectID); err != nil {
		return RepoSplitResult{}, err
	}
	if !s.osVerified() {
		return RepoSplitResult{}, apierr.Conflict(CodeOSUnverified,
			"Moving a repository harness is not available on this OS yet: LADO has not checked that sessions get the managed setup here.",
			map[string]any{"os": s.deps.GOOS, "tools": []domain.LadoSetupTool{domain.LadoSetupToolClaudeCode}})
	}
	if err := s.refusePendingSplit(ctx, req.ProjectID); err != nil {
		return RepoSplitResult{}, err
	}
	if req.PlanSHA256 == "" {
		return RepoSplitResult{}, apierr.Invalid(CodeSplitInvalid, "Preview the split first, then confirm it.", nil)
	}
	if req.Presence == nil {
		return RepoSplitResult{}, apierr.Forbidden("LADO_PRESENCE_REQUIRED",
			"Move the repository harness in the AO desktop app. It asks you to confirm, then sends the split itself.")
	}
	proof, err := req.Presence(domain.LadoPresenceSetupRepoSplit, req.PlanSHA256)
	if err != nil {
		return RepoSplitResult{}, err
	}
	used, err := s.deps.Store.LadoPresenceProofUsed(ctx, proof.Nonce)
	if err != nil {
		return RepoSplitResult{}, err
	}
	if used {
		return RepoSplitResult{}, ladopresence.Replayed()
	}
	ap := approvalOf(proof)

	if err := s.lockWrite(ctx); err != nil {
		return RepoSplitResult{}, err
	}
	defer s.unlockWrite()
	st, err := s.readSplit(ctx, req.ProjectID)
	if err != nil {
		return RepoSplitResult{}, err
	}
	if st.base.Commit == "" {
		return RepoSplitResult{}, noBase()
	}
	pl, err := s.splitPlan(st, req.Entries)
	if err != nil {
		return RepoSplitResult{}, err
	}
	if len(pl.view.Conflicts) > 0 {
		c := pl.view.Conflicts[0]
		return RepoSplitResult{}, apierr.Invalid(c.Code, "An entry chosen to move cannot move to LADO.", c.Details)
	}
	if pl.view.PlanSHA256 != req.PlanSHA256 {
		return RepoSplitResult{}, apierr.Conflict(CodeChanged,
			"The repository's harness changed since the preview. Review the new preview and confirm again.",
			map[string]any{"planSha256": pl.view.PlanSHA256})
	}
	if len(pl.moved) == 0 {
		return RepoSplitResult{}, apierr.Invalid(CodeSplitInvalid, "Choose at least one entry to move.", nil)
	}
	// From the store write on, the approval runs to its task: a caller that
	// goes away must not leave a split without one.
	ctx = context.WithoutCancel(ctx)
	split, entries, err := s.recordSplit(ctx, st, pl, ap)
	if err != nil {
		return RepoSplitResult{}, err
	}
	res := RepoSplitResult{Applied: true}
	if warning, err := s.createCleanupTask(ctx, ports.tasks, split, entries); err != nil {
		return RepoSplitResult{}, err
	} else if warning != "" {
		res.Warnings = append(res.Warnings, warning)
	}
	view, err := s.RepoSplit(ctx, split.ID)
	if err != nil {
		return RepoSplitResult{}, err
	}
	res.Split = &view
	return res, nil
}

func noBase() error {
	return apierr.Conflict(CodeSplitNoBase,
		"The repository has no remote default branch (origin/HEAD, origin/main or origin/master). Fetch it, then try again.", nil)
}

func (s *Service) refusePendingSplit(ctx context.Context, project domain.ProjectID) error {
	splits, err := s.deps.Store.ListLadoSetupRepoSplits(ctx, project)
	if err != nil {
		return err
	}
	for _, sp := range splits {
		if sp.State.Open() {
			return splitPending(sp.ID)
		}
	}
	return nil
}

func splitPending(id domain.LadoSetupRepoSplitID) error {
	var details map[string]any
	if id != "" {
		details = map[string]any{"splitId": string(id)}
	}
	return apierr.Conflict(CodeSplitPending,
		"This project already has a split waiting for its pull request or being put back. Finish or discard it first.", details)
}

// checkSplitChoices refuses a request that names an entry twice, an unknown
// action, or an instruction target that is not one.
func checkSplitChoices(choices []RepoSplitChoice) error {
	seen := map[string]bool{}
	for _, c := range choices {
		key := splitItemKey(c.Tool, c.Kind, c.Name)
		switch {
		case c.Name == "" || c.Tool == "" || c.Kind == "":
			return apierr.Invalid(CodeSplitInvalid, "Each entry names its tool, kind and name.", nil)
		case seen[key]:
			return apierr.Invalid(CodeSplitInvalid, "An entry is named twice.", map[string]any{"tool": string(c.Tool), "kind": string(c.Kind), "name": c.Name})
		case c.Action != domain.LadoSetupRepoSplitActionMove && c.Action != domain.LadoSetupRepoSplitActionKeep:
			return apierr.Invalid(CodeSplitInvalid, "An entry's action is move or keep.", map[string]any{"name": c.Name, "action": string(c.Action)})
		case c.InstructionTarget != "" && !c.InstructionTarget.Valid():
			return apierr.Invalid(CodeSplitInvalid, "Instructions go to worker, orchestrator or both.", map[string]any{"name": c.Name})
		}
		seen[key] = true
	}
	return nil
}

// splitPlanned is an approval's plan over a classification.
type splitPlanned struct {
	view RepoSplitPlanView
	// moved are the entries that move, in plan order, with where an
	// instruction file goes.
	moved   []RepoSplitEntry
	targets []domain.LadoSetupInstructionTarget
}

// splitPlan applies the choices to a classification and hashes the plan.
func (s *Service) splitPlan(st splitState, choices []RepoSplitChoice) (splitPlanned, error) {
	byKey := make(map[string]RepoSplitChoice, len(choices))
	for _, c := range choices {
		byKey[splitItemKey(c.Tool, c.Kind, c.Name)] = c
	}
	pl := splitPlanned{view: RepoSplitPlanView{
		OS: s.deps.GOOS, OSVerified: s.osVerified(), LadoMode: st.ladoMode, RepositoryConnected: st.connected,
		Instructions: []RepoSplitInstructionMove{}, Connectors: []RepoSplitConnectorMove{},
		DeletePaths: []string{}, EditKeys: []RepoSplitKeyEdit{}, Warnings: []RepoSplitWarning{}, Conflicts: []RepoSplitConflict{},
		Pending: st.pending(),
	}}
	if st.base.HeadDiffers {
		pl.view.Warnings = append(pl.view.Warnings, RepoSplitWarning{Code: domain.LadoSetupRepoSplitWarnHeadDiffers})
	}
	plan := domain.LadoSetupRepoSplitPlan{Project: domain.ProjectID(st.project.ID), OS: s.deps.GOOS, BaseCommit: st.base.Commit}
	for _, e := range st.entries {
		key := splitItemKey(e.Tool, e.Kind, e.Name)
		c, chosen := byKey[key]
		delete(byKey, key)
		pe := domain.LadoSetupRepoSplitPlanEntry{
			Tool: e.Tool, Kind: e.Kind, Name: e.Name, RepoPath: e.RepoPath, Key: e.Key, SHA256: e.SHA256,
			Target: e.Target, Action: domain.LadoSetupRepoSplitActionKeep,
		}
		if e.Target == domain.LadoSetupRepoSplitTargetConnector {
			pe.ConnectorKey = e.ConnectorKey
		}
		if chosen && c.InstructionTarget != "" && e.Target != domain.LadoSetupRepoSplitTargetInstructions {
			return splitPlanned{}, apierr.Invalid(CodeSplitInvalid, "Only an instruction file has a target.", map[string]any{"name": e.Name})
		}
		if !chosen || c.Action != domain.LadoSetupRepoSplitActionMove {
			pl.view.Kept++
			plan.Entries = append(plan.Entries, pe)
			continue
		}
		if !e.Movable {
			pl.view.Conflicts = append(pl.view.Conflicts, RepoSplitConflict{Code: CodeSplitNotMovable, Details: map[string]any{
				"reason": string(e.Reason), "tool": string(e.Tool), "kind": string(e.Kind), "name": e.Name, "repoPath": e.RepoPath,
			}})
			pl.view.Kept++
			plan.Entries = append(plan.Entries, pe)
			continue
		}
		pe.Action = domain.LadoSetupRepoSplitActionMove
		target := domain.LadoSetupInstructionTarget("")
		switch e.Target {
		case domain.LadoSetupRepoSplitTargetInstructions:
			target = c.InstructionTarget
			if target == "" {
				target = domain.LadoSetupInstructionBoth
			}
			pe.InstructionTarget = target
			pl.view.Instructions = append(pl.view.Instructions, RepoSplitInstructionMove{RepoPath: e.RepoPath, InstructionTarget: target})
		case domain.LadoSetupRepoSplitTargetConnector:
			pl.view.Connectors = append(pl.view.Connectors, RepoSplitConnectorMove{Name: e.Name, Key: e.ConnectorKey})
		default:
			pl.view.Items++
		}
		if e.Key == "" {
			pl.view.DeletePaths = append(pl.view.DeletePaths, e.RepoPath)
		} else {
			pl.view.EditKeys = append(pl.view.EditKeys, RepoSplitKeyEdit{Path: e.RepoPath, Key: e.Key})
		}
		for _, w := range e.Warnings {
			pl.view.Warnings = append(pl.view.Warnings, RepoSplitWarning{RepoPath: e.RepoPath, Key: e.Key, Code: w})
		}
		pl.moved = append(pl.moved, e)
		pl.targets = append(pl.targets, target)
		plan.Entries = append(plan.Entries, pe)
	}
	for _, c := range byKey {
		return splitPlanned{}, apierr.Invalid(CodeSplitInvalid, "An entry is not in the repository's harness.",
			map[string]any{"tool": string(c.Tool), "kind": string(c.Kind), "name": c.Name})
	}
	sum, err := plan.SHA256()
	if err != nil {
		return splitPlanned{}, errors.Errorf("hash the repository split plan: %w", err)
	}
	pl.view.PlanSHA256 = sum
	return pl, nil
}

// recordSplit stores the moved content as blobs and records the split
// pending_merge with its entries, proof and audit event.
func (s *Service) recordSplit(ctx context.Context, st splitState, pl splitPlanned, ap approval) (domain.LadoSetupRepoSplit, []domain.LadoSetupRepoSplitEntry, error) {
	for _, e := range pl.moved {
		if err := s.putBlobs(e.content.blobs); err != nil {
			return domain.LadoSetupRepoSplit{}, nil, errors.Errorf("store the moved content of %s: %w", e.RepoPath, err)
		}
	}
	now := s.now()
	split := domain.LadoSetupRepoSplit{
		ID: domain.LadoSetupRepoSplitID(s.deps.NewID()), ProjectID: domain.ProjectID(st.project.ID),
		State: domain.LadoSetupRepoSplitPendingMerge, BaseRef: st.base.Ref, BaseCommit: st.base.Commit,
		PlanSHA256: pl.view.PlanSHA256, ProofNonce: ap.proof.Nonce, OS: s.deps.GOOS, Actor: ap.actor, CreatedAt: now,
	}
	entries := make([]domain.LadoSetupRepoSplitEntry, 0, len(pl.moved))
	for i, e := range pl.moved {
		entry := domain.LadoSetupRepoSplitEntry{
			SplitID: split.ID, Position: i, Target: e.Target, Tool: e.Tool, Kind: e.Kind, Name: e.Name,
			RepoPath: e.RepoPath, Key: e.Key, OriginalSHA256: e.SHA256,
			ContentKind: e.content.kind, ContentSHA256: e.content.sum, Size: e.content.size, Executable: e.content.exec,
			InstructionTarget: pl.targets[i], State: domain.LadoSetupRepoSplitEntryPending,
		}
		if e.Target == domain.LadoSetupRepoSplitTargetConnector {
			entry.ConnectorKey = e.ConnectorKey
		}
		entries = append(entries, entry)
	}
	event := s.changeEvent(ap, domain.LadoAuditSetupRepoSplitApproved, domain.LadoAuditSubjectSetupRepoSplit, string(split.ID), map[string]any{
		"projectId": st.project.ID, "planSha256": split.PlanSHA256, "baseCommit": split.BaseCommit,
		"entries": len(entries), "os": split.OS,
	})
	err := s.deps.Store.CreateLadoSetupRepoSplit(ctx, split, entries, event, ap.storedProof())
	switch {
	case errors.Is(err, domain.ErrLadoSetupRepoSplitPending):
		return domain.LadoSetupRepoSplit{}, nil, splitPending("")
	case errors.Is(err, domain.ErrLadoPresenceReplayed):
		return domain.LadoSetupRepoSplit{}, nil, ladopresence.Replayed()
	case err != nil:
		return domain.LadoSetupRepoSplit{}, nil, err
	}
	return split, entries, nil
}

// createCleanupTask creates the split's cleanup task and records it. A task
// whose issue or link LADO could not confirm is recorded with a warning. A
// split without a task is abandoned, and the error returned.
func (s *Service) createCleanupTask(ctx context.Context, tasks SplitTasks, split domain.LadoSetupRepoSplit, entries []domain.LadoSetupRepoSplitEntry) (string, error) {
	taskID, err := tasks.CreateSetupSplitTask(ctx, SplitTaskRequest{Kind: SplitTaskCleanup, Split: split, Entries: splitTaskEntries(entries)})
	if taskID == "" {
		if err == nil {
			err = errors.New("the task service returned no task")
		}
		event := s.loopEvent(domain.LadoAuditSetupRepoSplitAbandoned, split.ID, map[string]any{
			"reason": string(domain.LadoSetupRepoSplitTaskMissing), "error": err.Error(),
		})
		if abandonErr := s.deps.Store.AbandonLadoSetupRepoSplit(ctx, split.ID, domain.LadoSetupRepoSplitTaskMissing, s.now(), event); abandonErr != nil {
			s.deps.Log.Warn("LADO could not abandon a repository split without its cleanup task", "split", split.ID, "err", abandonErr)
		}
		return "", err
	}
	if setErr := s.deps.Store.SetLadoSetupRepoSplitTask(ctx, split.ID, taskID, s.now()); setErr != nil {
		return "", setErr
	}
	if err != nil {
		var apiErr *apierr.Error
		if errors.As(err, &apiErr) {
			return apiErr.Code, nil
		}
		return err.Error(), nil
	}
	return "", nil
}

// splitTaskEntries are the task entries of a split's entries.
func splitTaskEntries(entries []domain.LadoSetupRepoSplitEntry) []SplitTaskEntry {
	out := make([]SplitTaskEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, SplitTaskEntry{
			Target: e.Target, Tool: e.Tool, Kind: e.Kind, Name: e.Name, RepoPath: e.RepoPath, Key: e.Key,
			OriginalSHA256: e.OriginalSHA256, InstructionTarget: e.InstructionTarget, ConnectorKey: e.ConnectorKey, Version: 1,
		})
	}
	return out
}

// readRepoBase reads the harness of the repository in dir at the tip of its
// remote default branch: refs/remotes/origin/HEAD, else origin/main, else
// origin/master. It never fetches. A repository without one has an empty
// commit.
func readRepoBase(ctx context.Context, dir string) (repoBase, error) {
	ctx, cancel := context.WithTimeout(ctx, splitGitTimeout)
	defer cancel()
	if _, err := os.Stat(dir); err != nil {
		return repoBase{}, errors.Errorf("read the project folder: %w", err)
	}
	var base repoBase
	refs := []string{"refs/remotes/origin/main", "refs/remotes/origin/master"}
	if out, err := splitGit(ctx, dir, nil, "symbolic-ref", "-q", "refs/remotes/origin/HEAD"); err == nil {
		if ref := strings.TrimSpace(string(out)); ref != "" {
			refs = append([]string{ref}, refs...)
		}
	}
	for _, ref := range refs {
		out, err := splitGit(ctx, dir, nil, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
		if err != nil {
			continue
		}
		base.Ref, base.Commit = strings.TrimPrefix(ref, "refs/remotes/"), strings.TrimSpace(string(out))
		break
	}
	if base.Commit == "" {
		return repoBase{}, nil
	}
	if out, err := splitGit(ctx, dir, nil, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err == nil {
		base.HeadDiffers = strings.TrimSpace(string(out)) != base.Commit
	}
	top, err := splitGit(ctx, dir, nil, "ls-tree", "-z", base.Commit)
	if err != nil {
		return repoBase{}, err
	}
	for _, rec := range bytes.Split(top, []byte{0}) {
		meta, name, ok := strings.Cut(string(rec), "\t")
		if fields := strings.Fields(meta); ok && len(fields) == 3 && fields[1] == "tree" {
			base.TopDirs = append(base.TopDirs, name)
		}
	}
	all, err := splitGit(ctx, dir, nil, "ls-tree", "-r", "-l", "-z", base.Commit)
	if err != nil {
		return repoBase{}, err
	}
	// oids are the blobs to read, idx the files they go to.
	var oids []string
	var idx []int
	for _, rec := range bytes.Split(all, []byte{0}) {
		meta, name, ok := strings.Cut(string(rec), "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 4 || fields[1] != "blob" || !splitFilePath(name) {
			continue
		}
		f := repoFile{Path: name, Mode: fields[0]}
		size, _ := strconv.ParseInt(fields[3], 10, 64)
		switch {
		case f.Mode == gitModeSymlink:
		case size > maxSplitFileBytes:
			f.TooLarge = true
		default:
			oids = append(oids, fields[2])
			idx = append(idx, len(base.Files))
		}
		base.Files = append(base.Files, f)
	}
	if len(oids) == 0 {
		return base, nil
	}
	out, err := splitGit(ctx, dir, strings.NewReader(strings.Join(oids, "\n")+"\n"), "cat-file", "--batch")
	if err != nil {
		return repoBase{}, err
	}
	r := bufio.NewReader(bytes.NewReader(out))
	for _, i := range idx {
		header, err := r.ReadString('\n')
		if err != nil {
			return repoBase{}, errors.Errorf("git cat-file: %w", err)
		}
		fields := strings.Fields(header)
		if len(fields) != 3 || fields[1] != "blob" {
			return repoBase{}, errors.Errorf("git cat-file: unexpected header %q", strings.TrimSpace(header))
		}
		size, err := strconv.Atoi(fields[2])
		if err != nil {
			return repoBase{}, errors.Errorf("git cat-file: size %q", fields[2])
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(r, data); err != nil {
			return repoBase{}, errors.Errorf("git cat-file: %w", err)
		}
		if _, err := r.ReadByte(); err != nil {
			return repoBase{}, errors.Errorf("git cat-file: %w", err)
		}
		base.Files[i].Data = data
	}
	return base, nil
}

// splitGit runs git in dir with every prompt off and returns its output.
func splitGit(ctx context.Context, dir string, stdin io.Reader, args ...string) ([]byte, error) {
	cmd := aoprocess.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=Never")
	cmd.Stdin = stdin
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, errors.Errorf("git %s gave no answer within %s", args[0], splitGitTimeout)
	}
	if err != nil {
		if line, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n"); line != "" {
			return nil, errors.Errorf("git %s: %s", args[0], line)
		}
		return nil, errors.Errorf("git %s: %w", args[0], err)
	}
	return out, nil
}
