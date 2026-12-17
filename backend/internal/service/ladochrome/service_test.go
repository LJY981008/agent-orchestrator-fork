package ladochrome_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladochrome"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// chromeStore keeps proofs and audit events in a real store and sessions in
// a map, so a test needs no project rows.
type chromeStore struct {
	*sqlite.Store
	mu       sync.Mutex
	sessions map[domain.SessionID]domain.SessionRecord
	events   []domain.LadoAuditEvent
}

func (s *chromeStore) GetSession(_ context.Context, id domain.SessionID) (domain.SessionRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.sessions[id]
	return rec, ok, nil
}

func (s *chromeStore) RecordLadoClaudeChromeChange(ctx context.Context, proof *domain.LadoPresenceProof, event domain.LadoAuditEvent) error {
	if err := s.Store.RecordLadoClaudeChromeChange(ctx, proof, event); err != nil {
		return err
	}
	s.mu.Lock()
	s.events = append(s.events, event)
	s.mu.Unlock()
	return nil
}

func (s *chromeStore) auditCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.events)
}

func (s *chromeStore) put(rec domain.SessionRecord) {
	s.mu.Lock()
	s.sessions[rec.ID] = rec
	s.mu.Unlock()
}

var chromeNow = time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)

func newChromeService(t *testing.T) (*ladochrome.Service, *chromeStore, string) {
	t.Helper()
	dataDir := t.TempDir()
	st := &chromeStore{
		Store:    sqlitetest.MustOpenAt(t, t.TempDir()),
		sessions: map[domain.SessionID]domain.SessionRecord{},
	}
	svc := ladochrome.New(ladochrome.Options{
		DataDir: dataDir, Store: st, Now: func() time.Time { return chromeNow },
		NativeHostLocations: func() []ladochrome.NativeHostLocation { return nil },
	})
	return svc, st, dataDir
}

func proofFor(nonce string) ladochrome.Presence {
	return func(action, subject string) (domain.LadoPresenceProof, error) {
		return domain.LadoPresenceProof{
			Nonce: nonce, Action: action, SubjectID: subject,
			ExpiresAt: chromeNow.Add(time.Minute), UsedAt: chromeNow,
		}, nil
	}
}

func refusePresence(called *int) ladochrome.Presence {
	return func(string, string) (domain.LadoPresenceProof, error) {
		*called++
		return domain.LadoPresenceProof{}, apierr.Forbidden("LADO_PRESENCE_REQUIRED", "confirm in the app")
	}
}

func mustSettings(t *testing.T, svc *ladochrome.Service) domain.LadoClaudeChromeSettings {
	t.Helper()
	got, err := svc.Settings(context.Background())
	if err != nil {
		t.Fatalf("Settings: %v", err)
	}
	return got
}

func TestSettingsDefaultWithoutAFile(t *testing.T) {
	svc, _, _ := newChromeService(t)
	if got := mustSettings(t, svc); got != (domain.LadoClaudeChromeSettings{ChatSessions: true, LadoWorkers: false}) {
		t.Fatalf("default settings = %+v", got)
	}
}

func TestSetSettingsPersistsPrivatelyAndReloads(t *testing.T) {
	svc, st, dataDir := newChromeService(t)
	ctx := context.Background()
	next := domain.LadoClaudeChromeSettings{ChatSessions: false, LadoWorkers: false}
	if _, err := svc.SetSettings(ctx, next, nil); err != nil {
		t.Fatalf("turn off: %v", err)
	}
	path := filepath.Join(dataDir, "lado", "claude-chrome.json")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat settings file: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("settings file mode = %v, want 0600", info.Mode().Perm())
	}
	if dir, err := os.Stat(filepath.Dir(path)); err != nil || dir.Mode().Perm() != 0o700 {
		t.Fatalf("settings folder = %v, %v; want 0700", dir, err)
	}
	reloaded := ladochrome.New(ladochrome.Options{DataDir: dataDir, Store: st})
	if got := mustSettings(t, reloaded); got != next {
		t.Fatalf("reloaded settings = %+v, want %+v", got, next)
	}
}

func TestSettingsDefaultWhenTheFileIsDamaged(t *testing.T) {
	svc, _, dataDir := newChromeService(t)
	path := filepath.Join(dataDir, "lado", "claude-chrome.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"{not json", `{"chatSessions":false}`} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := mustSettings(t, svc); got != domain.DefaultLadoClaudeChromeSettings() {
			t.Fatalf("damaged %q settings = %+v, want defaults", body, got)
		}
	}
}

