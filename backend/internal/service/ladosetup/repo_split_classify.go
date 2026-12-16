package ladosetup

// LADO fork: the classification of a repository harness split (issue #119,
// plan decision 9). It reads what a project's repository holds at the base
// commit and, entry by entry (a root instruction file, an agent, a command, a
// skill folder, a top-level key of .claude/settings.json, a server of
// .mcp.json), says where the entry would move, proposes to move, keep or
// leave it to the developer, and says why, or why it cannot move at all. The
// rules read paths, key names and a few marks in the content; whatever they
// cannot tell is left to the developer. Classification is a pure function of
// its input: the service reads the repository and checks connectors.

import (
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// Repository paths the split reads.
const (
	splitClaudeSettings = ".claude/settings.json"
	splitMCPJSON        = ".mcp.json"
	splitSkillsDir      = ".claude/skills/"
	splitAgentsDir      = ".claude/agents/"
	splitCommandsDir    = ".claude/commands/"
	splitCodexDir       = ".codex/"
	splitCodexSkillsDir = ".agents/skills/"
)

// Git modes of a tree entry.
const (
	gitModeExec    = "100755"
	gitModeSymlink = "120000"
)

// repoFile is one tracked file at the base commit. Data is nil when it was
// not read: a link, or a file larger than LADO reads.
type repoFile struct {
	Path string
	Mode string
	Data []byte
	// TooLarge marks a file LADO did not read for its size.
	TooLarge bool
}

// splitInput is what a classification reads.
type splitInput struct {
	// Files are the tracked setup files at the base commit (splitFilePath).
	Files []repoFile
	// TopDirs are the repository's tracked top-level folders.
	TopDirs []string
	// RulesFiles are the files the project's agentRulesFile and
	// orchestratorRulesFile name, clean and relative with slashes.
	RulesFiles []string
	// Managed holds the tool, kind and name (splitItemKey) of every live item
	// of the project.
	Managed map[string]bool
	// Connector checks an .mcp.json server: the connector key it would get,
	// and the reason it cannot move, empty when it can.
	Connector func(name string, definition json.RawMessage) (string, domain.LadoSetupRepoSplitReason)
}

// RepoSplitEntry is one entry of a repository's harness, as the split
// preview shows it.
type RepoSplitEntry struct {
	Tool domain.LadoSetupTool
	Kind domain.LadoSetupKind
	// Name is the item's name for an item target (the settings key, the skill
	// folder, the path under agents/ or commands/), the repository path of an
	// instruction file and of a .codex or .agents entry, and the server's name.
	Name     string
	RepoPath string
	// Key is the settings key or server name in RepoPath, empty for a whole
	// file or folder.
	Key string
	// SHA256 is the entry as the repository holds it
	// (domain.LadoSetupRepoSplitEntry.OriginalSHA256), Size its content's size.
	SHA256 string
	Size   int64
	Target domain.LadoSetupRepoSplitTarget
	// ConnectorKey is the connector key a server would get.
	ConnectorKey string
	Proposal     domain.LadoSetupRepoSplitProposal
	Reason       domain.LadoSetupRepoSplitReason
	// Movable is false when the entry cannot move; Reason says why.
	Movable  bool
	Warnings []domain.LadoSetupRepoSplitWarning

	content splitContent
}

// splitContent is what a moved entry stores: its blobs, and the version or
// block or server they describe.
type splitContent struct {
	kind domain.LadoSetupContentKind
	sum  string
	size int64
	exec bool
	// blobs are every blob the content needs: a file's bytes, a folder's
	// files and manifest, a JSON value.
	blobs [][]byte
}

func splitItemKey(tool domain.LadoSetupTool, kind domain.LadoSetupKind, name string) string {
	return string(tool) + "\x00" + string(kind) + "\x00" + name
}

// splitFilePath reports whether the split reads a tracked file: a root or
// nested CLAUDE.md or AGENTS.md, .claude/settings.json, .mcp.json, and what
// is under .claude/skills, agents and commands, .codex and .agents/skills.
// Personal files (CLAUDE.local.md, .claude/settings.local.json) are outside
// the split.
func splitFilePath(p string) bool {
	switch {
	case p == splitClaudeSettings || p == splitMCPJSON:
		return true
	case path.Base(p) == "CLAUDE.md" || path.Base(p) == "AGENTS.md":
		return true
	}
	for _, dir := range []string{splitSkillsDir, splitAgentsDir, splitCommandsDir, splitCodexDir, splitCodexSkillsDir} {
		if strings.HasPrefix(p, dir) {
			return true
		}
	}
	return false
}

// classifyRepoSplit lists the entries of the repository's harness, in
// repository path and key order.
func classifyRepoSplit(in splitInput) []RepoSplitEntry {
	c := classifier{in: in}
	skills := map[string][]repoFile{}
	codexSkills := map[string][]repoFile{}
	for _, f := range in.Files {
		switch {
		case f.Path == splitClaudeSettings:
			c.settings(f)
		case f.Path == splitMCPJSON:
			c.servers(f)
		case path.Base(f.Path) == "CLAUDE.md" || path.Base(f.Path) == "AGENTS.md":
			c.instructions(f)
		case strings.HasPrefix(f.Path, splitSkillsDir):
			name, _, _ := strings.Cut(strings.TrimPrefix(f.Path, splitSkillsDir), "/")
			skills[name] = append(skills[name], f)
		case strings.HasPrefix(f.Path, splitAgentsDir):
			c.markdownItem(f, domain.LadoSetupKindAgent, splitAgentsDir)
		case strings.HasPrefix(f.Path, splitCommandsDir):
			c.markdownItem(f, domain.LadoSetupKindCommand, splitCommandsDir)
		case strings.HasPrefix(f.Path, splitCodexSkillsDir):
			name, _, _ := strings.Cut(strings.TrimPrefix(f.Path, splitCodexSkillsDir), "/")
			codexSkills[name] = append(codexSkills[name], f)
		case strings.HasPrefix(f.Path, splitCodexDir):
			c.noTUI(domain.LadoSetupKindSetting, f.Path, []repoFile{f})
		}
	}
	for _, name := range sortedKeys(skills) {
		c.skill(name, skills[name])
	}
	for _, name := range sortedKeys(codexSkills) {
		c.noTUI(domain.LadoSetupKindSkill, splitCodexSkillsDir+name, codexSkills[name])
	}
	slices.SortFunc(c.out, func(a, b RepoSplitEntry) int {
		if n := strings.Compare(a.RepoPath, b.RepoPath); n != 0 {
			return n
		}
		return strings.Compare(a.Key, b.Key)
	})
	return c.out
}

type classifier struct {
	in  splitInput
	out []RepoSplitEntry
}

// add finishes an entry: a blocking reason makes it not movable, and an
// entry a live project item holds already cannot move again.
func (c *classifier) add(e RepoSplitEntry) {
	if e.Target == domain.LadoSetupRepoSplitTargetItem && c.in.Managed[splitItemKey(e.Tool, e.Kind, e.Name)] && !e.Reason.BlocksMove() {
		e.Proposal, e.Reason = domain.LadoSetupRepoSplitKeep, domain.LadoSetupRepoSplitReasonAlreadyManaged
	}
	e.Movable = !e.Reason.BlocksMove() && e.Reason != domain.LadoSetupRepoSplitReasonNoTUIPath
	if !e.Movable && e.Proposal == domain.LadoSetupRepoSplitMove {
		e.Proposal = domain.LadoSetupRepoSplitKeep
	}
	if e.Target == domain.LadoSetupRepoSplitTargetConnector && e.ConnectorKey == "" {
		// A plan entry of a connector names a key; a server the import
		// cannot read keeps its name.
		e.ConnectorKey = e.Name
	}
	if e.SHA256 == "" {
		// An entry LADO could not read still hashes into the plan, by
		// where it is: it cannot move, so its content is never stored.
		e.SHA256 = sha256Hex([]byte("unread\x00" + e.RepoPath + "\x00" + e.Key))
	}
	c.out = append(c.out, e)
}

// fileContent is the content of one file.
func fileContent(f repoFile) splitContent {
	return splitContent{
		kind: domain.LadoSetupContentFile, sum: sha256Hex(f.Data), size: int64(len(f.Data)),
		exec: f.Mode == gitModeExec, blobs: [][]byte{f.Data},
	}
}

// unreadableFile reports a file the split cannot move as it is: a link or a
// file LADO did not read.
func unreadableFile(f repoFile) (domain.LadoSetupRepoSplitReason, bool) {
	switch {
	case f.Mode == gitModeSymlink:
		return domain.LadoSetupRepoSplitReasonSymlink, true
	case f.Data == nil || f.TooLarge:
		return domain.LadoSetupRepoSplitReasonUnreadable, true
	}
	return "", false
}

// instructions classifies a CLAUDE.md or AGENTS.md: a root file is left to
// the developer, a nested one is kept, and the file AO reads as the
// project's rules cannot move.
func (c *classifier) instructions(f repoFile) {
	tool := domain.LadoSetupToolClaudeCode
	if path.Base(f.Path) == "AGENTS.md" {
		tool = domain.LadoSetupToolCodex
	}
	e := RepoSplitEntry{
		Tool: tool, Kind: domain.LadoSetupKindInstructions, Name: f.Path, RepoPath: f.Path,
		Target: domain.LadoSetupRepoSplitTargetInstructions,
	}
	if reason, bad := unreadableFile(f); bad {
		e.Proposal, e.Reason = domain.LadoSetupRepoSplitKeep, reason
		c.add(e)
		return
	}
	e.content = fileContent(f)
	e.SHA256, e.Size = e.content.sum, e.content.size
	switch {
	case slices.Contains(c.in.RulesFiles, f.Path):
		e.Proposal, e.Reason = domain.LadoSetupRepoSplitKeep, domain.LadoSetupRepoSplitReasonAORulesFile
	case strings.Contains(f.Path, "/"):
		e.Proposal, e.Reason = domain.LadoSetupRepoSplitKeep, domain.LadoSetupRepoSplitReasonNestedInstructions
	default:
		e.Proposal, e.Reason = domain.LadoSetupRepoSplitDecide, domain.LadoSetupRepoSplitReasonRootInstructions
		e.Warnings = []domain.LadoSetupRepoSplitWarning{domain.LadoSetupRepoSplitWarnInstructionsAllHarnesses}
	}
	if textHasLiteralSecret(string(f.Data)) {
		e.Warnings = append(e.Warnings, domain.LadoSetupRepoSplitWarnCredentials)
	}
	c.add(e)
}

// markdownItem classifies an agent or a command file.
func (c *classifier) markdownItem(f repoFile, kind domain.LadoSetupKind, dir string) {
	name := strings.TrimPrefix(f.Path, dir)
	e := RepoSplitEntry{
		Tool: domain.LadoSetupToolClaudeCode, Kind: kind, Name: name, RepoPath: f.Path,
		Target: domain.LadoSetupRepoSplitTargetItem,
	}
	reason, bad := unreadableFile(f)
	if !bad && (!isMarkdown(name) || !validItemName(name, true)) {
		reason, bad = domain.LadoSetupRepoSplitReasonUnreadable, true
	}
	if bad {
		e.Proposal, e.Reason = domain.LadoSetupRepoSplitKeep, reason
		c.add(e)
		return
	}
	e.content = fileContent(f)
	e.SHA256, e.Size = e.content.sum, e.content.size
	text := string(f.Data)
	stem := strings.TrimSuffix(path.Base(name), path.Ext(name))
	switch {
	case textUsesProjectDir(text) || commandTextRepoRelative(text, c.in.TopDirs):
		e.Proposal, e.Reason = domain.LadoSetupRepoSplitKeep, domain.LadoSetupRepoSplitReasonRepoRelativePath
	case c.pointsAtRepo(text):
		e.Proposal, e.Reason = domain.LadoSetupRepoSplitKeep, domain.LadoSetupRepoSplitReasonRepoKnowledge
	case kind == domain.LadoSetupKindAgent && allWordsIn(stem, roleAgentWords):
		e.Proposal, e.Reason = domain.LadoSetupRepoSplitMove, domain.LadoSetupRepoSplitReasonRoleAgent
	case kind == domain.LadoSetupKindCommand && allWordsIn(stem, harnessSkillWords):
		e.Proposal, e.Reason = domain.LadoSetupRepoSplitMove, domain.LadoSetupRepoSplitReasonHarnessSkill
	default:
		e.Proposal, e.Reason = domain.LadoSetupRepoSplitDecide, domain.LadoSetupRepoSplitReasonUnknownName
	}
	if textHasLiteralSecret(text) {
		e.Warnings = append(e.Warnings, domain.LadoSetupRepoSplitWarnCredentials)
	}
	c.add(e)
}

// skill classifies a skill folder of .claude/skills as one entry, stored as
// a tree.
func (c *classifier) skill(name string, files []repoFile) {
	e := RepoSplitEntry{
		Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindSkill, Name: name, RepoPath: splitSkillsDir + name,
		Target: domain.LadoSetupRepoSplitTargetItem,
	}
	content, text, reason := treeContent(e.RepoPath, files)
	if reason == "" && !validItemName(name, false) {
		reason = domain.LadoSetupRepoSplitReasonUnreadable
	}
	if reason != "" {
		e.Proposal, e.Reason = domain.LadoSetupRepoSplitKeep, reason
		c.add(e)
		return
	}
	e.content = content
	e.SHA256, e.Size = content.sum, content.size
	switch {
	case textUsesProjectDir(text):
		e.Proposal, e.Reason = domain.LadoSetupRepoSplitKeep, domain.LadoSetupRepoSplitReasonRepoRelativePath
	case c.pointsAtRepo(text):
		e.Proposal, e.Reason = domain.LadoSetupRepoSplitKeep, domain.LadoSetupRepoSplitReasonRepoKnowledge
	case allWordsIn(name, harnessSkillWords):
		e.Proposal, e.Reason = domain.LadoSetupRepoSplitMove, domain.LadoSetupRepoSplitReasonHarnessSkill
	default:
		e.Proposal, e.Reason = domain.LadoSetupRepoSplitDecide, domain.LadoSetupRepoSplitReasonUnknownName
	}
	if textHasLiteralSecret(text) {
		e.Warnings = append(e.Warnings, domain.LadoSetupRepoSplitWarnCredentials)
	}
	c.add(e)
}

// treeContent stores a folder's files as a tree, and returns the text of its
// Markdown files, which the rules read. A link or a file LADO did not read
// in it is the folder's reason.
func treeContent(dir string, files []repoFile) (splitContent, string, domain.LadoSetupRepoSplitReason) {
	var tree domain.LadoSetupTree
	var blobs [][]byte
	var text strings.Builder
	for _, f := range files {
		if reason, bad := unreadableFile(f); bad {
			return splitContent{}, "", reason
		}
		mode := domain.LadoSetupModeFile
		if f.Mode == gitModeExec {
			mode = domain.LadoSetupModeExec
		}
		tree.Entries = append(tree.Entries, domain.LadoSetupTreeEntry{
			Path: strings.TrimPrefix(f.Path, dir+"/"), Mode: mode, Size: int64(len(f.Data)), SHA256: sha256Hex(f.Data),
		})
		blobs = append(blobs, f.Data)
		if isMarkdown(f.Path) {
			text.Write(f.Data)
			text.WriteByte('\n')
		}
	}
	manifest, err := tree.CanonicalJSON()
	if err != nil {
		return splitContent{}, "", domain.LadoSetupRepoSplitReasonUnreadable
	}
	return splitContent{
		kind: domain.LadoSetupContentTree, sum: sha256Hex(manifest), size: tree.Size(), blobs: append(blobs, manifest),
	}, text.String(), ""
}

// noTUI lists a .codex file or an .agents/skills folder, which no LADO item
// delivers: kept.
func (c *classifier) noTUI(kind domain.LadoSetupKind, repoPath string, files []repoFile) {
	e := RepoSplitEntry{
		Tool: domain.LadoSetupToolCodex, Kind: kind, Name: repoPath, RepoPath: repoPath,
		Target: domain.LadoSetupRepoSplitTargetItem, Proposal: domain.LadoSetupRepoSplitKeep, Reason: domain.LadoSetupRepoSplitReasonNoTUIPath,
	}
	if len(files) == 1 && files[0].Path == repoPath {
		if _, bad := unreadableFile(files[0]); !bad {
			e.content = fileContent(files[0])
		}
	} else if content, _, reason := treeContent(repoPath, files); reason == "" {
		e.content = content
	}
	if e.content.sum == "" {
		e.content.sum = sha256Hex([]byte(repoPath))
	}
	e.SHA256, e.Size = e.content.sum, e.content.size
	c.add(e)
}

// settings classifies each top-level key of .claude/settings.json.
func (c *classifier) settings(f repoFile) {
	whole := RepoSplitEntry{
		Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindSetting, Name: f.Path, RepoPath: f.Path,
		Target: domain.LadoSetupRepoSplitTargetItem, Proposal: domain.LadoSetupRepoSplitKeep,
	}
	if reason, bad := unreadableFile(f); bad {
		whole.Reason, whole.SHA256 = reason, sha256Hex([]byte(f.Path))
		c.add(whole)
		return
	}
	members, err := jsonObject(f.Data)
	if err != nil || !isJSONObject(f.Data) {
		whole.Reason, whole.SHA256, whole.Size = domain.LadoSetupRepoSplitReasonUnreadable, sha256Hex(f.Data), int64(len(f.Data))
		c.add(whole)
		return
	}
	for _, key := range sortedKeys(members) {
		raw := members[key]
		e := RepoSplitEntry{
			Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindSetting, Name: key, RepoPath: f.Path, Key: key,
			Target: domain.LadoSetupRepoSplitTargetItem, SHA256: sha256Hex(raw),
		}
		value, err := canonicalJSON(raw)
		if err != nil {
			e.Proposal, e.Reason = domain.LadoSetupRepoSplitKeep, domain.LadoSetupRepoSplitReasonUnreadable
			c.add(e)
			continue
		}
		e.content = splitContent{kind: domain.LadoSetupContentJSON, sum: sha256Hex(value), size: int64(len(value)), blobs: [][]byte{value}}
		e.Size = e.content.size
		e.Proposal, e.Reason = c.settingRule(key, value)
		if e.Reason != domain.LadoSetupRepoSplitReasonLiteralCredentials && jsonHasLiteralSecret(value) {
			e.Warnings = append(e.Warnings, domain.LadoSetupRepoSplitWarnCredentials)
		}
		c.add(e)
	}
}

// sessionSettingKeys are the Claude settings keys that set up a session and
// name nothing of the repository: they move.
var sessionSettingKeys = []string{
	"model", "effortLevel", "alwaysThinkingEnabled", "outputStyle", "statusLine", "includeCoAuthoredBy",
	"cleanupPeriodDays", "spinnerTipsEnabled", "verbose", "theme", "subagentModel", "autoUpdates",
	"preferredNotifChannel", "language",
}

// settingRule classifies one settings key with its canonical value.
func (c *classifier) settingRule(key string, value []byte) (domain.LadoSetupRepoSplitProposal, domain.LadoSetupRepoSplitReason) {
	keep, decide, move := domain.LadoSetupRepoSplitKeep, domain.LadoSetupRepoSplitDecide, domain.LadoSetupRepoSplitMove
	if slices.Contains(domain.LadoSetupClaudeLoginKeys, key) {
		return keep, domain.LadoSetupRepoSplitReasonLoginKey
	}
	if key == claudeEnvKey {
		vars, err := jsonObject(value)
		if err != nil {
			return keep, domain.LadoSetupRepoSplitReasonUnreadable
		}
		for _, name := range sortedKeys(vars) {
			if domain.LadoSetupIsClaudeProviderSwitchOn(name, vars[name]) {
				return keep, domain.LadoSetupRepoSplitReasonProviderLoginEnv
			}
			if domain.LadoSetupIsClaudeLoginEnv(name) {
				return keep, domain.LadoSetupRepoSplitReasonLoginKey
			}
		}
	}
	if jsonHasLiteralSecret(value) && (key == claudeEnvKey || key == "permissions") {
		return keep, domain.LadoSetupRepoSplitReasonLiteralCredentials
	}
	commands := jsonCommands(value)
	for _, cmd := range commands {
		if commandRepoRelative(cmd, c.in.TopDirs) {
			return keep, domain.LadoSetupRepoSplitReasonRepoRelativePath
		}
	}
	switch {
	case key == "hooks":
		formatters := 0
		for _, cmd := range commands {
			if formatterCommand(cmd) {
				formatters++
			}
		}
		switch {
		case len(commands) > 0 && formatters == len(commands):
			return keep, domain.LadoSetupRepoSplitReasonFormatterHook
		case formatters > 0:
			return decide, domain.LadoSetupRepoSplitReasonMixedHook
		}
		return move, domain.LadoSetupRepoSplitReasonWorkflowHook
	case domain.LadoSetupIsMergedSetting(domain.LadoSetupToolClaudeCode, domain.LadoSetupKindSetting, key):
		return decide, domain.LadoSetupRepoSplitReasonMergedSetting
	case slices.Contains(sessionSettingKeys, key):
		return move, domain.LadoSetupRepoSplitReasonSessionSetting
	}
	return decide, domain.LadoSetupRepoSplitReasonOtherSetting
}

// servers classifies each server of .mcp.json.
func (c *classifier) servers(f repoFile) {
	whole := RepoSplitEntry{
		Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindMCPServer, Name: f.Path, RepoPath: f.Path,
		Target: domain.LadoSetupRepoSplitTargetConnector, Proposal: domain.LadoSetupRepoSplitKeep,
	}
	unreadable := func(reason domain.LadoSetupRepoSplitReason) {
		whole.Reason, whole.SHA256, whole.Size = reason, sha256Hex(append([]byte(f.Path+"\x00"), f.Data...)), int64(len(f.Data))
		c.add(whole)
	}
	if reason, bad := unreadableFile(f); bad {
		unreadable(reason)
		return
	}
	members, err := jsonObject(f.Data)
	if err != nil {
		unreadable(domain.LadoSetupRepoSplitReasonUnreadable)
		return
	}
	servers, err := jsonObject(members[claudeMCPKey])
	if err != nil {
		unreadable(domain.LadoSetupRepoSplitReasonUnreadable)
		return
	}
	for _, name := range sortedKeys(servers) {
		raw := servers[name]
		e := RepoSplitEntry{
			Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindMCPServer, Name: name, RepoPath: f.Path, Key: name,
			Target: domain.LadoSetupRepoSplitTargetConnector, SHA256: sha256Hex(raw),
		}
		value, err := canonicalJSON(raw)
		if err != nil || !isJSONObject(value) {
			e.Proposal, e.Reason = domain.LadoSetupRepoSplitKeep, domain.LadoSetupRepoSplitReasonUnreadable
			c.add(e)
			continue
		}
		e.content = splitContent{kind: domain.LadoSetupContentJSON, sum: sha256Hex(value), size: int64(len(value)), blobs: [][]byte{value}}
		e.Size = e.content.size
		e.Proposal, e.Reason = domain.LadoSetupRepoSplitMove, domain.LadoSetupRepoSplitReasonConnector
		var def struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		}
		_ = json.Unmarshal(value, &def)
		key, reason := "", domain.LadoSetupRepoSplitReasonConnectorUnsupported
		if c.in.Connector != nil {
			key, reason = c.in.Connector(name, value)
		}
		e.ConnectorKey = key
		switch {
		case serverHasLiteralSecret(value):
			e.Reason = domain.LadoSetupRepoSplitReasonLiteralCredentials
		case reason == domain.LadoSetupRepoSplitReasonNeedsConnectorValues:
			e.Reason = reason
		case commandRepoRelative(strings.Join(append([]string{def.Command}, def.Args...), " "), c.in.TopDirs):
			e.Reason = domain.LadoSetupRepoSplitReasonRepoRelativePath
		case reason != "":
			e.Reason = reason
		}
		if e.ConnectorKey != "" && e.ConnectorKey != name {
			e.Warnings = append(e.Warnings, domain.LadoSetupRepoSplitWarnConnectorKeyRenamed)
		}
		c.add(e)
	}
}

