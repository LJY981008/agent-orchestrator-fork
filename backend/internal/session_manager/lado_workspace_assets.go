package sessionmanager

import (
	"os"
	"path/filepath"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// LADO #22: workspace asset copy policy and readable setup failures.

// ladoApplyWorkspaceAssets resolves the project's workspaceAssets setting
// (defaults included) into the adapter config and lists the registered
// folders that are not repositories as assets to copy.
//
// Upstream #8701 stopped copying these folders and skips needs_init rows;
// LADO keeps copying the ones a workspace already registered (#130 decision B),
// so a workspace's plain folders (for example .claude or docs) stay in every
// session workspace. A folder that has become a repository is left out.
func ladoApplyWorkspaceAssets(cfg *ports.WorkspaceProjectConfig, project domain.ProjectRecord, repos []domain.WorkspaceRepoRecord) {
	cfg.AssetExclude, cfg.KeepAbsoluteAssetLinks = project.Config.ResolvedWorkspaceAssets()
	cfg.Assets = make([]ports.WorkspaceProjectAssetConfig, 0)
	for _, repo := range repos {
		if repo.GitStatus != domain.GitStatusNeedsInit {
			continue
		}
		repoPath := filepath.Join(project.Path, filepath.FromSlash(repo.RelativePath))
		if _, err := os.Stat(filepath.Join(repoPath, ".git")); err == nil {
			continue
		}
		cfg.Assets = append(cfg.Assets, ports.WorkspaceProjectAssetConfig{
			RelativePath: repo.RelativePath,
			SourcePath:   repoPath,
		})
	}
}

// ladoWarnSkippedAssetLinks logs the asset links the adapter left out of the
// session workspace.
func (m *Manager) ladoWarnSkippedAssetLinks(id domain.SessionID, info ports.WorkspaceProjectInfo) {
	count := info.SkippedAssetLinkCount
	if count < len(info.SkippedAssetLinks) {
		count = len(info.SkippedAssetLinks)
	}
	if count == 0 || m.logger == nil {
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