func TestTurningOnFailsWithoutPresenceAndWritesNothing(t *testing.T) {
	svc, st, dataDir := newChromeService(t)
	ctx := context.Background()
	called := 0
	_, err := svc.SetSettings(ctx, domain.LadoClaudeChromeSettings{ChatSessions: true, LadoWorkers: true}, refusePresence(&called))
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Code != "LADO_PRESENCE_REQUIRED" || called != 1 {
		t.Fatalf("turn on without presence = %v (called %d)", err, called)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "lado", "claude-chrome.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("settings file after refused change: %v", err)
	}
	if st.auditCount() != 0 {
		t.Fatalf("audit events = %d, want 0", st.auditCount())
	}
	if _, err := svc.SetSettings(ctx, domain.LadoClaudeChromeSettings{ChatSessions: true, LadoWorkers: true}, nil); err == nil {
		t.Fatal("turn on with no presence check succeeded")
	}
}

func TestTurningOffNeedsNoPresenceAndIsAudited(t *testing.T) {
	svc, st, _ := newChromeService(t)
	called := 0
	got, err := svc.SetSettings(context.Background(), domain.LadoClaudeChromeSettings{}, refusePresence(&called))
	if err != nil || got != (domain.LadoClaudeChromeSettings{}) {
		t.Fatalf("turn off = %+v, %v", got, err)
	}
	if called != 0 {
		t.Fatalf("turning off asked for presence %d times", called)
	}
	if st.auditCount() != 1 || st.events[0].Action != ladochrome.AuditAction || st.events[0].Actor != "api" {
		t.Fatalf("audit events = %+v", st.events)
	}
}

func TestTurningOnStoresProofAndRefusesAReplay(t *testing.T) {
	svc, st, _ := newChromeService(t)
	ctx := context.Background()
	off := domain.LadoClaudeChromeSettings{}
	if _, err := svc.SetSettings(ctx, off, nil); err != nil {
		t.Fatalf("turn off: %v", err)
	}
	var subject string
	presence := func(action, s string) (domain.LadoPresenceProof, error) {
		subject = s
		return proofFor("chrome-nonce-0001")(action, s)
	}
	on := domain.LadoClaudeChromeSettings{ChatSessions: true, LadoWorkers: true}
	if got, err := svc.SetSettings(ctx, on, presence); err != nil || got != on {
		t.Fatalf("turn on = %+v, %v", got, err)
	}
	if subject != "chatSessions,ladoWorkers" {
		t.Fatalf("presence subject = %q", subject)
	}
	if used, err := st.LadoPresenceProofUsed(ctx, "chrome-nonce-0001"); err != nil || !used {
		t.Fatalf("proof stored = %v, %v", used, err)
	}
	if st.auditCount() != 2 || st.events[1].Actor != "human" {
		t.Fatalf("audit events = %+v", st.events)
	}

	if _, err := svc.SetSettings(ctx, off, nil); err != nil {
		t.Fatalf("turn off again: %v", err)
	}
	_, err := svc.SetSettings(ctx, on, proofFor("chrome-nonce-0001"))
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Code != "LADO_PRESENCE_REPLAYED" {
		t.Fatalf("replayed proof = %v, want LADO_PRESENCE_REPLAYED", err)
	}
	if got := mustSettings(t, svc); got != off {
		t.Fatalf("settings after replay = %+v, want %+v", got, off)
	}
	if st.auditCount() != 3 {
		t.Fatalf("audit events after replay = %d, want 3", st.auditCount())
	}
}

func chatSession(id domain.SessionID, clientRequestID string, harness domain.AgentHarness) domain.SessionRecord {
	return domain.SessionRecord{
		ID: id, Harness: harness, Mode: domain.SessionModeChat, ClientRequestID: clientRequestID,
	}
}