// pointsAtRepo reports whether text names two or more of the repository's
// top-level folders as paths ("<folder>/"): knowledge of this project.
func (c *classifier) pointsAtRepo(text string) bool {
	found := 0
	for _, dir := range c.in.TopDirs {
		if strings.HasPrefix(dir, ".") || !textNamesFolder(text, dir) {
			continue
		}
		found++
		if found >= 2 {
			return true
		}
	}
	return false
}

// textNamesFolder reports whether text holds "<dir>/" where dir is not the
// end of a longer word.
func textNamesFolder(text, dir string) bool {
	mark := dir + "/"
	for i := 0; ; {
		j := strings.Index(text[i:], mark)
		if j < 0 {
			return false
		}
		at := i + j
		if at == 0 || !wordByte(text[at-1]) {
			return true
		}
		i = at + 1
	}
}

func wordByte(b byte) bool {
	return b == '_' || b == '-' || b == '.' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// roleAgentWords are the words of a general role agent's name: one whose
// every word is here, such as reviewer, code-reviewer or senior-planner.
var roleAgentWords = []string{
	"reviewer", "review", "planner", "architect", "implementer", "tester", "debugger", "critic", "verifier",
	"refactorer", "researcher", "explorer", "documenter", "writer", "coder", "code", "general", "purpose",
	"senior", "engineer", "security", "qa", "test", "runner", "lead", "agent", "assistant",
}

// harnessSkillWords are the words of a skill or command of the way of
// working: one whose every word is here, such as workflow, run-chain or
// create-pr.
var harnessSkillWords = []string{
	"workflow", "chain", "plan", "plans", "planning", "review", "reviewer", "commit", "pr", "worktree", "worktrees",
	"ship", "handoff", "run", "runner", "task", "tasks", "todo", "tdd", "brainstorm", "brainstorming", "debug",
	"debugging", "execute", "executing", "writing", "create", "make", "new", "open", "push", "branch", "git",
	"code", "verify", "verification", "finish", "finishing", "development", "subagent", "driven", "request",
	"requesting", "receiving", "using", "systematic", "parallel", "dispatching", "test", "testing", "changelog",
	"release", "step", "steps", "loop", "orchestrate", "orchestrator",
}

// allWordsIn reports whether name, split at anything that is not a letter or
// a digit, is made only of words in the list, in any case.
func allWordsIn(name string, words []string) bool {
	parts := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if len(parts) == 0 {
		return false
	}
	for _, p := range parts {
		if !slices.Contains(words, p) {
			return false
		}
	}
	return true
}

// jsonCommands returns every string value of a "command" member anywhere in
// a JSON value: the commands of hooks and of a status line.
func jsonCommands(value []byte) []string {
	var v any
	if json.Unmarshal(value, &v) != nil {
		return nil
	}
	var out []string
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			for _, k := range sortedKeys(v) {
				if s, ok := v[k].(string); ok && k == "command" {
					out = append(out, s)
					continue
				}
				walk(v[k])
			}
		case []any:
			for _, x := range v {
				walk(x)
			}
		}
	}
	walk(v)
	return out
}

