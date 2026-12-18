package ladosetup

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// claudeHomeLocalSettings is the base's settings.local.json, which a lean
// home holds a stripped copy of instead of a link.
const claudeHomeLocalSettings = "settings.local.json"

// claudeSyncedSkills is the folder under skills/ where Claude Code keeps the
// skills it syncs from the account. A lean home links the base's.
const claudeSyncedSkills = "synced"

// leanOwn are base entries a lean home does not link: those of homeOwn, the
// base's top-level Markdown (CLAUDE.md and the like), its rules/, its
// settings.local.json, which the home writes, and the item folders, which
// hold the managed items only.
func leanOwn(name string) bool {
	if homeOwn(name) || isMarkdown(name) || name == "rules" || name == claudeHomeLocalSettings {
		return true
	}
	for _, folder := range claudeItemDirs {
		if folder.name == name {
			return true
		}
	}
	return false
}

// leanHomePlan is what a LADO worker's home holds besides the servers of its
// .claude.json (issue #187): the developer's own Claude folder reaches the
// worker only through what LADO manages. Its item folders hold the managed
// items only, and a kind without managed items has no folder; the base's
// top-level Markdown and rules/ are left out; the state entries and the
// rest of the base are linked as homePlan links them, so resume, usage and
// the login keep working; settings.json is the base's without the keys that
// load plugins, hooks or an output style, with the managed settings and auto
// memory off, even without a base file; and settings.local.json, when the
// base has one, is a stripped copy of its own.
func (s *Service) leanHomePlan(ctx context.Context, base homeBase, items []domain.LadoSetupItemWithVersion, createMissing bool) (map[string]*homeNode, error) {
	plan := map[string]*homeNode{}
	for _, iv := range items {
		for _, folder := range claudeItemDirs {
			if folder.kind == iv.Item.Kind && plan[folder.name] == nil {
				plan[folder.name] = &homeNode{dir: map[string]*homeNode{}}
			}
		}
	}
	missing := append(slices.Clone(claudeStateDirs), claudeStateFile)
	for _, name := range missing {
		target := filepath.Join(base.dir, name)
		err := ensureBaseEntry(target, name == claudeStateFile, createMissing)
		switch {
		case errors.Is(err, fs.ErrNotExist) && !createMissing:
			continue
		case err != nil:
			return nil, atStage(homeStageBase, err)
		}
		plan[name] = &homeNode{link: target}
	}
	entries, err := readDirIfAny(base.dir)
	if err != nil {
		return nil, atStage(homeStageBase, err)
	}
	for _, d := range entries {
		if _, ok := plan[d.Name()]; !ok && !leanOwn(d.Name()) {
			plan[d.Name()] = &homeNode{link: filepath.Join(base.dir, d.Name())}
		}
	}
	var settings []domain.LadoSetupItemWithVersion
	for _, iv := range items {
		switch iv.Item.Kind {
		case domain.LadoSetupKindSetting:
			settings = append(settings, iv)
			continue
		case domain.LadoSetupKindMCPServer:
			continue
		}
		folder, at, err := itemPlace(plan, iv.Item)
		if err != nil {
			return nil, atStage(homeStageContent, err)
		}
		node, err := s.itemNode(ctx, iv)
		if err != nil {
			return nil, atStage(homeStageContent, err)
		}
		put(folder, at, node)
	}
	if err := leanSyncedSkills(plan, base.dir); err != nil {
		return nil, atStage(homeStageBase, err)
	}
	data, err := s.leanSettings(base, settings)
	if err != nil {
		return nil, atStage(homeStageSettings, err)
	}
	plan[claudeSettings] = &homeNode{file: &homeFile{data: data, mode: privateFile}, lado: true}
	local, err := s.leanLocalSettings(base)
	if err != nil {
		return nil, atStage(homeStageSettings, err)
	}
	if local != nil {
		plan[claudeHomeLocalSettings] = &homeNode{file: &homeFile{data: local, mode: privateFile}, lado: true}
	}
	return plan, nil
}

// leanSyncedSkills links the base's skills/synced into a lean home's
// skills folder, which it makes when no managed skill did. Without it Claude
// Code downloads the account's synced skills again into the home, and the
// cleanup's rescue would then move that copy back beside the base's, file by
// file. The synced skills reach the worker either way: they are the account's,
// not the base folder's (HARNESS §9.4, remaining shares). A base without the
// folder gets none, and a managed skill of that name keeps its place.
func leanSyncedSkills(plan map[string]*homeNode, baseDir string) error {
	target := filepath.Join(baseDir, "skills", claudeSyncedSkills)
	if _, err := os.Lstat(target); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	folder := plan["skills"]
	if folder == nil {
		folder = &homeNode{dir: map[string]*homeNode{}}
		plan["skills"] = folder
	}
	if _, ok := folder.dir[claudeSyncedSkills]; !ok {
		folder.dir[claudeSyncedSkills] = &homeNode{link: target}
	}
	return nil
}

// leanSettings is a lean home's settings.json: the base's file without
// domain.LadoWorkerHomeDroppedSettingKeys, with the managed settings set as
// homeSettings sets them and auto memory off. A base without the file, or
// with one that is no JSON object, gives the managed settings only.
func (s *Service) leanSettings(base homeBase, settings []domain.LadoSetupItemWithVersion) ([]byte, error) {
	data, err := readRegular(filepath.Join(base.dir, claudeSettings))
	if errors.Is(err, fs.ErrNotExist) {
		data, err = nil, nil
	}
	if err != nil {
		return nil, err
	}
	if data, err = stripWorkerSettings(data); err != nil {
		s.deps.Log.Warn("LADO gives a LADO worker's Claude Code home the managed settings only: the base settings.json is not a JSON object", "err", err)
		data = nil
	}
	if data, err = s.withManagedSettings(data, settings); err != nil {
		return nil, err
	}
	return jsonWith(data, domain.LadoWorkerAutoMemorySetting, []byte("false"))
}

// leanLocalSettings is a lean home's settings.local.json: the base's file
// stripped as leanSettings strips settings.json, with auto memory off. nil
// means the home has none: the base has no such file, or one that is no
// JSON object, which the home then leaves out.
func (s *Service) leanLocalSettings(base homeBase) ([]byte, error) {
	data, err := readRegular(filepath.Join(base.dir, claudeHomeLocalSettings))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if data, err = stripWorkerSettings(data); err != nil {
		s.deps.Log.Warn("LADO leaves the base settings.local.json out of a LADO worker's Claude Code home: it is not a JSON object", "err", err)
		return nil, nil
	}
	return jsonWith(data, domain.LadoWorkerAutoMemorySetting, []byte("false"))
}

// stripWorkerSettings is settings data without the keys a LADO worker does
// not get. Empty data stays empty; data that is no JSON object is an error.
func stripWorkerSettings(data []byte) ([]byte, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}
	if !isJSONObject(data) {
		return nil, errors.New("not a JSON object")
	}
	return jsonWithout(data, domain.LadoWorkerHomeDroppedSettingKeys...)
}

// readDirIfAny lists a folder; a missing one has no entries.
func readDirIfAny(dir string) ([]fs.DirEntry, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return entries, err
}
