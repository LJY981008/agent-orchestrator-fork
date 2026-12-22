package gitworktree

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	aoprocess "github.com/aoagents/agent-orchestrator/backend/internal/process"
)

// LADO #22: workspace assets are copied with an exclude list and a link
// policy instead of failing the whole session start on the first link that
// points outside the workspace (a virtualenv's bin/python, for example).
//
// The copy itself only touches the file system. Before it, assets marked
// RequireIgnored (LADO #137: folders discovered because the root repository
// ignores them) are checked against the session root with one
// `git check-ignore` run; a folder the session branch does not ignore is not
// copied, so a worker's `git add -A` cannot commit it.

const ladoAssetCopyFix = "exclude it in Project settings → Scripts → Workspace folders, or remove it"

// ladoAssetCopy carries one CreateWorkspaceProject asset copy.
type ladoAssetCopy struct {
	sourceRoot      string
	destinationRoot string
	managedRoot     string
	// exclude holds domain.WorkspaceAssetExcluded patterns. The caller has
	// already resolved project defaults; nil excludes nothing.
	exclude []string
	// keepOutsideLinks recreates links whose target is absolute or outside
	// the workspace root, pointing where the source link points.
	keepOutsideLinks bool

	skipped      []string
	skippedCount int
}

// ladoCopyWorkspaceAssets copies assets from the canonical workspace root to
// a session workspace root and records in out the asset links it left out
// (relative to the workspace root, at most ports.MaxSkippedAssetLinks), their
// count, and the RequireIgnored asset folders it left out because the session
// root does not ignore them. Excluded assets are dropped before that check,
// so they are never reported as skipped folders. A failing check skips the
// RequireIgnored folders it was asked about; the session start goes on.
func (w *Workspace) ladoCopyWorkspaceAssets(ctx context.Context, sourceRoot, destinationRoot string, cfg ports.WorkspaceProjectConfig, out *ports.WorkspaceProjectInfo) error {
	c := &ladoAssetCopy{
		sourceRoot:       filepath.Clean(sourceRoot),
		destinationRoot:  filepath.Clean(destinationRoot),
		managedRoot:      w.managedRoot,
		exclude:          cfg.AssetExclude,
		keepOutsideLinks: cfg.KeepAbsoluteAssetLinks,
	}
	defer func() {
		out.SkippedAssetLinks, out.SkippedAssetLinkCount = c.skipped, c.skippedCount
	}()
	ignored := w.ladoSessionRootIgnores(ctx, c.destinationRoot, ladoRequireIgnoredAssets(cfg.Assets, c.exclude))
	for _, asset := range cfg.Assets {
		if asset.RequireIgnored {
			rel, err := cleanRelativePath(asset.RelativePath)
			if err == nil && !domain.WorkspaceAssetExcluded(rel, c.exclude) && !ignored[rel] {
				out.SkippedAssetFolders = append(out.SkippedAssetFolders, rel)
				continue
			}
		}
		if err := c.copyAsset(asset); err != nil {
			return &ports.WorkspaceSetupError{
				Summary: "could not copy workspace folder " + asset.RelativePath,
				Fix:     ladoAssetCopyFix,
				Err:     err,
			}
		}
	}
	return nil
}

// ladoRequireIgnoredAssets are the cleaned relative paths of the
// RequireIgnored assets the exclude list does not drop. An unsafe path is
// left to copyAsset, which fails on it.
func ladoRequireIgnoredAssets(assets []ports.WorkspaceProjectAssetConfig, exclude []string) []string {
	var rels []string
	for _, asset := range assets {
		if !asset.RequireIgnored {
			continue
		}
		rel, err := cleanRelativePath(asset.RelativePath)
		if err != nil || domain.WorkspaceAssetExcluded(rel, exclude) {
			continue
		}
		rels = append(rels, rel)
	}
	return rels
}

// ladoSessionRootIgnores asks the session root's repository, in one
// `git check-ignore` run, which of the folders rels it ignores. It runs no
// git for an empty list. A failing git ignores nothing, so every folder is
// skipped, and is logged.
func (w *Workspace) ladoSessionRootIgnores(ctx context.Context, root string, rels []string) map[string]bool {
	ignored := map[string]bool{}
	if len(rels) == 0 {
		return ignored
	}
	var stdin bytes.Buffer
	for _, rel := range rels {
		stdin.WriteString(rel)
		stdin.WriteString("/\x00")
	}
	cmd := aoprocess.CommandContext(ctx, w.binary, "-C", root, "check-ignore", "-z", "--stdin")
	cmd.Stdin = &stdin
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		// check-ignore exits 1 when none of the paths is ignored.
		return ignored
	}
	if err != nil {
		if w.logger != nil {
			w.logger.Warn("gitworktree: could not check which workspace asset folders the session root ignores",
				"root", root, "folders", rels, "error", err, "stderr", strings.TrimSpace(stderr.String()))
		}
		return ignored
	}
	for _, path := range strings.Split(string(output), "\x00") {
		if rel := strings.TrimRight(path, "/"); rel != "" {
			ignored[rel] = true
		}
	}
	return ignored
}

