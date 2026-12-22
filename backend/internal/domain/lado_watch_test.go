package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
	"unicode"
)

func TestLadoWatchDefaults(t *testing.T) {
	d := LadoWatchDefaults()
	want := LadoWatchSettings{
		CompactWindow: 200_000, TaskCostCents: 100_00, SessionCostCents: 30_00,
		SessionCompactions: 3, StallMinutes: 120, WakeEnabled: true,
	}
	if d != want {
		t.Fatalf("defaults = %+v, want %+v", d, want)
	}
	if d.Stall() != 2*time.Hour {
		t.Fatalf("default stall = %v, want 2h", d.Stall())
	}
	if got := LadoWatchEffective(LadoWatchOverrides{}, LadoWatchOverrides{}); got != want {
		t.Fatalf("effective without rows = %+v, want the defaults", got)
	}
}

func TestLadoWatchEffectiveLayersProjectOverGlobal(t *testing.T) {
	intp := func(v int) *int { return &v }
	centsp := func(v int64) *int64 { return &v }
	boolp := func(v bool) *bool { return &v }
	global := LadoWatchOverrides{CompactWindow: intp(300_000), TaskCostCents: centsp(50_00), WakeEnabled: boolp(false)}
	project := LadoWatchOverrides{CompactWindow: intp(150_000), SessionCompactions: intp(5)}
	got := LadoWatchEffective(global, project)
	want := LadoWatchSettings{
		CompactWindow: 150_000, TaskCostCents: 50_00, SessionCostCents: LadoDefaultSessionCostCents,
		SessionCompactions: 5, StallMinutes: LadoDefaultStallMinutes, WakeEnabled: false,
	}
	if got != want {
		t.Fatalf("effective = %+v, want %+v", got, want)
	}
	// The project turns waking back on over the global row.
	if got := LadoWatchEffective(global, LadoWatchOverrides{WakeEnabled: boolp(true)}); !got.WakeEnabled || got.CompactWindow != 300_000 {
		t.Fatalf("effective with the project waking = %+v", got)
	}
	// A value out of range falls back to the row below; the row's other
	// values still apply.
	bad := LadoWatchOverrides{CompactWindow: intp(50_000), StallMinutes: intp(30)}
	if got := LadoWatchEffective(global, bad); got.CompactWindow != 300_000 || got.StallMinutes != 30 {
		t.Fatalf("effective with a bad project value = %+v", got)
	}
}

func TestLadoWatchOverridesValidate(t *testing.T) {
	intp := func(v int) *int { return &v }
	centsp := func(v int64) *int64 { return &v }
	for name, tc := range map[string]struct {
		o  LadoWatchOverrides
		ok bool
	}{
		"nothing set":                    {LadoWatchOverrides{}, true},
		"the lowest compact window":      {LadoWatchOverrides{CompactWindow: intp(100_000)}, true},
		"the highest compact window":     {LadoWatchOverrides{CompactWindow: intp(1_000_000)}, true},
		"a compact window below 100000":  {LadoWatchOverrides{CompactWindow: intp(99_999)}, false},
		"a compact window above 1000000": {LadoWatchOverrides{CompactWindow: intp(1_000_001)}, false},
		"a one cent task cost":           {LadoWatchOverrides{TaskCostCents: centsp(1)}, true},
		"a zero task cost":               {LadoWatchOverrides{TaskCostCents: centsp(0)}, false},
		"a session cost too high":        {LadoWatchOverrides{SessionCostCents: centsp(LadoMaxCostCents + 1)}, false},
		"zero compactions":               {LadoWatchOverrides{SessionCompactions: intp(0)}, false},
		"101 compactions":                {LadoWatchOverrides{SessionCompactions: intp(101)}, false},
		"a nine minute stall":            {LadoWatchOverrides{StallMinutes: intp(9)}, false},
		"a week's stall":                 {LadoWatchOverrides{StallMinutes: intp(7 * 24 * 60)}, true},
	} {
		err := tc.o.Validate()
		if tc.ok && err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !tc.ok && !errors.Is(err, ErrLadoWatchSettingOutOfRange) {
			t.Fatalf("%s: err = %v, want out of range", name, err)
		}
	}
}