func TestLaunchEnvFollowsSessionKindAndHarness(t *testing.T) {
	svc, _, _ := newChromeService(t)
	ctx := context.Background()
	human := chatSession("human-1", "", domain.HarnessClaudeCode)
	worker := chatSession("worker-1", "lado:entry-1/1", domain.HarnessClaudeCode)
	tui := human
	tui.ID, tui.Mode = "tui-1", domain.SessionModeTUI

	cases := []struct {
		name    string
		rec     domain.SessionRecord
		harness domain.AgentHarness
		value   string
		ok      bool
	}{
		{"human chat", human, domain.HarnessClaudeCode, "1", true},
		{"lado worker default off", worker, domain.HarnessClaudeCode, "0", true},
		{"terminal session", tui, domain.HarnessClaudeCode, "", false},
		{"codex", human, domain.HarnessCodex, "", false},
		// The stored harness still names the old agent during a switch.
		{"switching from codex", chatSession("switch-1", "", domain.HarnessCodex), domain.HarnessClaudeCode, "1", true},
	}
	for _, tc := range cases {
		if value, ok := svc.LaunchEnv(tc.rec, tc.harness); value != tc.value || ok != tc.ok {
			t.Errorf("%s: LaunchEnv = %q, %v; want %q, %v", tc.name, value, ok, tc.value, tc.ok)
		}
	}

	if _, err := svc.SetSettings(ctx, domain.LadoClaudeChromeSettings{ChatSessions: true, LadoWorkers: true}, proofFor("chrome-nonce-0002")); err != nil {
		t.Fatalf("turn workers on: %v", err)
	}
	if value, ok := svc.LaunchEnv(worker, domain.HarnessClaudeCode); value != "1" || !ok {
		t.Fatalf("worker with LADO workers on = %q, %v", value, ok)
	}
	if _, err := svc.SetSettings(ctx, domain.LadoClaudeChromeSettings{ChatSessions: false, LadoWorkers: true}, nil); err != nil {
		t.Fatalf("turn chat off: %v", err)
	}
	if value, ok := svc.LaunchEnv(human, domain.HarnessClaudeCode); value != "0" || !ok {
		t.Fatalf("human chat with Chat sessions off = %q, %v", value, ok)
	}
}

func TestSessionChromeReportsLaunchValueThenSetting(t *testing.T) {
	svc, st, _ := newChromeService(t)
	ctx := context.Background()
	human := chatSession("human-1", "", domain.HarnessClaudeCode)
	st.put(human)

	// No start recorded yet: the next start gets the setting.
	got, err := svc.SessionChrome(ctx, human.ID)
	if err != nil {
		t.Fatalf("SessionChrome: %v", err)
	}
	if !got.Supported || !got.Enabled || got.Basis != domain.LadoChromeBasisSetting ||
		got.Kind != domain.LadoChromeKindChat || !got.SettingOn {
		t.Fatalf("before launch = %+v", got)
	}

	svc.LaunchEnv(human, domain.HarnessClaudeCode)
	if _, err := svc.SetSettings(ctx, domain.LadoClaudeChromeSettings{}, nil); err != nil {
		t.Fatalf("turn off: %v", err)
	}
	got, _ = svc.SessionChrome(ctx, human.ID)
	if !got.Enabled || got.Basis != domain.LadoChromeBasisLaunch || got.SettingOn {
		t.Fatalf("running session after setting change = %+v, want launch value on, setting off", got)
	}

	hibernatedAt := chromeNow
	hibernated := human
	hibernated.HibernatedAt = &hibernatedAt
	st.put(hibernated)
	got, _ = svc.SessionChrome(ctx, human.ID)
	if got.Enabled || got.Basis != domain.LadoChromeBasisSetting {
		t.Fatalf("hibernated session = %+v, want the current setting", got)
	}

	terminated := human
	terminated.IsTerminated = true
	st.put(terminated)
	if got, _ = svc.SessionChrome(ctx, human.ID); got.Basis != domain.LadoChromeBasisSetting {
		t.Fatalf("terminated session = %+v, want the current setting", got)
	}

	worker := chatSession("worker-1", "lado:plan/req-1/author/1", domain.HarnessClaudeCode)
	st.put(worker)
	if got, _ = svc.SessionChrome(ctx, worker.ID); got.Kind != domain.LadoChromeKindLadoWorker || got.SettingOn {
		t.Fatalf("LADO worker = %+v", got)
	}

	codex := chatSession("codex-1", "", domain.HarnessCodex)
	st.put(codex)
	if got, _ = svc.SessionChrome(ctx, codex.ID); got.Supported {
		t.Fatalf("codex session = %+v, want unsupported", got)
	}

	_, err = svc.SessionChrome(ctx, "missing")
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Kind != apierr.KindNotFound {
		t.Fatalf("missing session = %v, want not found", err)
	}
}