func (c *ladoAssetCopy) copyAsset(asset ports.WorkspaceProjectAssetConfig) error {
	rel, err := cleanRelativePath(asset.RelativePath)
	if err != nil || hasWorkspaceManagedComponent(rel) {
		return errors.Errorf("gitworktree: workspace asset %q: %w", asset.RelativePath, ErrUnsafePath)
	}
	if domain.WorkspaceAssetExcluded(rel, c.exclude) {
		return nil
	}
	source, err := physicalAbs(asset.SourcePath)
	if err != nil || !assetPathWithin(c.sourceRoot, source) {
		return errors.Errorf("gitworktree: workspace asset %q source: %w", asset.RelativePath, ErrUnsafePath)
	}
	destination := filepath.Join(c.destinationRoot, filepath.FromSlash(rel))
	if !assetPathWithin(c.destinationRoot, destination) {
		return errors.Errorf("gitworktree: workspace asset %q destination: %w", asset.RelativePath, ErrUnsafePath)
	}
	if err := c.copyTree(source, destination); err != nil {
		return errors.Errorf("gitworktree: copy workspace asset %q: %w", asset.RelativePath, err)
	}
	return nil
}

func (c *ladoAssetCopy) copyTree(source, destination string) error {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return c.copyLink(source, destination)
	}
	if info.IsDir() {
		if existing, err := os.Lstat(destination); err == nil {
			if !existing.IsDir() || existing.Mode()&os.ModeSymlink != 0 {
				return errors.Errorf("cannot overlay directory on non-directory %q", destination)
			}
		} else if errors.Is(err, os.ErrNotExist) {
			if err := os.Mkdir(destination, info.Mode().Perm()); err != nil {
				return err
			}
		} else {
			return err
		}
		entries, err := os.ReadDir(source)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.Name() == ".git" || entry.Name() == ".ao" {
				continue
			}
			childDestination := filepath.Join(destination, entry.Name())
			if domain.WorkspaceAssetExcluded(c.rel(childDestination), c.exclude) {
				continue
			}
			if err := c.copyTree(filepath.Join(source, entry.Name()), childDestination); err != nil {
				return err
			}
		}
		return nil
	}
	if !info.Mode().IsRegular() {
		return errors.Errorf("unsupported file type at %q", source)
	}
	return copyAssetFile(source, destination, info.Mode().Perm())
}

// copyLink recreates the link at source, or records it as skipped when the
// policy leaves it out. A skipped link is not a failure.
func (c *ladoAssetCopy) copyLink(source, destination string) error {
	target, err := os.Readlink(source)
	if err != nil {
		return err
	}
	linkTarget, ok := c.linkTarget(source, target)
	if !ok {
		c.skip(destination)
		return nil
	}
	if existing, err := os.Lstat(destination); err == nil {
		if existing.IsDir() {
			return errors.Errorf("cannot overlay symlink on directory %q", destination)
		}
		if err := os.Remove(destination); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Symlink(linkTarget, destination)
}

// linkTarget decides what the session copy of the link at source points to.
// A relative target that resolves, all the way, inside the workspace root is
// kept as the same string. Any other link is left out unless the policy keeps
// such links; a kept link points where the source link points, as an absolute
// path, because a relative string would resolve against the session path and
// reach another session's worktree or AO's data. A kept link whose final
// target passes through .git/.ao or lies in AO's managed root is still left
// out.
func (c *ladoAssetCopy) linkTarget(source, target string) (string, bool) {
	if !filepath.IsAbs(target) {
		resolved := filepath.Clean(filepath.Join(filepath.Dir(source), target))
		if assetPathWithin(c.sourceRoot, resolved) {
			if hasWorkspaceManagedComponent(relativeOrEmpty(c.sourceRoot, resolved)) {
				return "", false
			}
			if physical, err := filepath.EvalSymlinks(resolved); err == nil && assetPathWithin(c.sourceRoot, physical) {
				if hasWorkspaceManagedComponent(relativeOrEmpty(c.sourceRoot, physical)) {
					return "", false
				}
				return target, true
			}
		}
	}
	if !c.keepOutsideLinks {
		return "", false
	}
	absolute := filepath.Clean(target)
	if !filepath.IsAbs(absolute) {
		absolute = filepath.Clean(filepath.Join(filepath.Dir(source), target))
	}
	if !c.keptTargetAllowed(absolute) {
		return "", false
	}
	return absolute, true
}

func (c *ladoAssetCopy) keptTargetAllowed(target string) bool {
	candidates := []string{target}
	if physical, err := filepath.EvalSymlinks(target); err == nil {
		candidates = append(candidates, filepath.Clean(physical))
	}
	for _, candidate := range candidates {
		if hasWorkspaceManagedComponent(candidate) ||
			assetPathWithin(c.managedRoot, candidate) ||
			assetPathWithin(c.destinationRoot, candidate) {
			return false
		}
	}
	return true
}

func (c *ladoAssetCopy) skip(destination string) {
	c.skippedCount++
	if len(c.skipped) < ports.MaxSkippedAssetLinks {
		c.skipped = append(c.skipped, c.rel(destination))
	}
}

// rel is destination relative to the session workspace root, slash separated.
func (c *ladoAssetCopy) rel(destination string) string {
	return filepath.ToSlash(relativeOrEmpty(c.destinationRoot, destination))
}

func copyAssetFile(source, destination string, perm os.FileMode) error {
	if existing, err := os.Lstat(destination); err == nil {
		if !existing.Mode().IsRegular() {
			return errors.Errorf("cannot overlay file on non-regular path %q", destination)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if err := out.Chmod(perm); err != nil {
		_ = out.Close()
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func assetPathWithin(root, path string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func relativeOrEmpty(root, path string) string {
	rel, _ := filepath.Rel(root, path)
	return rel
}

func hasWorkspaceManagedComponent(path string) bool {
	for _, component := range strings.Split(filepath.ToSlash(path), "/") {
		if component == ".git" || component == ".ao" {
			return true
		}
	}
	return false
}