func TestLadoWakeTextsAndLimits(t *testing.T) {
	if LadoWakeLimitResumeText != "사용 한도가 풀렸습니다. 멈춘 곳부터 이어서 진행하세요." {
		t.Fatalf("resume text = %q", LadoWakeLimitResumeText)
	}
	if LadoWakeStallNudgeText != "지금 상태를 보고하거나 이어서 진행하세요." {
		t.Fatalf("nudge text = %q", LadoWakeStallNudgeText)
	}
	if LadoWakeMaxResumes != 3 || LadoWakeMaxNudges != 1 || LadoWakeResumeDelay != 5*time.Minute || LadoLimitGuessedReset != time.Hour {
		t.Fatal("wake limits changed")
	}
	if LadoWaitingAccountLimited != "account_limited" || LadoWaitingAgentUnavailable != "agent_unavailable" {
		t.Fatal("waiting reasons changed")
	}
}

func TestLadoAccountKey(t *testing.T) {
	for _, tc := range []struct {
		harness AgentHarness
		account string
		want    string
		ok      bool
	}{
		{HarnessClaudeCode, "", "claude:device-claude", true},
		{HarnessClaudeCode, "work", "claude:work", true},
		{HarnessCodex, "", "codex:device-codex", true},
		{HarnessCodex, "acct-2", "codex:acct-2", true},
		{"opencode", "x", "", false},
	} {
		got, ok := LadoAccountKey(tc.harness, tc.account)
		if got != tc.want || ok != tc.ok {
			t.Fatalf("LadoAccountKey(%s, %q) = %q, %v; want %q, %v", tc.harness, tc.account, got, ok, tc.want, tc.ok)
		}
	}
}

func TestLadoAccountLimitActive(t *testing.T) {
	reset := time.Date(2026, 10, 29, 11, 20, 0, 0, time.UTC)
	l := LadoAccountLimit{ResetAt: reset}
	if !l.Active(reset.Add(-time.Second)) || l.Active(reset) || l.Active(reset.Add(time.Minute)) {
		t.Fatal("a limit holds until its reset and no longer")
	}
	if l.Released() || l.ReleasedEarly() || l.SparesSessionsBefore() {
		t.Fatal("a live limit reads as released")
	}
	// A released limit no longer holds, even before its reset.
	for _, tc := range []struct {
		reason       LadoLimitReleaseReason
		early, spare bool
	}{
		{LadoLimitReleaseReset, false, false},
		{LadoLimitReleaseTurnCompleted, true, false},
		{LadoLimitReleaseAccountChanged, true, true},
		{LadoLimitReleaseManual, true, true},
	} {
		r := LadoAccountLimit{ResetAt: reset, ReleasedAt: reset.Add(-time.Hour), ReleaseReason: tc.reason}
		if r.Active(reset.Add(-2*time.Hour)) || !r.Released() {
			t.Fatalf("%s: a released limit still holds", tc.reason)
		}
		if r.ReleasedEarly() != tc.early || r.SparesSessionsBefore() != tc.spare {
			t.Fatalf("%s: early %v spare %v, want %v %v", tc.reason, r.ReleasedEarly(), r.SparesSessionsBefore(), tc.early, tc.spare)
		}
	}
}

func TestLadoLimitReleaseReasons(t *testing.T) {
	for _, r := range []LadoLimitReleaseReason{"reset", "account_changed", "manual", "turn_completed"} {
		if !r.Valid() {
			t.Fatalf("%q is not valid", r)
		}
	}
	for _, r := range []LadoLimitReleaseReason{LadoLimitReleaseNone, "expired", "Manual"} {
		if r.Valid() {
			t.Fatalf("%q is valid", r)
		}
	}
	if errors.Is(ErrLadoAccountLimitNotFound, ErrLadoAccountLimitNotActive) {
		t.Fatal("the two release errors are the same")
	}
}

