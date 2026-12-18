package ladosetup

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// workerID is a LADO execution worker's client request id.
var workerID = domain.LadoClientRequestID("lean-entry", 1)

// personalSetup adds to the fixture's Claude folder what a developer keeps
// there for their own use: plugins, top-level Markdown, rules and a local
// settings file, and settings keys that load plugins and an output style.
func personalSetup(t *testing.T, f *adoptionFixture) {
	t.Helper()
	f.write(filepath.Join(f.claude, "RULES.md"), "rules\n")
	f.write(filepath.Join(f.claude, "rules", "style.md"), "style\n")
	f.write(filepath.Join(f.claude, "plugins", "installed_plugins.json"), "{}\n")
	f.write(filepath.Join(f.claude, "statsig", "x"), "x\n")
	settings := filepath.Join(f.claude, "settings.json")
	f.write(settings, strings.Replace(readFile(t, settings), `"model"`, `"enabledPlugins": {"p@m": true},
  "extraKnownMarketplaces": {"m": {"source": {"source": "github", "repo": "o/m"}}},
  "outputStyle": "Explanatory",
  "model"`, 1))
	f.write(filepath.Join(f.claude, "settings.local.json"), `{
  "enabledPlugins": {"q@m": true},
  "hooks": {"Stop": []},
  "permissions": {"allow": ["Bash(git status)"]}
}
`)
}

// wantNoPersonalLinks checks that a lean home links none of the developer's
// item folders, top-level Markdown or rules.
func wantNoPersonalLinks(t *testing.T, home string) {
	t.Helper()
	for _, name := range []string{"CLAUDE.md", "RULES.md", "rules", "skills", "agents", "commands", "output-styles", "hooks"} {
		wantMissing(t, filepath.Join(home, name))
	}
}

// Issue #187: a LADO worker gets a home even before any adoption, and the
// developer's own setup does not reach it, while its state stays shared.
func TestLeanHomeLeavesPersonalSetupOut(t *testing.T) {
	f := newAdoption(t)
	personalSetup(t, f)
	svc := f.service()

	env := mustPrepare(t, svc, ports.LadoSetupHomeInput{SessionID: "s-1", ProjectID: "p", ClientRequestID: workerID, Env: map[string]string{"PATH": "/bin"}})
	home := f.sessionHome("s-1")
	if env["CLAUDE_CONFIG_DIR"] != home || env["CLAUDE_SECURESTORAGE_CONFIG_DIR"] != f.claude {
		t.Fatalf("env %v, want a lean home without any managed item", env)
	}
	wantNoPersonalLinks(t, home)
	// State entries and the rest of the base are linked as before.
	for _, name := range append(slices.Clone(claudeStateDirs), claudeStateFile, "statsig") {
		wantLink(t, filepath.Join(home, name), filepath.Join(f.claude, name))
	}
	wantMissing(t, filepath.Join(home, ".credentials.json"))

	keys := jsonKeys(t, filepath.Join(home, "settings.json"))
	for _, key := range domain.LadoWorkerHomeDroppedSettingKeys {
		if _, ok := keys[key]; ok {
			t.Fatalf("the home's settings.json keeps %s: %v", key, keys)
		}
	}
	wantJSON(t, "model", keys["model"], `"opus"`)
	wantJSON(t, "permissions", keys["permissions"], `{"allow":["Bash(ls)"]}`)
	wantJSON(t, "env", keys["env"], `{"ANTHROPIC_API_KEY":"sk-test","DEBUG":"1"}`)
	wantJSON(t, "autoMemoryEnabled", keys["autoMemoryEnabled"], `false`)

	local := filepath.Join(home, "settings.local.json")
	if isLink(t, local) {
		t.Fatalf("settings.local.json is a link in the home")
	}
	keys = jsonKeys(t, local)
	if _, ok := keys["enabledPlugins"]; ok {
		t.Fatalf("the home's settings.local.json keeps enabledPlugins: %v", keys)
	}
	if _, ok := keys["hooks"]; ok {
		t.Fatalf("the home's settings.local.json keeps hooks: %v", keys)
	}
	wantJSON(t, "local permissions", keys["permissions"], `{"allow":["Bash(git status)"]}`)
	wantJSON(t, "local autoMemoryEnabled", keys["autoMemoryEnabled"], `false`)
	// The base's files stay as they were.
	if !strings.Contains(readFile(t, filepath.Join(f.claude, "settings.local.json")), "q@m") {
		t.Fatal("the base settings.local.json changed")
	}

	// .claude.json: the copy keeps the app state but none of the user's
	// servers.
	keys = jsonKeys(t, filepath.Join(home, ".claude.json"))
	wantJSON(t, "numStartups", keys["numStartups"], `3`)
	if servers, ok := keys["mcpServers"]; ok {
		t.Fatalf("the home's .claude.json has mcpServers %s, want none", servers)
	}
	wantJSON(t, "base mcpServers", jsonKeys(t, f.claudeJSON)["mcpServers"],
		`{"docs":{"command":"docs-mcp","args":["--port","7"]},"search":{"url":"https://search"}}`)

	// A launch again changes nothing and keeps what the session wrote.
	f.write(filepath.Join(home, "backups", "b.json"), "{}\n")
	mustPrepare(t, svc, ports.LadoSetupHomeInput{SessionID: "s-1", ProjectID: "p", ClientRequestID: workerID})
	wantFile(t, filepath.Join(home, "backups", "b.json"), "{}\n", 0o644)
	wantNoPersonalLinks(t, home)
}