// formatterWords are programs that only format code.
var formatterWords = []string{
	"prettier", "eslint", "biome", "gofmt", "goimports", "gofumpt", "black", "ruff", "rustfmt", "clang-format",
	"shfmt", "isort", "autopep8", "yapf", "stylua", "dprint", "fmt", "ktlint", "swiftformat", "rubocop",
	"standardrb", "php-cs-fixer", "terraform-fmt", "mix-format", "dart-format", "sqlfluff", "markdownlint",
}

// formatterCommand reports whether a hook command runs a formatter.
func formatterCommand(cmd string) bool {
	for _, tok := range strings.FieldsFunc(strings.ToLower(cmd), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_'
	}) {
		if slices.Contains(formatterWords, tok) {
			return true
		}
	}
	return false
}

// textUsesProjectDir reports whether text names $CLAUDE_PROJECT_DIR.
func textUsesProjectDir(text string) bool {
	return strings.Contains(text, "CLAUDE_PROJECT_DIR")
}

// commandTextRepoRelative reports whether the shell lines a command file
// runs (!`…`) use a path relative to the repository.
func commandTextRepoRelative(text string, topDirs []string) bool {
	for rest := text; ; {
		i := strings.Index(rest, "!`")
		if i < 0 {
			return false
		}
		rest = rest[i+2:]
		end := strings.IndexByte(rest, '`')
		if end < 0 {
			return false
		}
		if commandRepoRelative(rest[:end], topDirs) {
			return true
		}
		rest = rest[end+1:]
	}
}