func TestParseLadoAccountKey(t *testing.T) {
	for _, tc := range []struct {
		key      string
		provider AgentAccountProvider
		id       string
		ok       bool
	}{
		{"claude:device-claude", AgentAccountProviderClaude, "device-claude", true},
		{"codex:acct_2.x", AgentAccountProviderCodex, "acct_2.x", true},
		{"claude:", "", "", false},
		{"opencode:x", "", "", false},
		{"Claude:x", "", "", false},
		{"claude:a/b", "", "", false},
		{"claude:a:b", "", "", false},
		{"claude:a b", "", "", false},
		{"claude:x\n", "", "", false},
		{"", "", "", false},
	} {
		provider, id, ok := ParseLadoAccountKey(tc.key)
		if provider != tc.provider || id != tc.id || ok != tc.ok {
			t.Fatalf("ParseLadoAccountKey(%q) = %q %q %v; want %q %q %v", tc.key, provider, id, ok, tc.provider, tc.id, tc.ok)
		}
	}
	// Every key LadoAccountKey makes parses back.
	for _, h := range []AgentHarness{HarnessClaudeCode, HarnessCodex} {
		for _, account := range []string{"", "work"} {
			key, _ := LadoAccountKey(h, account)
			if _, _, ok := ParseLadoAccountKey(key); !ok {
				t.Fatalf("%q does not parse", key)
			}
		}
	}
}

func TestLadoNoticeAccountLines(t *testing.T) {
	seoul := time.FixedZone("KST", 9*60*60)
	now := time.Date(2026, 11, 10, 14, 0, 0, 0, seoul)
	reset := time.Date(2026, 11, 10, 10, 0, 0, 0, time.UTC) // 19:00 KST
	for _, tc := range []struct {
		got, want string
	}{
		{LadoNoticeAccountLimitedIn(LadoResponseLanguageKorean, "claude:device-claude", reset, false, now, seoul), "LADO 알림: Claude 계정 한도 — 새 워커 대기, 19:00 리셋"},
		{LadoNoticeAccountLimitedIn(LadoResponseLanguageKorean, "codex:work", reset, true, now, seoul), "LADO 알림: Codex 계정(work) 한도 — 새 워커 대기, 19:00 리셋 추정"},
		{LadoNoticeAccountLimitedIn(LadoResponseLanguageKorean, "claude:device-claude", reset.Add(12*time.Hour), false, now, seoul), "LADO 알림: Claude 계정 한도 — 새 워커 대기, 11/11 07:00 리셋"},
		{LadoNoticeAccountReleasedIn(LadoResponseLanguageKorean, "claude:device-claude", LadoLimitReleaseAccountChanged, 3), "LADO 알림: Claude 계정 한도 해제(계정 바뀜) — 계정 한도 대기 3건 다시 확인"},
		{LadoNoticeAccountReleasedIn(LadoResponseLanguageKorean, "claude:sub", LadoLimitReleaseManual, 0), "LADO 알림: Claude 계정(sub) 한도 해제(수동 해제) — 계정 한도 대기 0건 다시 확인"},
		{LadoNoticeAccountReleasedIn(LadoResponseLanguageKorean, "codex:device-codex", LadoLimitReleaseReset, 1), "LADO 알림: Codex 계정 한도 해제(리셋) — 계정 한도 대기 1건 다시 확인"},
		{LadoNoticeAccountReleasedIn(LadoResponseLanguageKorean, "codex:device-codex", LadoLimitReleaseTurnCompleted, 2), "LADO 알림: Codex 계정 한도 해제(작업 재개 확인) — 계정 한도 대기 2건 다시 확인"},
		{LadoNoticeAccountReleasedIn(LadoResponseLanguageKorean, "codex:device-codex", "other", 2), "LADO 알림: Codex 계정 한도 해제(알 수 없는 이유) — 계정 한도 대기 2건 다시 확인"},
	} {
		if tc.got != tc.want {
			t.Fatalf("notice = %q, want %q", tc.got, tc.want)
		}
	}
	// A nil zone is time.Local.
	if got, want := LadoNoticeAccountLimitedIn(LadoResponseLanguageKorean, "claude:device-claude", now, false, now, nil), "LADO 알림: Claude 계정 한도 — 새 워커 대기, "+now.In(time.Local).Format("15:04")+" 리셋"; got != want {
		t.Fatalf("notice in time.Local = %q, want %q", got, want)
	}
	// The lines never carry more than the key.
	if line := LadoNoticeAccountLimitedIn(LadoResponseLanguageKorean, "claude:"+strings.Repeat("a", 300), reset, false, now, seoul); len([]rune(line)) > LadoNoticeMaxRunes {
		t.Fatalf("a long account makes a %d-rune line", len([]rune(line)))
	}
}