func isLink(t *testing.T, path string) bool {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode()&fs.ModeSymlink != 0
}

// A base without settings.json still gives a LADO worker auto memory off.
func TestLeanHomeWritesSettingsWithoutABaseFile(t *testing.T) {
	f := newAdoption(t)
	if err := os.Remove(filepath.Join(f.claude, "settings.json")); err != nil {
		t.Fatal(err)
	}
	mustPrepare(t, f.service(), ports.LadoSetupHomeInput{SessionID: "s-1", ClientRequestID: workerID})
	home := f.sessionHome("s-1")
	wantFile(t, filepath.Join(home, "settings.json"), "{\n  \"autoMemoryEnabled\": false\n}\n", 0o600)
	wantMissing(t, filepath.Join(home, "settings.local.json"))
}

// Every LADO worker role gets a lean home; other sessions without managed
// items get none.
func TestLeanHomeForEveryLadoWorker(t *testing.T) {
	f := newAdoption(t)
	svc := f.service()
	for i, id := range []string{
		domain.LadoPlanWorkerClientRequestID("req", domain.LadoPlanRoleDesigner, 1),
		domain.LadoPlanWorkerClientRequestID("req", domain.LadoPlanRoleCritic, 1),
		domain.LadoGardenerClientRequestID("p", "run", 1),
		domain.LadoResolveClientRequestID("entry", 1),
		workerID,
	} {
		session := domain.SessionID("w-" + string(rune('a'+i)))
		if env := mustPrepare(t, svc, ports.LadoSetupHomeInput{SessionID: session, ClientRequestID: id}); env["CLAUDE_CONFIG_DIR"] != f.sessionHome(session) {
			t.Fatalf("%s: env %v, want a lean home", id, env)
		}
		wantNoPersonalLinks(t, f.sessionHome(session))
	}
	for _, id := range []string{"", "web-1234", "automation:abc/1"} {
		if env := mustPrepare(t, svc, ports.LadoSetupHomeInput{SessionID: "other", ClientRequestID: id}); env != nil {
			t.Fatalf("%q: env %v without managed items, want none", id, env)
		}
	}
}

