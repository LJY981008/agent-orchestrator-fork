package ladotask

// Approving the items of an approval bundle with one presence proof (issue
// #141, docs/LJY-PRD/adr/0021-approval-bundles.md). Each item takes the
// checks of a single approval (prepareApproval); the waits come from the
// bundle service, which computes them over the whole bundle.

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopresence"
)

// BundleApprovalItem is one item of a bundle the developer approves: the
// revision and hashes they saw, its position in the bundle, its stage and
// the tasks it waits for.
type BundleApprovalItem struct {
	Position     int
	RevisionID   domain.LadoPlanRevisionID
	SHA256       string
	PolicySHA256 string
	Stage        int
	WaitsFor     []domain.LadoTaskID
}

// BundleApproval is one approval ApprovePlans made.
type BundleApproval struct {
	RevisionID domain.LadoPlanRevisionID
	TaskID     domain.LadoTaskID
	ApprovalID domain.LadoPlanApprovalID
	WaitsFor   []domain.LadoTaskID
}

// ApprovePlans approves items of bundle in project with one presence proof:
// all of them or none (decision 6 of the #141 plan). Each item takes the
// checks of ApprovePlan, and an item that fails them refuses the whole
// approval with its error, whose details name the item's revisionId and
// taskId. The tasks an item waits for must be tasks of project other than
// its own and not cancelled, and following the waits of the valid approvals
// of other tasks must not lead back to a task of the bundle
// (LADO_BUNDLE_WAIT_CYCLE). Each plan.approved audit event names the bundle,
// the item's stage and waits, and the bundle gets one plan.bundle_approved
// event.
func (s *Service) ApprovePlans(ctx context.Context, bundle domain.LadoApprovalBundleID, project domain.ProjectID, items []BundleApprovalItem, proof domain.LadoPresenceProof) ([]BundleApproval, error) {
	if len(items) == 0 {
		return nil, apierr.Invalid(domain.LadoBundleEmpty, "Keep at least one task of the bundle to approve.", nil)
	}
	preps := make([]preparedApproval, len(items))
	seen := map[domain.LadoTaskID]bool{}
	for i, item := range items {
		prep, err := s.prepareApproval(ctx, item.RevisionID, item.SHA256, item.PolicySHA256, "")
		if err != nil {
			return nil, withItem(err, item.RevisionID, prep.task.ID, s.revisionTask(ctx, item.RevisionID))
		}
		if prep.task.ProjectID != project {
			return nil, withItem(apierr.Conflict(domain.LadoBundleInvalid, "This task belongs to another project than the bundle.", nil),
				item.RevisionID, prep.task.ID, "")
		}
		if seen[prep.task.ID] {
			return nil, withItem(apierr.Invalid(domain.LadoBundleDuplicateTask, "A task can be approved once per bundle.", nil),
				item.RevisionID, prep.task.ID, "")
		}
		seen[prep.task.ID] = true
		preps[i] = prep
	}
	if err := s.checkBundleWaits(ctx, project, items, preps); err != nil {
		return nil, err
	}

	now := s.deps.Clock().UTC()
	approvals := make([]domain.LadoBundleItemApproval, len(items))
	results := make([]BundleApproval, len(items))
	summary := make([]map[string]any, len(items))
	for i, item := range items {
		itemProof := proof
		itemProof.Nonce = derivedNonce(proof.Nonce, i)
		approval, entry, fields := s.approvalRecords(preps[i], itemProof, now)
		waits := nonNil(item.WaitsFor)
		fields["bundle"] = string(bundle)
		fields["stage"] = item.Stage
		fields["waitsFor"] = waits
		payload, _ := json.Marshal(fields)
		snapshot := preps[i].snapshot
		snapshot.ApprovalID = approval.ID
		approvals[i] = domain.LadoBundleItemApproval{
			Position: item.Position,
			Approval: approval,
			Snapshot: snapshot,
			Entry:    entry,
			Event: domain.LadoAuditEvent{
				At: now, Actor: presenceActor(proof), Action: "plan.approved",
				SubjectKind: "plan_revision", SubjectID: string(item.RevisionID), Payload: payload,
			},
			Waits: waits,
		}
		results[i] = BundleApproval{RevisionID: item.RevisionID, TaskID: preps[i].task.ID, ApprovalID: approval.ID, WaitsFor: waits}
		summary[i] = map[string]any{
			"task": preps[i].task.ID, "issue": preps[i].task.IssueRef, "revision": preps[i].rev.Number,
			"approval": approval.ID, "stage": item.Stage, "waitsFor": waits,
		}
	}
	payload, _ := json.Marshal(map[string]any{
		"bundle": string(bundle), "project": string(project), "items": summary, "proof": proof.Nonce, "dev": proof.Dev,
	})
	err := s.deps.Store.ApproveLadoPlanBundle(ctx, bundle, approvals, proof, now, domain.LadoAuditEvent{
		At: now, Actor: presenceActor(proof), Action: domain.LadoBundleAuditApproved,
		SubjectKind: "approval_bundle", SubjectID: string(bundle), Payload: payload,
	})
	switch {
	case errors.Is(err, domain.ErrLadoPresenceReplayed):
		return nil, ladopresence.Replayed()
	case errors.Is(err, domain.ErrLadoPlanSuperseded):
		return nil, superseded()
	case errors.Is(err, domain.ErrLadoRulesChanged):
		return nil, rulesChanged()
	case errors.Is(err, domain.ErrLadoBundleNotProposed):
		return nil, apierr.Conflict(domain.LadoBundleNotProposed, "This bundle was already approved, dismissed or replaced by a newer proposal.", nil)
	case errors.Is(err, domain.ErrLadoBundleWaitCycle):
		return nil, apierr.Conflict(domain.LadoBundleWaitCycle, "These tasks would wait for each other through approvals given meanwhile. Release a wait and approve again.", nil)
	case err != nil:
		s.deps.Log.Error("LADO could not record a bundle approval", "bundle", bundle, "err", err)
		return nil, apierr.Internal(domain.LadoBundleApproveFailed, "Failed to save the approvals")
	}
	return results, nil
}