func TestLadoAlertLines(t *testing.T) {
	for _, tc := range []struct {
		alert LadoAlert
		want  string
	}{
		{LadoAlert{Kind: LadoAlertTaskCost, Level: 1, Value: 123_45, Threshold: 100_00},
			"LADO 알림: #42 작업 비용 추정 $123.45, 기준 $100.00 넘음"},
		{LadoAlert{Kind: LadoAlertTaskCost, Level: 2, Value: 201_00, Threshold: 100_00},
			"LADO 알림: #42 작업 비용 추정 $201.00, 기준 $100.00 의 2배 넘음"},
		{LadoAlert{Kind: LadoAlertSessionCost, SessionID: "mer-7", Level: 1, Value: 31_00, Threshold: 30_00},
			"LADO 알림: #42 세션 mer-7 비용 추정 $31.00, 기준 $30.00 넘음"},
		{LadoAlert{Kind: LadoAlertSessionCost, SessionID: "mer-7", Level: 2, Value: 61_00, Threshold: 30_00},
			"LADO 알림: #42 세션 mer-7 비용 추정 $61.00, 기준 $30.00 의 2배 넘음"},
		{LadoAlert{Kind: LadoAlertSessionCompactions, SessionID: "mer-7", Level: 1, Value: 3, Threshold: 3},
			"LADO 알림: #42 세션 mer-7 compact 3번(기준 3번) — 파트를 다시 쪼갤지 확인하세요"},
		{LadoAlert{Kind: LadoAlertLimited, SessionID: "mer-7", Level: 1},
			"LADO 알림: #42 세션 mer-7 사용 한도로 멈춤"},
		{LadoAlert{Kind: LadoAlertLimitResumed, SessionID: "mer-7", Level: 2, Value: 2, Threshold: 3},
			"LADO 알림: #42 세션 mer-7 에 한도 재개 문구를 보냄(2/3)"},
		{LadoAlert{Kind: LadoAlertStallNudged, SessionID: "mer-7", Level: 1, Value: 120},
			"LADO 알림: #42 세션 mer-7 가 120분 넘게 멈춰 재촉 문구를 보냄"},
		{LadoAlert{Kind: LadoAlertStalled, SessionID: "mer-7", Level: 1, Value: 240},
			"LADO 알림: #42 세션 mer-7 가 240분 넘게 멈춤"},
		{LadoAlert{Kind: LadoAlertAgentUnavailable, Level: 1},
			"LADO 알림: #42 에이전트 실행 파일을 쓸 수 없어 워커를 기다리게 함"},
		{LadoAlert{Kind: LadoAlertCloseFailed, SessionID: "mer-7", Level: 1, Value: 10},
			"LADO 알림: #42 완료를 보고한 세션 mer-7 를 10번 시도해도 닫지 못함 — 직접 닫으세요"},
	} {
		if got := tc.alert.Line(42); got != tc.want {
			t.Fatalf("%s level %d line = %q, want %q", tc.alert.Kind, tc.alert.Level, got, tc.want)
		}
		if !tc.alert.Kind.Valid() {
			t.Fatalf("%s is not valid", tc.alert.Kind)
		}
	}
	if LadoAlertKind("weather").Valid() || LadoAlertKind("").Valid() {
		t.Fatal("an unknown kind is valid")
	}
	if got := (LadoAlert{Kind: "weather", SessionID: "s"}).Line(1); !strings.HasPrefix(got, LadoNoticePrefix) {
		t.Fatalf("unknown kind line = %q", got)
	}
	long := LadoAlert{Kind: LadoAlertSessionCompactions, SessionID: SessionID(strings.Repeat("s", 300)), Value: 3, Threshold: 3}
	if got := []rune(long.Line(1)); len(got) != LadoNoticeMaxRunes {
		t.Fatalf("a long line has %d runes, want it cut to %d", len(got), LadoNoticeMaxRunes)
	}
}

func TestLadoAlertNotificationIDAndSeen(t *testing.T) {
	a := LadoAlert{ID: 17}
	if a.NotificationID() != "lado-alert:17" || a.Seen() {
		t.Fatalf("alert = %q seen %v", a.NotificationID(), a.Seen())
	}
	a.SeenAt = time.Now()
	if !a.Seen() {
		t.Fatal("a seen alert is not seen")
	}
}