// With managed items a LADO worker's home holds those only, while other
// sessions keep the linked layout.
func TestLeanHomeHoldsManagedItemsOnly(t *testing.T) {
	f := newAdoption(t)
	f.write(filepath.Join(f.claude, "skills", "other", "SKILL.md"), "other\n")
	f.write(filepath.Join(f.claude, "agents", "team", "c.md"), "agent c\n")
	f.write(filepath.Join(f.claude, "RULES.md"), "rules\n")
	svc := f.service()
	res := homeAdoption(f, svc)
	review := f.treeDir(res, "review")
	settings := filepath.Join(f.claude, "settings.json")
	f.write(settings, strings.Replace(readFile(t, settings), `"model"`, `"outputStyle": "Explanatory",
  "enabledPlugins": {"p@m": true},
  "model"`, 1))

	mustPrepare(t, svc, ports.LadoSetupHomeInput{SessionID: "s-lean", ProjectID: "p", ClientRequestID: workerID})
	home := f.sessionHome("s-lean")
	wantFile(t, filepath.Join(home, "CLAUDE.md"), "# me\n", 0o600)
	wantMissing(t, filepath.Join(home, "RULES.md"))
	wantLink(t, filepath.Join(home, "skills", "review"), review)
	wantMissing(t, filepath.Join(home, "skills", "other"))
	wantFile(t, filepath.Join(home, "agents", "team", "b.md"), "agent b\n", 0o600)
	wantMissing(t, filepath.Join(home, "agents", "a.md"))
	wantMissing(t, filepath.Join(home, "agents", "team", "c.md"))
	wantFile(t, filepath.Join(home, "commands", "c.md"), "command c\n", 0o600)
	wantFile(t, filepath.Join(home, "hooks", "check.sh"), "#!/bin/sh\nexit 0\n", 0o700)
	wantFile(t, filepath.Join(home, "output-styles", "terse.md"), "terse\n", 0o600)
	keys := jsonKeys(t, filepath.Join(home, "settings.json"))
	// The managed hooks come back over the dropped keys; the base's
	// plugins and output style do not.
	wantJSON(t, "hooks", keys["hooks"], `{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"\"$CLAUDE_CONFIG_DIR\"/hooks/check.sh"}]}]}`)
	wantJSON(t, "permissions", keys["permissions"], `{"allow":["Bash(ls)"]}`)
	wantJSON(t, "autoMemoryEnabled", keys["autoMemoryEnabled"], `false`)
	for _, key := range []string{"outputStyle", "enabledPlugins"} {
		if _, ok := keys[key]; ok {
			t.Fatalf("the home's settings.json keeps %s: %v", key, keys)
		}
	}
	wantJSON(t, "mcpServers", jsonKeys(t, filepath.Join(home, ".claude.json"))["mcpServers"],
		`{"docs":{"command":"docs-mcp","args":["--port","7"]}}`)

	// Any other session keeps the layout it had.
	mustPrepare(t, svc, ports.LadoSetupHomeInput{SessionID: "s-other", ProjectID: "p", ClientRequestID: "web-1"})
	other := f.sessionHome("s-other")
	wantHomeItems(t, f, other, f.claude, review)
	keys = jsonKeys(t, filepath.Join(other, "settings.json"))
	wantJSON(t, "outputStyle", keys["outputStyle"], `"Explanatory"`)
	if _, ok := keys["autoMemoryEnabled"]; ok {
		t.Fatalf("a non-LADO home's settings.json sets autoMemoryEnabled: %v", keys)
	}
	wantJSON(t, "other mcpServers", jsonKeys(t, filepath.Join(other, ".claude.json"))["mcpServers"],
		`{"search":{"url":"https://search"},"docs":{"command":"docs-mcp","args":["--port","7"]}}`)
}