// checkBundleWaits checks the tasks the items wait for and refuses waits
// that would form a cycle with the valid approvals of other tasks.
func (s *Service) checkBundleWaits(ctx context.Context, project domain.ProjectID, items []BundleApprovalItem, preps []preparedApproval) error {
	fresh := make(map[domain.LadoTaskID][]domain.LadoTaskID, len(items))
	for i, item := range items {
		fresh[preps[i].task.ID] = item.WaitsFor
	}
	checked := map[domain.LadoTaskID]bool{}
	for i, item := range items {
		self := preps[i].task.ID
		for _, wait := range item.WaitsFor {
			if wait == self {
				return withItem(apierr.Invalid(domain.LadoBundleWaitTaskInvalid, "A task cannot wait for itself.", map[string]any{"waitTaskId": string(wait)}),
					item.RevisionID, self, "")
			}
			if checked[wait] {
				continue
			}
			task, err := s.task(ctx, wait)
			if err != nil {
				return withItem(apierr.Invalid(domain.LadoBundleWaitTaskInvalid, fmt.Sprintf("Task %s to wait for does not exist.", wait),
					map[string]any{"waitTaskId": string(wait)}), item.RevisionID, self, "")
			}
			switch {
			case task.ProjectID != project:
				return withItem(apierr.Invalid(domain.LadoBundleWaitTaskInvalid, fmt.Sprintf("Task %s to wait for belongs to another project.", wait),
					map[string]any{"waitTaskId": string(wait)}), item.RevisionID, self, "")
			case !task.CancelledAt.IsZero():
				return withItem(apierr.Conflict(domain.LadoBundleWaitTaskInvalid, fmt.Sprintf("Task %s to wait for was cancelled; release the wait.", wait),
					map[string]any{"waitTaskId": string(wait)}), item.RevisionID, self, "")
			}
			checked[wait] = true
		}
	}
	waitsOf := func(task domain.LadoTaskID) ([]domain.LadoTaskID, error) {
		if waits, ok := fresh[task]; ok {
			return waits, nil
		}
		return s.deps.Store.LadoValidApprovalWaits(ctx, task)
	}
	for i, item := range items {
		self := preps[i].task.ID
		path, err := domain.LadoBundleWaitReaches(item.WaitsFor, map[domain.LadoTaskID]bool{self: true}, waitsOf)
		if err != nil {
			s.deps.Log.Error("LADO could not read the waits of approvals", "task", self, "err", err)
			return apierr.Internal(domain.LadoBundleLoadFailed, "Failed to read the waits of earlier approvals")
		}
		if path != nil {
			cycle := make([]string, 0, len(path)+1)
			cycle = append(cycle, string(self))
			for _, task := range path {
				cycle = append(cycle, string(task))
			}
			return withItem(apierr.Conflict(domain.LadoBundleWaitCycle,
				"These tasks would wait for each other through approvals given earlier. Release one of the waits and approve again.",
				map[string]any{"cycle": cycle}), item.RevisionID, self, "")
		}
	}
	return nil
}