func TestLadoCents(t *testing.T) {
	for cents, want := range map[int64]string{0: "$0.00", 5: "$0.05", 100_00: "$100.00", 123_45: "$123.45", -150: "-$1.50"} {
		if got := LadoCents(cents); got != want {
			t.Fatalf("LadoCents(%d) = %q, want %q", cents, got, want)
		}
	}
}

func TestLadoPlanWorkerSessionRole(t *testing.T) {
	if (LadoPlanWorkerSession{Role: LadoPlanRoleDesigner}).SessionRole() != LadoSessionDesigner ||
		(LadoPlanWorkerSession{Role: LadoPlanRoleCritic}).SessionRole() != LadoSessionCritic {
		t.Fatal("plan worker roles do not map to the timings roles")
	}
}

func TestLadoNoticeAccountLinesIn(t *testing.T) {
	seoul := time.FixedZone("KST", 9*60*60)
	now := time.Date(2026, 11, 10, 14, 0, 0, 0, seoul)
	reset := time.Date(2026, 11, 10, 10, 0, 0, 0, time.UTC) // 19:00 KST
	reasons := []LadoLimitReleaseReason{
		LadoLimitReleaseReset, LadoLimitReleaseAccountChanged, LadoLimitReleaseManual,
		LadoLimitReleaseTurnCompleted, "other",
	}
	keys := []string{"claude:device-claude", "codex:work", "bad key"}
	for _, lang := range []LadoResponseLanguage{LadoResponseLanguageKorean, ""} {
		for _, key := range keys {
			for _, guessed := range []bool{false, true} {
				if got, want := LadoNoticeAccountLimitedIn(lang, key, reset, guessed, now, seoul), LadoNoticeAccountLimitedIn(LadoResponseLanguageKorean, key, reset, guessed, now, seoul); got != want {
					t.Errorf("%q limited = %q, want %q", lang, got, want)
				}
			}
			for _, reason := range reasons {
				if got, want := LadoNoticeAccountReleasedIn(lang, key, reason, 2), LadoNoticeAccountReleasedIn(LadoResponseLanguageKorean, key, reason, 2); got != want {
					t.Errorf("%q released = %q, want %q", lang, got, want)
				}
			}
		}
	}
	en := LadoResponseLanguageEnglish
	for _, tc := range []struct{ got, want string }{
		{LadoNoticeAccountLimitedIn(en, "claude:device-claude", reset, false, now, seoul), "LADO 알림: Claude account limit — new workers wait, resets at 19:00"},
		{LadoNoticeAccountLimitedIn(en, "codex:work", reset, true, now, seoul), "LADO 알림: Codex account (work) limit — new workers wait, resets at 19:00 (estimated)"},
		{LadoNoticeAccountLimitedIn(en, "claude:device-claude", reset.Add(12*time.Hour), false, now, seoul), "LADO 알림: Claude account limit — new workers wait, resets at 11/11 07:00"},
		{LadoNoticeAccountReleasedIn(en, "claude:device-claude", LadoLimitReleaseAccountChanged, 3), "LADO 알림: Claude account limit released (account changed) — rechecking 3 account-limited wait(s)"},
		{LadoNoticeAccountReleasedIn(en, "claude:sub", LadoLimitReleaseManual, 0), "LADO 알림: Claude account (sub) limit released (released by hand) — rechecking 0 account-limited wait(s)"},
		{LadoNoticeAccountReleasedIn(en, "codex:device-codex", LadoLimitReleaseReset, 1), "LADO 알림: Codex account limit released (reset) — rechecking 1 account-limited wait(s)"},
		{LadoNoticeAccountReleasedIn(en, "codex:device-codex", LadoLimitReleaseTurnCompleted, 2), "LADO 알림: Codex account limit released (work resumed) — rechecking 2 account-limited wait(s)"},
		{LadoNoticeAccountReleasedIn(en, "codex:device-codex", "other", 2), "LADO 알림: Codex account limit released (unknown reason) — rechecking 2 account-limited wait(s)"},
		{LadoNoticeAccountReleasedIn(en, "bad key", LadoLimitReleaseReset, 2), "LADO 알림: account (bad key) limit released (reset) — rechecking 2 account-limited wait(s)"},
	} {
		if tc.got != tc.want {
			t.Errorf("English notice = %q, want %q", tc.got, tc.want)
		}
	}
	for _, lang := range ladoNoticeNonKoreanInternal() {
		for _, key := range keys {
			checkLadoNoticeEnglishInternal(t, LadoNoticeAccountLimitedIn(lang, key, reset, true, now, seoul))
			for _, reason := range reasons {
				checkLadoNoticeEnglishInternal(t, LadoNoticeAccountReleasedIn(lang, key, reason, 2))
			}
		}
	}
	for _, lang := range []LadoResponseLanguage{LadoResponseLanguageKorean, en} {
		if line := LadoNoticeAccountLimitedIn(lang, "claude:"+strings.Repeat("a", 300), reset, false, now, seoul); len([]rune(line)) > LadoNoticeMaxRunes {
			t.Fatalf("a long %q account makes a %d-rune line", lang, len([]rune(line)))
		}
	}
}