// A home LADO built with the linked layout before, reconciled as a LADO
// worker's, loses LADO's links and the user's servers, never their targets.
func TestLeanHomeReconcilesALinkedHome(t *testing.T) {
	f := newAdoption(t)
	f.write(filepath.Join(f.claude, "skills", "other", "SKILL.md"), "other\n")
	f.write(filepath.Join(f.claude, "RULES.md"), "rules\n")
	f.write(filepath.Join(f.claude, "settings.local.json"), "{\"model\": \"sonnet\"}\n")
	svc := f.service()
	res := homeAdoption(f, svc)
	in := ports.LadoSetupHomeInput{SessionID: "s-1", ProjectID: "p"}
	mustPrepare(t, svc, in)
	home := f.sessionHome("s-1")
	wantLink(t, filepath.Join(home, "RULES.md"), filepath.Join(f.claude, "RULES.md"))
	wantLink(t, filepath.Join(home, "settings.local.json"), filepath.Join(f.claude, "settings.local.json"))

	in.ClientRequestID = workerID
	mustPrepare(t, svc, in)
	wantMissing(t, filepath.Join(home, "RULES.md"))
	wantMissing(t, filepath.Join(home, "skills", "other"))
	wantMissing(t, filepath.Join(home, "agents", "a.md"))
	wantLink(t, filepath.Join(home, "skills", "review"), f.treeDir(res, "review"))
	wantFile(t, filepath.Join(home, "settings.local.json"), "{\n  \"model\": \"sonnet\",\n  \"autoMemoryEnabled\": false\n}\n", 0o600)
	wantJSON(t, "mcpServers", jsonKeys(t, filepath.Join(home, ".claude.json"))["mcpServers"],
		`{"docs":{"command":"docs-mcp","args":["--port","7"]}}`)
	// The link targets stay.
	wantFile(t, filepath.Join(f.claude, "RULES.md"), "rules\n", 0o644)
	wantFile(t, filepath.Join(f.claude, "skills", "other", "SKILL.md"), "other\n", 0o644)
	wantFile(t, filepath.Join(f.claude, "agents", "a.md"), "agent a\n", 0o644)
	wantFile(t, filepath.Join(f.claude, "settings.local.json"), "{\"model\": \"sonnet\"}\n", 0o644)
	wantJSON(t, "base mcpServers", jsonKeys(t, f.claudeJSON)["mcpServers"], `{"search":{"url":"https://search"}}`)
}

// Claude Code syncs the account's skills into skills/synced. A lean home
// links the base's folder, so the sync writes where it always did and the
// cleanup has no copy of it to move back beside the base's.
func TestLeanHomeLinksSyncedSkills(t *testing.T) {
	ctx := context.Background()
	f := newAdoption(t)
	now := scanAt
	f.deps.Clock = func() time.Time { return now }
	synced := filepath.Join(f.claude, "skills", claudeSyncedSkills)
	f.write(filepath.Join(synced, "bucket", "pdf", "SKILL.md"), "pdf\n")
	f.write(filepath.Join(f.claude, "skills", "other", "SKILL.md"), "other\n")
	svc := f.service()

	mustPrepare(t, svc, ports.LadoSetupHomeInput{SessionID: "s-1", ProjectID: "p", ClientRequestID: workerID})
	home := f.sessionHome("s-1")
	wantLink(t, filepath.Join(home, "skills", claudeSyncedSkills), synced)
	wantMissing(t, filepath.Join(home, "skills", "other"))

	// The sync refreshes a skill through the link.
	f.write(filepath.Join(home, "skills", claudeSyncedSkills, "bucket", "pdf", "SKILL.md"), "pdf, newer\n")
	now = now.Add(time.Hour)
	if err := svc.CleanupHomes(ctx); err != nil {
		t.Fatalf("CleanupHomes: %v", err)
	}
	wantMissing(t, filepath.Join(f.state, "lado", "homes", "s-1"))
	wantFile(t, filepath.Join(synced, "bucket", "pdf", "SKILL.md"), "pdf, newer\n", 0o644)
	entries, err := os.ReadDir(filepath.Join(synced, "bucket", "pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("the base's synced skill holds %v, want SKILL.md only", entries)
	}

	// A base without the folder gets none, and the home keeps no skills/.
	if err := os.RemoveAll(synced); err != nil {
		t.Fatal(err)
	}
	mustPrepare(t, svc, ports.LadoSetupHomeInput{SessionID: "s-2", ProjectID: "p", ClientRequestID: workerID})
	wantMissing(t, filepath.Join(f.sessionHome("s-2"), "skills"))
	wantMissing(t, synced)
}