// revisionTask is the task of a revision, "" when it cannot be read.
func (s *Service) revisionTask(ctx context.Context, id domain.LadoPlanRevisionID) domain.LadoTaskID {
	rev, ok, err := s.deps.Store.LadoPlanRevision(ctx, id)
	if err != nil || !ok {
		return ""
	}
	return rev.TaskID
}

// withItem adds the revision and the task an item error is about to its
// details. An error that is not an API error is left alone.
func withItem(err error, revision domain.LadoPlanRevisionID, task, fallback domain.LadoTaskID) error {
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) {
		return err
	}
	if task == "" {
		task = fallback
	}
	details := make(map[string]any, len(apiErr.Details)+2)
	for k, v := range apiErr.Details {
		details[k] = v
	}
	details["revisionId"] = string(revision)
	if task != "" {
		details["taskId"] = string(task)
	}
	return apierr.New(apiErr.Kind, apiErr.Code, apiErr.Message, details)
}

// derivedNonce is the proof nonce of the approval at index i of a bundle:
// the proof's own for the first and "<nonce>#<i>" for the others, as the
// store writes them (store.LadoDerivedPresenceNonce).
func derivedNonce(nonce string, i int) string {
	if i == 0 {
		return nonce
	}
	return fmt.Sprintf("%s#%d", nonce, i)
}

func nonNil(ids []domain.LadoTaskID) []domain.LadoTaskID {
	if ids == nil {
		return []domain.LadoTaskID{}
	}
	return slices.Clone(ids)
}

// PlanFacts is what an approval card shows of a pinned revision: its risk
// and how many parts it has. A pin that cannot be read gives neither.
func (s *Service) PlanFacts(ctx context.Context, revisionID domain.LadoPlanRevisionID) (domain.LadoPlanRisk, int, error) {
	rev, err := s.revision(ctx, revisionID)
	if err != nil {
		return "", 0, err
	}
	content, err := s.deps.Blobs.Get(rev.SHA256, domain.LadoPlanMaxBytes)
	if err != nil {
		s.deps.Log.Warn("LADO could not read a pinned plan", "revision", rev.ID, "err", err)
		return "", 0, nil
	}
	plan, _ := domain.ParseLadoPlan(content, domain.LadoPlanExpectations{Task: rev.TaskID})
	return plan.Risk, len(plan.Parts), nil
}

// Approvability returns a task with its rules as they are now, and nil when
// its latest revision may be approved now: the task is open, the revision
// valid, and approvable lets it. Otherwise the error says why not, as
// approving would.
func (s *Service) Approvability(ctx context.Context, id domain.LadoTaskID) (domain.LadoTask, error) {
	task, err := s.task(ctx, id)
	if err != nil {
		return domain.LadoTask{}, err
	}
	if _, err := s.openTask(ctx, id); err != nil {
		return task, err
	}
	task = s.withPolicy(ctx, task)
	switch {
	case task.Plan.Latest.ID == "":
		return task, apierr.Conflict("LADO_PLAN_NOT_FOUND", "This task has no plan to approve yet.", nil)
	case !task.Plan.Latest.Valid():
		return task, apierr.Conflict("LADO_PLAN_INVALID", "This plan has problems and cannot be approved. Ask for changes first.", nil)
	}
	return task, approvable(task)
}