// commandRepoRelative reports whether a command line uses a path that only
// works in the repository: $CLAUDE_PROJECT_DIR, a ./ or ../ path, or a
// relative path into one of its tracked top-level folders, a dot folder,
// node_modules or vendor.
func commandRepoRelative(cmd string, topDirs []string) bool {
	if textUsesProjectDir(cmd) {
		return true
	}
	for _, tok := range strings.FieldsFunc(cmd, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(";&|()'\"`=<>,", r)
	}) {
		if strings.HasPrefix(tok, "./") || strings.HasPrefix(tok, "../") || tok == "." || tok == ".." {
			return true
		}
		if !strings.Contains(tok, "/") || strings.HasPrefix(tok, "/") || strings.HasPrefix(tok, "~") ||
			strings.HasPrefix(tok, "$") || strings.Contains(tok, "://") {
			continue
		}
		first, _, _ := strings.Cut(tok, "/")
		if first == "" {
			continue
		}
		if strings.HasPrefix(first, ".") || first == "node_modules" || first == "vendor" || slices.Contains(topDirs, first) {
			return true
		}
	}
	return false
}

// Secret detection (plan decision 15; the same rule as literal_credentials).
var (
	splitVarRef     = regexp.MustCompile(`\$\{[^}]*\}|\$[A-Za-z_][A-Za-z0-9_]*`)
	splitOnlyVarRef = regexp.MustCompile(`^\s*(\$\{[^}]*\}|\$[A-Za-z_][A-Za-z0-9_]*)\s*$`)
	splitTokenShape = regexp.MustCompile(`\b(sk-[A-Za-z0-9_-]{16,}|sk-ant-[A-Za-z0-9_-]{10,}|gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|glpat-[A-Za-z0-9_-]{16,}|xox[abprs]-[A-Za-z0-9-]{10,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z_-]{30,})`)
	splitBearer     = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{12,}`)
	splitAssignment = regexp.MustCompile(`(?i)(token|secret|password|passwd|api[_-]?key|access[_-]?key|private[_-]?key)["']?\s*[=:]\s*["']?[^\s"'$]{6,}`)
)

// secretName reports whether an env variable or header name holds a secret.
func secretName(name string) bool {
	upper := strings.ToUpper(name)
	for _, mark := range []string{"TOKEN", "SECRET", "PASSWORD", "PASSWD", "APIKEY", "API_KEY", "API-KEY", "ACCESS_KEY", "PRIVATE_KEY", "CREDENTIAL", "AUTHORIZATION", "COOKIE"} {
		if strings.Contains(upper, mark) {
			return true
		}
	}
	return strings.HasSuffix(upper, "_AUTH") || upper == "AUTH"
}

// literalValue reports whether a value is written out, not only a ${VAR}
// reference.
func literalValue(v string) bool {
	return strings.TrimSpace(v) != "" && !splitOnlyVarRef.MatchString(v)
}

// stringHasLiteralSecret reports whether a string holds what looks like a
// secret written out: a known token shape, a bearer credential or a secret
// assignment, after ${VAR} references are taken out.
func stringHasLiteralSecret(s string) bool {
	s = splitVarRef.ReplaceAllString(s, "")
	return splitTokenShape.MatchString(s) || splitBearer.MatchString(s) || splitAssignment.MatchString(s)
}

// textHasLiteralSecret reports whether a text file holds a token shape or a
// bearer credential. Assignments are common in documentation and are not
// counted.
func textHasLiteralSecret(text string) bool {
	text = splitVarRef.ReplaceAllString(text, "")
	return splitTokenShape.MatchString(text) || splitBearer.MatchString(text)
}

// jsonHasLiteralSecret reports whether a JSON value holds a secret written
// out: a member whose name holds a secret with a literal string, or any
// string that looks like one.
func jsonHasLiteralSecret(value []byte) bool {
	var v any
	if json.Unmarshal(value, &v) != nil {
		return false
	}
	var walk func(name string, v any) bool
	walk = func(name string, v any) bool {
		switch v := v.(type) {
		case string:
			return (name != "" && secretName(name) && literalValue(v)) || stringHasLiteralSecret(v)
		case map[string]any:
			for k, x := range v {
				if walk(k, x) {
					return true
				}
			}
		case []any:
			for _, x := range v {
				if walk("", x) {
					return true
				}
			}
		}
		return false
	}
	return walk("", v)
}

// serverHasLiteralSecret reports whether an .mcp.json server holds a secret
// written out: in env or headers, in its args (also the value after a
// header or token flag), or as user info or a query value of its URL.
func serverHasLiteralSecret(value []byte) bool {
	var def struct {
		Env     map[string]string `json:"env"`
		Headers map[string]string `json:"headers"`
		Args    []string          `json:"args"`
		URL     string            `json:"url"`
	}
	if json.Unmarshal(value, &def) != nil {
		return jsonHasLiteralSecret(value)
	}
	for name, v := range def.Env {
		if literalValue(v) && (secretName(name) || stringHasLiteralSecret(v)) {
			return true
		}
	}
	for name, v := range def.Headers {
		if literalValue(v) && (secretName(name) || strings.EqualFold(name, "x-api-key") || stringHasLiteralSecret(v)) {
			return true
		}
	}
	for i, arg := range def.Args {
		if stringHasLiteralSecret(arg) {
			return true
		}
		lower := strings.ToLower(arg)
		if (lower == "--header" || lower == "-h" || lower == "--token") && i+1 < len(def.Args) {
			next := def.Args[i+1]
			if literalValue(next) && (lower == "--token" || stringHasLiteralSecret(next) || headerLineSecret(next)) {
				return true
			}
		}
	}
	if def.URL != "" {
		rest := splitVarRef.ReplaceAllString(def.URL, "")
		if at := strings.Index(rest, "://"); at >= 0 {
			host, _, _ := strings.Cut(rest[at+3:], "/")
			if strings.Contains(host, "@") {
				return true
			}
		}
		if _, query, ok := strings.Cut(rest, "?"); ok {
			for _, part := range strings.Split(query, "&") {
				if name, v, valued := strings.Cut(part, "="); valued && v != "" && secretName(name) {
					return true
				}
			}
		}
	}
	return jsonHasLiteralSecret(value)
}

// headerLineSecret reports whether a "Name: value" header line names a
// secret header with a literal value.
func headerLineSecret(line string) bool {
	name, v, ok := strings.Cut(line, ":")
	return ok && secretName(strings.TrimSpace(name)) && literalValue(splitVarRef.ReplaceAllString(v, ""))
}