// writeManifest writes a native host manifest whose path is target and
// dates it in the past, so a test can tell whether reading changed it.
func writeManifest(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	old := chromeNow.Add(-48 * time.Hour)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
}

func manifestFor(target string) string {
	return `{"name":"com.anthropic.claude_code_browser_extension","type":"stdio","path":` + jsonString(target) + `}`
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func writeTarget(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("#!/bin/sh\nexec claude --chrome-native-host\n"), 0o700); err != nil {
		t.Fatal(err)
	}
}

type fileStamp struct {
	data string
	mod  time.Time
}

func stampOf(t *testing.T, p string) fileStamp {
	t.Helper()
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fileStamp{string(data), info.ModTime()}
}

// TestNativeHostsReportEachManifestsState is #185: every manifest found is
// one entry whose state says whether the browser can start its target, the
// session home it points into is named, and reading changes no manifest.
func TestNativeHostsReportEachManifestsState(t *testing.T) {
	root := t.TempDir()
	homes := filepath.Join(root, "state", "lado", "homes")
	nmh := func(browser, file string) string {
		return filepath.Join(root, "config", browser, "NativeMessagingHosts", file)
	}
	const code = "com.anthropic.claude_code_browser_extension.json"
	const desktop = "com.anthropic.claude_browser_extension.json"

	live := filepath.Join(homes, "egm-1", "claude", "chrome", "chrome-native-host")
	writeTarget(t, live)
	gone := filepath.Join(homes, "ended-1", "claude", "chrome", "chrome-native-host")
	outside := filepath.Join(root, "bin", "native-host")
	writeTarget(t, outside)
	// A Windows registry value may name a manifest inside a session home.
	winManifest := filepath.Join(homes, "win-1", "claude", "chrome", code)

	writeManifest(t, nmh("chrome", code), manifestFor(live))
	writeManifest(t, nmh("edge", code), manifestFor(gone))
	writeManifest(t, nmh("chromium", code), `{"path":`)
	writeManifest(t, nmh("brave", code), `{"name":"x","path":"  "}`)
	writeManifest(t, nmh("chrome", desktop), manifestFor(outside))
	writeManifest(t, winManifest, manifestFor(outside))
	manifests := []string{nmh("chrome", code), nmh("edge", code), nmh("chromium", code), nmh("brave", code), nmh("chrome", desktop), winManifest}
	before := map[string]fileStamp{}
	for _, p := range manifests {
		before[p] = stampOf(t, p)
	}

	locs := []ladochrome.NativeHostLocation{
		{Browser: "Google Chrome", Host: domain.LadoChromeHostClaudeCode, ManifestPath: nmh("chrome", code)},
		{Browser: "Microsoft Edge", Host: domain.LadoChromeHostClaudeCode, ManifestPath: nmh("edge", code)},
		{Browser: "Chromium", Host: domain.LadoChromeHostClaudeCode, ManifestPath: nmh("chromium", code)},
		{Browser: "Brave", Host: domain.LadoChromeHostClaudeCode, ManifestPath: nmh("brave", code)},
		{Browser: "Vivaldi", Host: domain.LadoChromeHostClaudeCode, ManifestPath: nmh("vivaldi", code)},
		{Browser: "Opera", Host: domain.LadoChromeHostClaudeCode, ManifestPath: nmh("opera", code), FromRegistry: true},
		{Browser: "Google Chrome", Host: domain.LadoChromeHostClaudeDesktop, ManifestPath: nmh("chrome", desktop)},
		{Browser: "Chromium", Host: domain.LadoChromeHostClaudeCode, ManifestPath: winManifest, FromRegistry: true},
	}
	svc := ladochrome.New(ladochrome.Options{
		DataDir: t.TempDir(), HomesRoot: homes,
		NativeHostLocations: func() []ladochrome.NativeHostLocation { return locs },
	})
	if svc.HomesRoot() != homes {
		t.Fatalf("HomesRoot = %q, want %q", svc.HomesRoot(), homes)
	}
	got, err := svc.NativeHosts(context.Background())
	if err != nil {
		t.Fatalf("NativeHosts: %v", err)
	}
	want := []domain.LadoChromeNativeHost{
		{Browser: "Google Chrome", Host: domain.LadoChromeHostClaudeCode, ManifestPath: nmh("chrome", code), TargetPath: live, State: domain.LadoChromeHostOK, HomeSessionID: "egm-1"},
		{Browser: "Microsoft Edge", Host: domain.LadoChromeHostClaudeCode, ManifestPath: nmh("edge", code), TargetPath: gone, State: domain.LadoChromeHostTargetMissing, HomeSessionID: "ended-1"},
		{Browser: "Chromium", Host: domain.LadoChromeHostClaudeCode, ManifestPath: nmh("chromium", code), State: domain.LadoChromeHostUnreadable},
		{Browser: "Brave", Host: domain.LadoChromeHostClaudeCode, ManifestPath: nmh("brave", code), State: domain.LadoChromeHostUnreadable},
		// A folder manifest that is gone is left out; a registry value whose
		// manifest is gone is not.
		{Browser: "Opera", Host: domain.LadoChromeHostClaudeCode, ManifestPath: nmh("opera", code), State: domain.LadoChromeHostManifestMissing},
		{Browser: "Google Chrome", Host: domain.LadoChromeHostClaudeDesktop, ManifestPath: nmh("chrome", desktop), TargetPath: outside, State: domain.LadoChromeHostOK},
		{Browser: "Chromium", Host: domain.LadoChromeHostClaudeCode, ManifestPath: winManifest, TargetPath: outside, State: domain.LadoChromeHostOK, HomeSessionID: "win-1"},
	}
	if !slices.Equal(got.Hosts, want) {
		t.Fatalf("hosts =\n%+v\nwant\n%+v", got.Hosts, want)
	}
	if !got.Broken || !got.DesktopHostFound {
		t.Fatalf("broken = %v, desktopHostFound = %v; want both true", got.Broken, got.DesktopHostFound)
	}
	paths := ladochrome.ReferencedPaths(got)
	for _, p := range []string{live, gone, winManifest, nmh("chrome", code)} {
		if !slices.Contains(paths, p) {
			t.Fatalf("ReferencedPaths = %v, missing %s", paths, p)
		}
	}
	if slices.Contains(paths, "") {
		t.Fatalf("ReferencedPaths = %v has an empty path", paths)
	}
	for _, p := range manifests {
		if after := stampOf(t, p); after != before[p] {
			t.Fatalf("reading changed %s: %+v -> %+v", p, before[p], after)
		}
	}

	// Only healthy Claude Code hosts and no Desktop host: nothing to show.
	healthy := ladochrome.ReadNativeHosts(locs[:1], homes)
	if healthy.Broken || healthy.DesktopHostFound || len(healthy.Hosts) != 1 {
		t.Fatalf("healthy = %+v", healthy)
	}
	empty := ladochrome.ReadNativeHosts(nil, "")
	if empty.Hosts == nil || empty.Broken || empty.DesktopHostFound {
		t.Fatalf("no locations = %+v, want an empty list", empty)
	}
	if ladochrome.ReadNativeHosts(locs[:1], "").Hosts[0].HomeSessionID != "" {
		t.Fatal("a home session was named without a homes root")
	}
}

