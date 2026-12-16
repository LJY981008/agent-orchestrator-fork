package controllers

// LADO fork: repository harness split routes (issue #119). The approval and
// the revert read the raw body first, because the desktop app's
// confirmation signs its sha256 with the plan hash (setup.repo_split) or
// the split id (setup.repo_split_revert). A dry run never checks a proof.
// The routes are mounted without the setup service too, answering 501, so
// the API spec and the router stay alike.

import (
	"bytes"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apispec"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladosetup"
)

const (
	ladoSetupRepoSplitPreviewPath = "/api/v1/lado/projects/{projectId}/setup/repo-split"
	ladoSetupRepoSplitsPath       = "/api/v1/lado/projects/{projectId}/setup/repo-splits"
	ladoSetupRepoSplitPath        = "/api/v1/lado/setup/repo-splits/{splitId}"
	ladoSetupRepoSplitRevertPath  = "/api/v1/lado/setup/repo-splits/{splitId}/revert"
	ladoSetupRepoSplitDiscardPath = "/api/v1/lado/setup/repo-splits/{splitId}/discard"
)

// registerSetupSplit mounts the repository harness split routes.
func (c *LadoController) registerSetupSplit(r chi.Router) {
	r.Get("/lado/projects/{projectId}/setup/repo-split", c.previewSetupRepoSplit)
	r.Post("/lado/projects/{projectId}/setup/repo-splits", c.approveSetupRepoSplit)
	r.Get("/lado/setup/repo-splits/{splitId}", c.getSetupRepoSplit)
	r.Post("/lado/setup/repo-splits/{splitId}/revert", c.revertSetupRepoSplit)
	r.Post("/lado/setup/repo-splits/{splitId}/discard", c.discardSetupRepoSplit)
}

func ladoSetupRepoSplitID(r *http.Request) domain.LadoSetupRepoSplitID {
	return domain.LadoSetupRepoSplitID(chi.URLParam(r, "splitId"))
}

func (c *LadoController) previewSetupRepoSplit(w http.ResponseWriter, r *http.Request) {
	if c.Setup == nil {
		apispec.NotImplemented(w, r, "GET", ladoSetupRepoSplitPreviewPath)
		return
	}
	preview, err := c.Setup.RepoSplitPreview(r.Context(), domain.ProjectID(chi.URLParam(r, "projectId")))
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	resp := LadoSetupRepoSplitPreviewResponse{
		ProjectID: string(preview.ProjectID), BaseRef: preview.BaseRef, BaseCommit: preview.BaseCommit, HeadDiffers: preview.HeadDiffers,
		OS: preview.OS, OSVerified: preview.OSVerified, LadoMode: preview.LadoMode, RepositoryConnected: preview.RepositoryConnected,
		Entries: make([]LadoSetupRepoSplitEntryResponse, 0, len(preview.Entries)),
		Splits:  make([]LadoSetupRepoSplitResponse, 0, len(preview.Splits)),
	}
	for _, e := range preview.Entries {
		resp.Entries = append(resp.Entries, LadoSetupRepoSplitEntryResponse{
			Tool: string(e.Tool), Kind: string(e.Kind), Name: e.Name, RepoPath: e.RepoPath, Key: e.Key, SHA256: e.SHA256, Size: e.Size,
			Target: string(e.Target), ConnectorKey: e.ConnectorKey, Proposal: string(e.Proposal), Reason: string(e.Reason),
			Movable: e.Movable, Warnings: ladoStrings(e.Warnings),
		})
	}
	for _, sp := range preview.Splits {
		resp.Splits = append(resp.Splits, ladoSetupRepoSplitResponse(sp))
	}
	envelope.WriteJSON(w, http.StatusOK, resp)
}

