package domain

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestLadoBrowserEnabledFor(t *testing.T) {
	const entry = LadoQueueEntryID("lado-queue-1")
	for _, tc := range []struct {
		name string
		id   string
		want bool
	}{
		{"single", LadoClientRequestID(entry, 1), true},
		{"part", LadoRunClientRequestID(LadoRunRequest{Entry: entry, Role: LadoRolePart, Part: "scm", Attempt: 1}), true},
		{"integration", LadoRunClientRequestID(LadoRunRequest{Entry: entry, Role: LadoRoleIntegration, Attempt: 2}), true},
		{"merge", LadoRunClientRequestID(LadoRunRequest{Entry: entry, Role: LadoRoleMerge, Part: "scm", Attempt: 1}), false},
		{"resolve", LadoResolveClientRequestID(entry, 1), false},
		{"designer", LadoPlanWorkerClientRequestID("req-1", LadoPlanRoleDesigner, 1), false},
		{"critic", LadoPlanWorkerClientRequestID("req-1", LadoPlanRoleCritic, 1), false},
		{"gardener", LadoGardenerClientRequestID("mer", "run-1", 1), false},
		{"judge", LadoJudgeClientRequestID("check-1", 1), false},
		{"part reviewer", LadoPartReviewerClientRequestID("review-1"), false},
		{"self-watch analyst", LadoSelfAnalystClientRequestID("mer", 7, 1), false},
		{"empty", "", false},
		{"not LADO", "client-7", false},
	} {
		if got := LadoBrowserEnabledFor(tc.id); got != tc.want {
			t.Errorf("%s (%q): LadoBrowserEnabledFor = %v, want %v", tc.name, tc.id, got, tc.want)
		}
	}
}

// A project's setting turns the browser off role by role, starts with all
// three on, and cannot turn it on for any other role (#193).
func TestLadoBrowserEnabledWith(t *testing.T) {
	const entry = LadoQueueEntryID("lado-queue-1")
	single := LadoClientRequestID(entry, 1)
	part := LadoRunClientRequestID(LadoRunRequest{Entry: entry, Role: LadoRolePart, Part: "scm", Attempt: 1})
	integration := LadoRunClientRequestID(LadoRunRequest{Entry: entry, Role: LadoRoleIntegration, Attempt: 2})
	if (LadoBrowserRoles{}) != NewLadoBrowserRoles(true, true, true) {
		t.Fatal("the zero setting is not all three roles on")
	}
	for _, roles := range []LadoBrowserRoles{
		{},
		NewLadoBrowserRoles(false, true, true),
		NewLadoBrowserRoles(true, false, true),
		NewLadoBrowserRoles(true, true, false),
		NewLadoBrowserRoles(false, false, false),
	} {
		for id, want := range map[string]bool{single: roles.Single(), part: roles.Part(), integration: roles.Integration()} {
			if got := LadoBrowserEnabledWith(id, roles); got != want {
				t.Errorf("%+v, %q: LadoBrowserEnabledWith = %v, want %v", roles, id, got, want)
			}
		}
	}
	if r := NewLadoBrowserRoles(false, true, false); r != (LadoBrowserRoles{SingleOff: true, IntegrationOff: true}) {
		t.Fatalf("NewLadoBrowserRoles(false, true, false) = %+v", r)
	}
	for name, id := range map[string]string{
		"merge":              LadoRunClientRequestID(LadoRunRequest{Entry: entry, Role: LadoRoleMerge, Part: "scm", Attempt: 1}),
		"resolve":            LadoResolveClientRequestID(entry, 1),
		"designer":           LadoPlanWorkerClientRequestID("req-1", LadoPlanRoleDesigner, 1),
		"critic":             LadoPlanWorkerClientRequestID("req-1", LadoPlanRoleCritic, 1),
		"gardener":           LadoGardenerClientRequestID("mer", "run-1", 1),
		"judge":              LadoJudgeClientRequestID("check-1", 1),
		"part reviewer":      LadoPartReviewerClientRequestID("review-1"),
		"self-watch analyst": LadoSelfAnalystClientRequestID("mer", 7, 1),
		"empty":              "",
		"not LADO":           "client-7",
	} {
		if LadoBrowserEnabledWith(id, NewLadoBrowserRoles(true, true, true)) {
			t.Errorf("%s (%q) got the browser from a setting with every role on", name, id)
		}
	}
}

func TestLadoBrowserSessionKeyAndPaths(t *testing.T) {
	if got := LadoBrowserSessionKey(""); got != "" {
		t.Fatalf("empty id key = %q", got)
	}
	a, b := LadoBrowserSessionKey("agent-orchestrator-fork-621"), LadoBrowserSessionKey("agent-orchestrator-fork-622")
	if len(a) != 12 || len(b) != 12 || a == b {
		t.Fatalf("keys %q and %q, want two different 12-digit keys", a, b)
	}
	if strings.Trim(a, "0123456789abcdef") != "" {
		t.Fatalf("key %q is not lower hex", a)
	}
	if a != LadoBrowserSessionKey("agent-orchestrator-fork-621") {
		t.Fatal("the key is not stable")
	}
	data := filepath.Join("/home", "u", ".ao", "data")
	for name, got := range map[string]string{
		"root":     LadoBrowserRoot(data),
		"session":  LadoBrowserSessionDir(data, "agent-orchestrator-fork-621"),
		"tools":    LadoBrowserToolsDir(data),
		"pw":       LadoBrowserPlaywrightDir(data),
		"browsers": LadoBrowserBrowsersPath(data),
		"skill":    LadoBrowserSkillPath(data),
	} {
		want := map[string]string{
			"root":     filepath.Join(data, "lado", "browser"),
			"session":  filepath.Join(data, "lado", "browser", a),
			"tools":    filepath.Join(data, "lado", "tools"),
			"pw":       filepath.Join(data, "lado", "tools", "playwright", "1.60.0"),
			"browsers": filepath.Join(data, "lado", "tools", "ms-playwright"),
			"skill":    filepath.Join(data, "lado", "skills", "lado-browser", "SKILL.md"),
		}[name]
		if got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	for name, got := range map[string]string{
		"root":           LadoBrowserRoot(" "),
		"session no dir": LadoBrowserSessionDir("", "s-1"),
		"session no id":  LadoBrowserSessionDir(data, ""),
		"tools":          LadoBrowserToolsDir(""),
		"pw":             LadoBrowserPlaywrightDir(""),
		"browsers":       LadoBrowserBrowsersPath(""),
		"skill":          LadoBrowserSkillPath(""),
	} {
		if got != "" {
			t.Errorf("%s = %q, want empty", name, got)
		}
	}
	if LadoBrowserPlaywrightVersion != "1.60.0" {
		t.Fatalf("version %q", LadoBrowserPlaywrightVersion)
	}
}
