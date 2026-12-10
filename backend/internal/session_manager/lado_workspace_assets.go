package sessionmanager

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoworkspaceassets"
)

// LADO #22: workspace asset copy policy and readable setup failures.

// ladoApplyWorkspaceAssets resolves the project's workspaceAssets setting
// (defaults included) into the adapter config and lists the folders copied
// into the session workspace (LADO #22, #137).
//
// Upstream #8701 stopped copying non-repository folders and no longer
// registers them. LADO keeps the copy (#130 decision B): a workspace that
// registered plain folders (needs_init rows without a .git) copies those rows
// as before, and a workspace without such rows copies the top-level
// non-repository folders its root repository ignores, which the adapter
// checks against the session root too (RequireIgnored). ladoworkspaceassets
// decides the list, the same one the settings API shows.
//
// A discovery failure never blocks the session start: it is logged and the
// folders found so far are used.
func (m *Manager) ladoApplyWorkspaceAssets(ctx context.Context, cfg *ports.WorkspaceProjectConfig, project domain.ProjectRecord, repos []domain.WorkspaceRepoRecord) {
	cfg.AssetExclude, cfg.KeepAbsoluteAssetLinks = project.Config.ResolvedWorkspaceAssets()
	folders, err := ladoworkspaceassets.Folders(ctx, ladoworkspaceassets.FolderInput{
		Root:     project.Path,
		Repos:    repos,
		Exclude:  cfg.AssetExclude,
		Symlinks: project.Config.Symlinks,
	})
	if err != nil && m.logger != nil {
		m.logger.Warn("spawn: could not find all workspace asset folders",
			"projectID", project.ID, "sessionID", cfg.SessionID, "error", err)
	}
	cfg.Assets = make([]ports.WorkspaceProjectAssetConfig, 0, len(folders))
	for _, folder := range folders {
		cfg.Assets = append(cfg.Assets, ports.WorkspaceProjectAssetConfig{
			RelativePath:   folder.RelativePath,
			SourcePath:     folder.SourcePath,
			RequireIgnored: folder.RequireIgnored,
		})
	}
}

// ladoWarnSkippedAssetLinks logs the asset links and the asset folders the
// adapter left out of the session workspace.
func (m *Manager) ladoWarnSkippedAssetLinks(id domain.SessionID, info ports.WorkspaceProjectInfo) {
	if m.logger == nil {
		return
	}
	if len(info.SkippedAssetFolders) > 0 {
		m.logger.Warn("spawn: skipped workspace asset folders the session branch does not ignore",
			"sessionID", id, "folders", info.SkippedAssetFolders)
	}
	count := info.SkippedAssetLinkCount
	if count < len(info.SkippedAssetLinks) {
		count = len(info.SkippedAssetLinks)
	}
	if count == 0 {
		return
	}
	m.logger.Warn("spawn: skipped workspace asset links",
		"sessionID", id, "links", info.SkippedAssetLinks, "count", count)
}

// ladoProvisionError is the reason a failed asynchronous start records: the
// short setup summary when the workspace adapter gave one, otherwise the
// full error text.
func ladoProvisionError(cause error) string {
	if summary, ok := ports.WorkspaceSetupSummary(cause); ok {
		return summary
	}
	return cause.Error()
}