func (c *LadoController) approveSetupRepoSplit(w http.ResponseWriter, r *http.Request) {
	if c.Setup == nil {
		apispec.NotImplemented(w, r, "POST", ladoSetupRepoSplitsPath)
		return
	}
	// The approval needs a presence proof over these exact bytes.
	body, ok := readLadoPresenceBody(w, r, maxLadoSetupAdoptionBody)
	if !ok {
		return
	}
	var req SplitLadoSetupRepoRequest
	if !decodeLadoBytes(w, r, body, &req) {
		return
	}
	in := ladosetup.RepoSplitRequest{
		ProjectID:  domain.ProjectID(chi.URLParam(r, "projectId")),
		DryRun:     req.DryRun,
		PlanSHA256: req.PlanSHA256,
		Entries:    make([]ladosetup.RepoSplitChoice, 0, len(req.Entries)),
	}
	for _, e := range req.Entries {
		in.Entries = append(in.Entries, ladosetup.RepoSplitChoice{
			Tool:              domain.LadoSetupTool(e.Tool),
			Kind:              domain.LadoSetupKind(e.Kind),
			Name:              e.Name,
			Action:            domain.LadoSetupRepoSplitAction(e.Action),
			InstructionTarget: domain.LadoSetupInstructionTarget(e.InstructionTarget),
		})
	}
	// A preview needs no confirmation, so it never checks one.
	if !req.DryRun {
		in.Presence = c.presenceCheck(r, body)
	}
	result, err := c.Setup.ApproveRepoSplit(r.Context(), in)
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoSetupRepoSplitApproveResponse(result))
}

func (c *LadoController) getSetupRepoSplit(w http.ResponseWriter, r *http.Request) {
	if c.Setup == nil {
		apispec.NotImplemented(w, r, "GET", ladoSetupRepoSplitPath)
		return
	}
	view, err := c.Setup.RepoSplit(r.Context(), ladoSetupRepoSplitID(r))
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoSetupRepoSplitResponse(view))
}

func (c *LadoController) revertSetupRepoSplit(w http.ResponseWriter, r *http.Request) {
	if c.Setup == nil {
		apispec.NotImplemented(w, r, "POST", ladoSetupRepoSplitRevertPath)
		return
	}
	// The revert needs a presence proof over these exact bytes: none, or an
	// object without dryRun.
	body, ok := readLadoPresenceBody(w, r, maxLadoPresenceBody)
	if !ok {
		return
	}
	var req RevertLadoSetupRepoSplitRequest
	if len(bytes.TrimSpace(body)) > 0 && !decodeLadoBytes(w, r, body, &req) {
		return
	}
	in := ladosetup.RevertRequest{SplitID: ladoSetupRepoSplitID(r), DryRun: req.DryRun}
	if !req.DryRun {
		in.Presence = c.presenceCheck(r, body)
	}
	result, err := c.Setup.RevertRepoSplit(r.Context(), in)
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	resp := LadoSetupRepoSplitRevertResponse{
		SplitID:      string(in.SplitID),
		Entries:      []LadoSetupRepoSplitRevertEntryResponse{},
		Applied:      result.Applied,
		TaskWarnings: ladoStrings(result.Warnings),
	}
	if p := result.Preview; p != nil {
		resp.SplitID, resp.ChangedCount = string(p.SplitID), p.ChangedCount
		for _, e := range p.Entries {
			resp.Entries = append(resp.Entries, LadoSetupRepoSplitRevertEntryResponse{
				Target: string(e.Target), Name: e.Name, RepoPath: e.RepoPath, Key: e.Key,
				OriginalSHA256: e.OriginalSHA256, CurrentSHA256: e.CurrentSHA256, Version: e.Version,
				Changed: e.Changed, SecretSuspected: e.SecretSuspected,
			})
		}
	}
	if result.Split != nil {
		split := ladoSetupRepoSplitResponse(*result.Split)
		resp.Split = &split
	}
	envelope.WriteJSON(w, http.StatusOK, resp)
}

func (c *LadoController) discardSetupRepoSplit(w http.ResponseWriter, r *http.Request) {
	if c.Setup == nil {
		apispec.NotImplemented(w, r, "POST", ladoSetupRepoSplitDiscardPath)
		return
	}
	view, err := c.Setup.DiscardRepoSplit(r.Context(), ladoSetupRepoSplitID(r))
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, LadoSetupRepoSplitDiscardResponse{Split: ladoSetupRepoSplitResponse(view)})
}