// TestDefaultNativeHostLocationsReadsBothConfigRoots: on Linux the daemon
// reads ~/.config and a different $XDG_CONFIG_HOME, and a manifest both
// name is listed once.
func TestDefaultNativeHostLocationsReadsBothConfigRoots(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the config roots are Linux's")
	}
	home := t.TempDir()
	xdg := filepath.Join(home, "xdg")
	t.Setenv("HOME", home)
	const code = "com.anthropic.claude_code_browser_extension.json"
	inHome := filepath.Join(home, ".config", "google-chrome", "NativeMessagingHosts", code)
	inXDG := filepath.Join(xdg, "microsoft-edge", "NativeMessagingHosts", code)
	writeManifest(t, inHome, manifestFor("/nowhere"))
	writeManifest(t, inXDG, manifestFor("/nowhere"))

	manifestsOf := func() []string {
		var out []string
		for _, loc := range ladochrome.DefaultNativeHostLocations() {
			out = append(out, loc.ManifestPath)
		}
		return out
	}
	t.Setenv("XDG_CONFIG_HOME", xdg)
	if got := manifestsOf(); !slices.Equal(got, []string{inHome, inXDG}) {
		t.Fatalf("two roots = %v", got)
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config")+"/")
	if got := manifestsOf(); !slices.Equal(got, []string{inHome}) {
		t.Fatalf("the same root twice = %v, want one entry", got)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	if got := manifestsOf(); !slices.Equal(got, []string{inHome}) {
		t.Fatalf("no XDG_CONFIG_HOME = %v", got)
	}
}