func TestLadoAlertNoticeLinesIn(t *testing.T) {
	alerts := []LadoAlert{
		{Kind: LadoAlertTaskCost, Level: 1, Value: 123_45, Threshold: 100_00},
		{Kind: LadoAlertTaskCost, Level: 2, Value: 201_00, Threshold: 100_00},
		{Kind: LadoAlertSessionCost, SessionID: "mer-7", Level: 1, Value: 31_00, Threshold: 30_00},
		{Kind: LadoAlertSessionCost, SessionID: "mer-7", Level: 2, Value: 61_00, Threshold: 30_00},
		{Kind: LadoAlertSessionCompactions, SessionID: "mer-7", Level: 1, Value: 3, Threshold: 3},
		{Kind: LadoAlertLimited, SessionID: "mer-7", Level: 1},
		{Kind: LadoAlertLimitResumed, SessionID: "mer-7", Level: 2, Value: 2, Threshold: 3},
		{Kind: LadoAlertStallNudged, SessionID: "mer-7", Level: 1, Value: 120},
		{Kind: LadoAlertStalled, SessionID: "mer-7", Level: 1, Value: 240},
		{Kind: LadoAlertAgentUnavailable, Level: 1},
		{Kind: LadoAlertConflictUnresolved, SessionID: "run-1", Level: 1},
		{Kind: LadoAlertCloseFailed, SessionID: "mer-7", Level: 1, Value: 10},
		{Kind: "weather", SessionID: "s"},
	}
	want := []string{
		"LADO 알림: #42 task cost estimate $123.45, over the $100.00 threshold",
		"LADO 알림: #42 task cost estimate $201.00, over twice the $100.00 threshold",
		"LADO 알림: #42 session mer-7 cost estimate $31.00, over the $30.00 threshold",
		"LADO 알림: #42 session mer-7 cost estimate $61.00, over twice the $30.00 threshold",
		"LADO 알림: #42 session mer-7 compacted 3 times (threshold 3) — check whether to split the part further",
		"LADO 알림: #42 session mer-7 stopped at its usage limit",
		"LADO 알림: #42 session mer-7 was sent the limit resume message (2/3)",
		"LADO 알림: #42 session mer-7 stalled for over 120 min; sent a nudge",
		"LADO 알림: #42 session mer-7 stalled for over 240 min",
		"LADO 알림: #42 the agent executable cannot be used, so the worker waits",
		"LADO 알림: #42 LADO could not resolve the PR conflict of run run-1 — resolve it yourself",
		"LADO 알림: #42 session mer-7 reported done but could not be closed in 10 attempts — close it yourself",
		"LADO 알림: #42 session s alert weather",
	}
	for i, a := range alerts {
		for _, lang := range []LadoResponseLanguage{LadoResponseLanguageKorean, ""} {
			if got := a.LineIn(lang, 42); got != a.Line(42) {
				t.Errorf("%q %s line = %q, want %q", lang, a.Kind, got, a.Line(42))
			}
		}
		if got := a.LineIn(LadoResponseLanguageEnglish, 42); got != want[i] {
			t.Errorf("English %s level %d line = %q, want %q", a.Kind, a.Level, got, want[i])
		}
		for _, lang := range ladoNoticeNonKoreanInternal() {
			checkLadoNoticeEnglishInternal(t, a.LineIn(lang, 42))
		}
	}
	long := LadoAlert{Kind: LadoAlertSessionCompactions, SessionID: SessionID(strings.Repeat("s", 300)), Value: 3, Threshold: 3}
	for _, lang := range []LadoResponseLanguage{LadoResponseLanguageKorean, LadoResponseLanguageEnglish} {
		if got := []rune(long.LineIn(lang, 1)); len(got) != LadoNoticeMaxRunes {
			t.Fatalf("a long %q line has %d runes, want it cut to %d", lang, len(got), LadoNoticeMaxRunes)
		}
	}
}