func ladoSetupRepoSplitApproveResponse(res ladosetup.RepoSplitResult) LadoSetupRepoSplitApproveResponse {
	resp := LadoSetupRepoSplitApproveResponse{
		Instructions: []LadoSetupRepoSplitInstructionResponse{},
		Connectors:   []LadoSetupRepoSplitConnectorResponse{},
		DeletePaths:  []string{},
		EditKeys:     []LadoSetupRepoSplitKeyEditResponse{},
		Warnings:     []LadoSetupRepoSplitWarningResponse{},
		Conflicts:    []LadoSetupRepoSplitConflictResponse{},
		Applied:      res.Applied,
		TaskWarnings: ladoStrings(res.Warnings),
	}
	if p := res.Preview; p != nil {
		resp.PlanSHA256, resp.OS, resp.OSVerified = p.PlanSHA256, p.OS, p.OSVerified
		resp.LadoMode, resp.RepositoryConnected = p.LadoMode, p.RepositoryConnected
		resp.Items, resp.Kept, resp.Pending = p.Items, p.Kept, p.Pending
		resp.DeletePaths = ladoStrings(p.DeletePaths)
		for _, m := range p.Instructions {
			resp.Instructions = append(resp.Instructions, LadoSetupRepoSplitInstructionResponse{RepoPath: m.RepoPath, InstructionTarget: string(m.InstructionTarget)})
		}
		for _, m := range p.Connectors {
			resp.Connectors = append(resp.Connectors, LadoSetupRepoSplitConnectorResponse{Name: m.Name, Key: m.Key})
		}
		for _, k := range p.EditKeys {
			resp.EditKeys = append(resp.EditKeys, LadoSetupRepoSplitKeyEditResponse{Path: k.Path, Key: k.Key})
		}
		for _, wn := range p.Warnings {
			resp.Warnings = append(resp.Warnings, LadoSetupRepoSplitWarningResponse{RepoPath: wn.RepoPath, Key: wn.Key, Code: string(wn.Code)})
		}
		for _, cf := range p.Conflicts {
			details := cf.Details
			if details == nil {
				details = map[string]any{}
			}
			resp.Conflicts = append(resp.Conflicts, LadoSetupRepoSplitConflictResponse{Code: cf.Code, Details: details})
		}
	}
	if res.Split != nil {
		split := ladoSetupRepoSplitResponse(*res.Split)
		resp.Split = &split
		resp.PlanSHA256, resp.OS = split.PlanSHA256, split.OS
	}
	return resp
}

func ladoSetupRepoSplitResponse(v ladosetup.RepoSplitView) LadoSetupRepoSplitResponse {
	resp := LadoSetupRepoSplitResponse{
		ID: string(v.ID), ProjectID: string(v.ProjectID), State: string(v.State), AbandonReason: string(v.AbandonReason),
		BaseRef: v.BaseRef, BaseCommit: v.BaseCommit, PlanSHA256: v.PlanSHA256, OS: v.OS, Actor: v.Actor,
		CreatedAt:         v.CreatedAt,
		ActivatedAt:       ladoOptionalTime(v.ActivatedAt),
		RevertRequestedAt: ladoOptionalTime(v.RevertRequestedAt),
		EndedAt:           ladoOptionalTime(v.EndedAt),
		TaskID:            string(v.TaskID), TaskState: string(v.TaskState), IssueURL: v.IssueURL,
		RevertTaskID: string(v.RevertTaskID), RevertTaskState: string(v.RevertTaskState), RevertIssueURL: v.RevertIssueURL,
		Error: v.Error, InstructionsMissing: v.InstructionsMissing,
		Entries:     make([]LadoSetupRepoSplitViewEntryResponse, 0, len(v.Entries)),
		StillInRepo: ladoStrings(v.StillInRepo),
	}
	for _, e := range v.Entries {
		resp.Entries = append(resp.Entries, LadoSetupRepoSplitViewEntryResponse{
			Position: e.Position, Target: string(e.Target), EntryState: string(e.State), SkipReason: string(e.SkipReason),
			Tool: string(e.Tool), Kind: string(e.Kind), Name: e.Name, RepoPath: e.RepoPath, Key: e.Key,
			SHA256: e.OriginalSHA256, ContentSHA256: e.ContentSHA256, Size: e.Size,
			InstructionTarget: string(e.InstructionTarget), ConnectorKey: e.ConnectorKey,
			ItemID: string(e.ItemID), ConnectorID: e.ConnectorID, Content: e.Content, Truncated: e.Truncated,
		})
	}
	return resp
}