// ladoNoticeNonKoreanInternal are the response languages other than Korean.
func ladoNoticeNonKoreanInternal() []LadoResponseLanguage {
	var out []LadoResponseLanguage
	for _, l := range LadoResponseLanguages() {
		if l != LadoResponseLanguageKorean {
			out = append(out, l)
		}
	}
	return out
}

// checkLadoNoticeEnglishInternal fails unless line keeps the Korean prefix,
// fits one notice and has no Hangul after the prefix.
func checkLadoNoticeEnglishInternal(t *testing.T, line string) {
	t.Helper()
	body, ok := strings.CutPrefix(line, LadoNoticePrefix)
	if !ok {
		t.Errorf("notice %q does not start with %q", line, LadoNoticePrefix)
	}
	if len([]rune(line)) > LadoNoticeMaxRunes || strings.Contains(line, "\n") {
		t.Errorf("notice %q is longer than one notice", line)
	}
	for _, r := range body {
		if unicode.Is(unicode.Hangul, r) {
			t.Errorf("English notice %q has Korean in its body", line)
			return
		}
	}
}

// With the account move on, the limit notice says new workers wait only
// without another account that has room (issue #161); the notice with the
// move off is TestLadoNoticeAccountLinesIn's.
func TestLadoNoticeAccountLimitedHandoffIn(t *testing.T) {
	seoul := time.FixedZone("KST", 9*60*60)
	now := time.Date(2026, 11, 10, 14, 0, 0, 0, seoul)
	reset := time.Date(2026, 11, 10, 10, 0, 0, 0, time.UTC) // 19:00 KST
	ko, en := LadoResponseLanguageKorean, LadoResponseLanguageEnglish
	for _, tc := range []struct{ got, want string }{
		{LadoNoticeAccountLimitedHandoffIn(ko, "claude:device-claude", reset, false, now, seoul), "LADO 알림: Claude 계정 한도 — 여유 있는 다른 계정이 없으면 새 워커 대기, 19:00 리셋"},
		{LadoNoticeAccountLimitedHandoffIn(ko, "codex:work", reset, true, now, seoul), "LADO 알림: Codex 계정(work) 한도 — 여유 있는 다른 계정이 없으면 새 워커 대기, 19:00 리셋 추정"},
		{LadoNoticeAccountLimitedHandoffIn(en, "claude:device-claude", reset, false, now, seoul), "LADO 알림: Claude account limit — new workers wait unless another account has room, resets at 19:00"},
		{LadoNoticeAccountLimitedHandoffIn(en, "codex:work", reset.Add(12*time.Hour), true, now, seoul), "LADO 알림: Codex account (work) limit — new workers wait unless another account has room, resets at 11/11 07:00 (estimated)"},
	} {
		if tc.got != tc.want {
			t.Errorf("notice = %q, want %q", tc.got, tc.want)
		}
	}
	for _, lang := range ladoNoticeNonKoreanInternal() {
		checkLadoNoticeEnglishInternal(t, LadoNoticeAccountLimitedHandoffIn(lang, "codex:work", reset, true, now, seoul))
	}
	for _, lang := range []LadoResponseLanguage{ko, en} {
		if line := LadoNoticeAccountLimitedHandoffIn(lang, "claude:"+strings.Repeat("a", 300), reset, true, now, seoul); len([]rune(line)) > LadoNoticeMaxRunes {
			t.Fatalf("a long %q account makes a %d-rune line", lang, len([]rune(line)))
		}
	}
}

func TestLadoLaunchAccountMoved(t *testing.T) {
	for _, tc := range []struct {
		a    LadoLaunchAccount
		want bool
	}{
		{LadoLaunchAccount{}, false},
		{LadoLaunchAccount{Limited: true}, false},
		{LadoLaunchAccount{AccountID: "b"}, true},
		{LadoLaunchAccount{AccountID: "b", Limited: true}, false},
	} {
		if got := tc.a.Moved(); got != tc.want {
			t.Errorf("%+v moved = %v, want %v", tc.a, got, tc.want)
		}
	}
}
