package domain

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

var completionT0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

const (
	completionSHA1 = "1111111111111111111111111111111111111111"
	completionSHA2 = "2222222222222222222222222222222222222222"
)

func completionPlan() LadoPlan {
	return LadoPlan{
		Steps:              []string{"domain", " store ", "loop"},
		AcceptanceCriteria: []string{"tests pass"},
		TestCommands:       []string{"go test ./...", "npm run lint"},
		Parts: []LadoPlanPart{
			{ID: "core", Steps: []int{2, 1}},
			{ID: "loop", Steps: []int{3}},
		},
	}
}

func TestLadoCompletionSettings(t *testing.T) {
	def := DefaultLadoCompletionSettings()
	if def.Mode != LadoCompletionObserve || def.Parts || def.MaxChecks != 5 {
		t.Fatalf("defaults = %+v, want observe, parts off, 5 checks", def)
	}
	if err := def.Validate(); err != nil {
		t.Fatalf("defaults: %v", err)
	}
	for name, s := range map[string]LadoCompletionSettings{
		"an unknown mode": {Mode: "strict", MaxChecks: 5},
		"no mode":         {MaxChecks: 5},
		"0 checks":        {Mode: LadoCompletionEnforce, MaxChecks: 0},
		"11 checks":       {Mode: LadoCompletionEnforce, MaxChecks: 11},
	} {
		if err := s.Validate(); !errors.Is(err, ErrLadoCompletionSettingsInvalid) {
			t.Errorf("%s: %v, want ErrLadoCompletionSettingsInvalid", name, err)
		}
	}
	for _, n := range []int{1, 10} {
		if err := (LadoCompletionSettings{Mode: LadoCompletionOff, MaxChecks: n}).Validate(); err != nil {
			t.Errorf("%d checks: %v", n, err)
		}
	}

	current := LadoCompletionSettings{Mode: LadoCompletionObserve, MaxChecks: 5, ModeSince: completionT0}
	later := completionT0.Add(time.Hour)
	same := current.Change(LadoCompletionSettings{Mode: LadoCompletionObserve, Parts: true, MaxChecks: 3, ModeSince: later}, later)
	if !same.ModeSince.Equal(completionT0) || !same.Parts || same.MaxChecks != 3 {
		t.Errorf("a change without a new mode = %+v, want ModeSince kept", same)
	}
	switched := current.Change(LadoCompletionSettings{Mode: LadoCompletionEnforce, MaxChecks: 5}, later)
	if !switched.ModeSince.Equal(later) || switched.Mode != LadoCompletionEnforce {
		t.Errorf("a mode change = %+v, want ModeSince now", switched)
	}

	if got := LadoCompletionSettingsSubject(LadoCompletionSettings{Mode: LadoCompletionEnforce, Parts: true, MaxChecks: 7}); got != "mode=enforce;parts=true;maxChecks=7" {
		t.Errorf("subject = %q", got)
	}

	for name, tc := range map[string]struct {
		s    LadoCompletionSettings
		now  time.Time
		want bool
	}{
		"13 days":               {current, completionT0.Add(13 * 24 * time.Hour), false},
		"14 days":               {current, completionT0.Add(LadoCompletionObservation), true},
		"20 days":               {current, completionT0.Add(20 * 24 * time.Hour), true},
		"enforce":               {LadoCompletionSettings{Mode: LadoCompletionEnforce, ModeSince: completionT0}, completionT0.Add(30 * 24 * time.Hour), false},
		"off":                   {LadoCompletionSettings{Mode: LadoCompletionOff, ModeSince: completionT0}, completionT0.Add(30 * 24 * time.Hour), false},
		"observe without since": {LadoCompletionSettings{Mode: LadoCompletionObserve}, completionT0, false},
	} {
		if got := tc.s.ObservationDue(tc.now); got != tc.want {
			t.Errorf("%s: ObservationDue = %v, want %v", name, got, tc.want)
		}
	}
}

func TestLadoCompletionJudgedRole(t *testing.T) {
	observe := LadoCompletionSettings{Mode: LadoCompletionObserve, MaxChecks: 5}
	withParts := observe
	withParts.Parts = true
	off := LadoCompletionSettings{Mode: LadoCompletionOff, Parts: true, MaxChecks: 5}
	for name, tc := range map[string]struct {
		s    LadoCompletionSettings
		role string
		want bool
	}{
		"single":             {observe, LadoRoleSingle, true},
		"integration":        {observe, LadoRoleIntegration, true},
		"part without Parts": {observe, LadoRolePart, false},
		"part with Parts":    {withParts, LadoRolePart, true},
		"merge":              {withParts, LadoRoleMerge, false},
		"off single":         {off, LadoRoleSingle, false},
		"off part":           {off, LadoRolePart, false},
	} {
		if got := LadoCompletionJudgedRole(tc.s, tc.role); got != tc.want {
			t.Errorf("%s = %v, want %v", name, got, tc.want)
		}
	}
}

// A run is enforced only when it started at or after the switch to enforce
// and is no multi-repository run.
func TestLadoCompletionEnforced(t *testing.T) {
	enforce := LadoCompletionSettings{Mode: LadoCompletionEnforce, MaxChecks: 5, ModeSince: completionT0}
	observe := LadoCompletionSettings{Mode: LadoCompletionObserve, MaxChecks: 5, ModeSince: completionT0}
	off := LadoCompletionSettings{Mode: LadoCompletionOff, MaxChecks: 5, ModeSince: completionT0}
	before := LadoExecution{StartedAt: completionT0.Add(-time.Minute)}
	at := LadoExecution{StartedAt: completionT0}
	after := LadoExecution{StartedAt: completionT0.Add(time.Hour)}
	for name, tc := range map[string]struct {
		s         LadoCompletionSettings
		exec      LadoExecution
		multiRepo bool
		enforced  bool
		mode      LadoCompletionMode
	}{
		"enforce, started after the switch":  {enforce, after, false, true, LadoCompletionEnforce},
		"enforce, started at the switch":     {enforce, at, false, true, LadoCompletionEnforce},
		"enforce, started before the switch": {enforce, before, false, false, LadoCompletionObserve},
		"enforce, a multi-repository run":    {enforce, after, true, false, LadoCompletionObserve},
		"enforce, no start time":             {enforce, LadoExecution{}, false, false, LadoCompletionObserve},
		"observe":                            {observe, after, false, false, LadoCompletionObserve},
		"off":                                {off, after, false, false, ""},
	} {
		if got := LadoCompletionEnforced(tc.s, tc.exec, tc.multiRepo); got != tc.enforced {
			t.Errorf("%s: enforced = %v, want %v", name, got, tc.enforced)
		}
		if got := LadoCompletionCheckMode(tc.s, tc.exec, tc.multiRepo); got != tc.mode {
			t.Errorf("%s: check mode = %q, want %q", name, got, tc.mode)
		}
	}
	// Restarting enforce after the run began moves ModeSince past it: the run
	// is no longer enforced.
	restarted := enforce
	restarted.ModeSince = after.StartedAt.Add(time.Minute)
	if LadoCompletionEnforced(restarted, after, false) {
		t.Error("a run that began before enforce restarted is enforced")
	}
	// A part is enforced only while parts are judged: turning parts off
	// releases it as lowering the mode does.
	part := after
	part.Role = LadoRolePart
	if LadoCompletionEnforced(enforce, part, false) {
		t.Error("a part is enforced while parts are not judged")
	}
	withParts := enforce
	withParts.Parts = true
	if !LadoCompletionEnforced(withParts, part, false) {
		t.Error("a part is not enforced while parts are judged")
	}
}

func completionIDs(conditions []LadoCompletionCondition) []string {
	ids := make([]string, len(conditions))
	for i, c := range conditions {
		ids[i] = c.ID
	}
	return ids
}

func TestLadoCompletionConditions(t *testing.T) {
	plan := completionPlan()
	whole := []string{"W1", "S1", "S2", "S3", "A1", "T1", "T2"}
	for name, tc := range map[string]struct {
		role, part string
		want       []string
	}{
		"single":       {LadoRoleSingle, "", whole},
		"integration":  {LadoRoleIntegration, "", whole},
		"a part":       {LadoRolePart, "core", []string{"W1", "S1", "S2"}},
		"another part": {LadoRolePart, "loop", []string{"W1", "S3"}},
	} {
		got, err := LadoCompletionConditions(plan, tc.role, tc.part)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if ids := completionIDs(got); !slices.Equal(ids, tc.want) {
			t.Errorf("%s: ids = %v, want %v", name, ids, tc.want)
		}
		for _, c := range got {
			if !ValidLadoCompletionConditionID(c.ID) || c.Text == "" {
				t.Errorf("%s: condition %+v", name, c)
			}
		}
	}
	got, _ := LadoCompletionConditions(plan, LadoRoleSingle, "")
	if got[0].Kind != LadoCompletionConditionCommit || got[2].Text != "store" || got[2].Kind != LadoCompletionConditionStep ||
		got[4].Kind != LadoCompletionConditionAcceptance || got[6].Kind != LadoCompletionConditionTest || got[6].Text != "npm run lint" {
		t.Errorf("conditions = %+v", got)
	}
	for name, tc := range map[string]struct{ role, part string }{
		"a merge worker":   {LadoRoleMerge, "core"},
		"a resolve worker": {LadoRoleMerge, ""},
		"an unknown part":  {LadoRolePart, "nope"},
		"an unknown role":  {"design", ""},
	} {
		if _, err := LadoCompletionConditions(plan, tc.role, tc.part); !errors.Is(err, ErrLadoCompletionNotJudged) {
			t.Errorf("%s: %v, want ErrLadoCompletionNotJudged", name, err)
		}
	}
	bad := plan
	bad.Parts = []LadoPlanPart{{ID: "core", Steps: []int{9}}}
	if _, err := LadoCompletionConditions(bad, LadoRolePart, "core"); !errors.Is(err, ErrLadoCompletionNotJudged) {
		t.Errorf("a part step out of range: %v", err)
	}
	for _, id := range []string{"W2", "S0", "X1", "s1", "S12345", ""} {
		if ValidLadoCompletionConditionID(id) {
			t.Errorf("%q is a condition id", id)
		}
	}
}

func completionInput() LadoCompletionCheckInput {
	return LadoCompletionCheckInput{
		ID: "lado-completion-1", TaskID: "lado-task-1", ExecutionSessionID: "s1", ReportID: "r1",
		ReportedAt: completionT0, Mode: LadoCompletionEnforce, Role: LadoRoleSingle, Plan: completionPlan(),
		Heads: map[string]string{"": completionSHA1}, Now: completionT0.Add(time.Second),
	}
}

func TestNewLadoCompletionCheck(t *testing.T) {
	in := completionInput()
	in.Dirty = []string{"b.go", "a.go", "b.go"}
	in.PartID = "core"
	c, err := NewLadoCompletionCheck(in)
	if err != nil {
		t.Fatal(err)
	}
	if c.State != LadoCompletionWaiting || c.Mode != LadoCompletionEnforce || c.PartID != "" || c.Heads[""] != completionSHA1 ||
		!slices.Equal(c.Dirty, []string{"a.go", "b.go"}) || len(c.Conditions) != 7 || c.Missing == nil || c.JudgeSessions == nil ||
		!c.CreatedAt.Equal(in.Now) {
		t.Fatalf("check = %+v", c)
	}
	in.Heads[""] = completionSHA2
	if c.Heads[""] != completionSHA1 {
		t.Error("the check shares the caller's heads map")
	}

	part := completionInput()
	part.Role, part.PartID, part.Mode = LadoRolePart, "loop", LadoCompletionObserve
	part.Heads = map[string]string{"back": completionSHA1, "front": strings.Repeat("a", 64)}
	part.Dirty = make([]string, LadoCompletionMaxDirty+5)
	for i := range part.Dirty {
		part.Dirty[i] = strings.Repeat("x", i+1)
	}
	c, err = NewLadoCompletionCheck(part)
	if err != nil {
		t.Fatal(err)
	}
	if c.PartID != "loop" || !slices.Equal(completionIDs(c.Conditions), []string{"W1", "S3"}) || len(c.Dirty) != LadoCompletionMaxDirty || len(c.Heads) != 2 {
		t.Errorf("part check = %+v", c)
	}

	for name, mutate := range map[string]func(*LadoCompletionCheckInput){
		"no id":            func(in *LadoCompletionCheckInput) { in.ID = "" },
		"an id with slash": func(in *LadoCompletionCheckInput) { in.ID = "a/b" },
		"no task":          func(in *LadoCompletionCheckInput) { in.TaskID = "" },
		"no session":       func(in *LadoCompletionCheckInput) { in.ExecutionSessionID = "" },
		"no report":        func(in *LadoCompletionCheckInput) { in.ReportID = " " },
		"mode off":         func(in *LadoCompletionCheckInput) { in.Mode = LadoCompletionOff },
		"no head":          func(in *LadoCompletionCheckInput) { in.Heads = nil },
		"a short head":     func(in *LadoCompletionCheckInput) { in.Heads = map[string]string{"": "abc"} },
		"a merge worker":   func(in *LadoCompletionCheckInput) { in.Role = LadoRoleMerge },
	} {
		in := completionInput()
		mutate(&in)
		if _, err := NewLadoCompletionCheck(in); !errors.Is(err, ErrLadoCompletionCheckInvalid) {
			t.Errorf("%s: %v, want ErrLadoCompletionCheckInvalid", name, err)
		}
	}
}

func TestLadoCompletionVerdict(t *testing.T) {
	conditions, _ := LadoCompletionConditions(completionPlan(), LadoRoleSingle, "")
	v, err := ParseLadoCompletionVerdict([]byte(`{"result":"incomplete","summary":" half done ",
		"missing":[{"id":"T1","reason":"not run"},{"id":"S2","reason":" no store "}]}`), conditions)
	if err != nil {
		t.Fatal(err)
	}
	if v.Summary != "half done" || len(v.Missing) != 2 || v.Missing[0].ID != "S2" || v.Missing[0].Reason != "no store" || v.Missing[1].ID != "T1" {
		t.Errorf("verdict = %+v, want trimmed, missing in condition order", v)
	}
	if _, err := ParseLadoCompletionVerdict([]byte(`{"result":"complete","summary":"all there","missing":[]}`), conditions); err != nil {
		t.Errorf("a complete verdict: %v", err)
	}
	long := strings.Repeat("가", LadoCompletionVerdictSummaryMaxRunes+1)
	for name, content := range map[string]string{
		"not JSON":              `result: complete`,
		"an unknown field":      `{"result":"complete","summary":"x","missing":[],"score":1}`,
		"two objects":           `{"result":"complete","summary":"x"} {}`,
		"an unknown result":     `{"result":"done","summary":"x"}`,
		"no summary":            `{"result":"complete","summary":"  "}`,
		"a long summary":        `{"result":"complete","summary":"` + long + `"}`,
		"a control character":   `{"result":"complete","summary":"a\u0007b"}`,
		"complete with missing": `{"result":"complete","summary":"x","missing":[{"id":"S1","reason":"y"}]}`,
		"incomplete without":    `{"result":"incomplete","summary":"x","missing":[]}`,
		"an unknown id":         `{"result":"incomplete","summary":"x","missing":[{"id":"S9","reason":"y"}]}`,
		"an id twice":           `{"result":"incomplete","summary":"x","missing":[{"id":"S1","reason":"y"},{"id":"S1","reason":"z"}]}`,
		"no reason":             `{"result":"incomplete","summary":"x","missing":[{"id":"S1","reason":""}]}`,
		"a long reason":         `{"result":"incomplete","summary":"x","missing":[{"id":"S1","reason":"` + strings.Repeat("r", LadoCompletionVerdictReasonMaxRunes+1) + `"}]}`,
		"too large":             `{"result":"complete","summary":"` + strings.Repeat("s", LadoCompletionVerdictMaxBytes) + `"}`,
		"invalid UTF-8":         "{\"result\":\"complete\",\"summary\":\"\xff\"}",
	} {
		if _, err := ParseLadoCompletionVerdict([]byte(content), conditions); !errors.Is(err, ErrLadoCompletionVerdictInvalid) {
			t.Errorf("%s: %v, want ErrLadoCompletionVerdictInvalid", name, err)
		}
	}
}

// completionCheck is a check of report at minute, in state with result and
// missing ids.
func completionCheck(id string, minute int, mode LadoCompletionMode, report string, state LadoCompletionState, missing ...string) LadoCompletionCheck {
	c := LadoCompletionCheck{
		ID: LadoCompletionCheckID(id), ExecutionSessionID: "s1", ReportID: report, Mode: mode, State: state,
		Heads: map[string]string{"": completionSHA1}, CreatedAt: completionT0.Add(time.Duration(minute) * time.Minute),
	}
	switch state {
	case LadoCompletionComplete:
		c.Result = LadoCompletionResultComplete
	case LadoCompletionIncomplete, LadoCompletionEscalated:
		c.Result = LadoCompletionResultIncomplete
	}
	for _, m := range missing {
		c.Missing = append(c.Missing, LadoCompletionMissing{ID: m, Reason: "missing"})
	}
	return c
}

func TestLadoCompletionEscalationOf(t *testing.T) {
	e, o := LadoCompletionEnforce, LadoCompletionObserve
	inc := LadoCompletionIncomplete
	for name, tc := range map[string]struct {
		checks    []LadoCompletionCheck
		maxChecks int
		want      LadoCompletionEscalation
	}{
		"one incomplete": {[]LadoCompletionCheck{completionCheck("c1", 1, e, "r1", inc, "S1")}, 5, ""},
		"the same reason three times": {[]LadoCompletionCheck{
			completionCheck("c1", 1, e, "r1", inc, "S1", "S2"),
			completionCheck("c2", 2, e, "r2", inc, "S2", "S1"),
			completionCheck("c3", 3, e, "r3", inc, "S1", "S2"),
		}, 5, LadoCompletionSameReason},
		"other reasons": {[]LadoCompletionCheck{
			completionCheck("c1", 1, e, "r1", inc, "S1"),
			completionCheck("c2", 2, e, "r2", inc, "S2"),
			completionCheck("c3", 3, e, "r3", inc, "S1"),
		}, 5, ""},
		"a complete between": {[]LadoCompletionCheck{
			completionCheck("c1", 1, e, "r1", inc, "S1"),
			completionCheck("c2", 2, e, "r2", LadoCompletionComplete),
			completionCheck("c3", 3, e, "r3", inc, "S1"),
			completionCheck("c4", 4, e, "r4", inc, "S1"),
		}, 5, ""},
		"max checks": {[]LadoCompletionCheck{
			completionCheck("c1", 1, e, "r1", inc, "S1"),
			completionCheck("c2", 2, e, "r2", inc, "S2"),
		}, 2, LadoCompletionMaxChecksReached},
		"the window starts after the newest escalation": {[]LadoCompletionCheck{
			completionCheck("c1", 1, e, "r1", inc, "S1"),
			completionCheck("c2", 2, e, "r2", inc, "S1"),
			completionCheck("c3", 3, e, "r3", LadoCompletionEscalated, "S1"),
			completionCheck("c4", 4, e, "r4", inc, "S1"),
			completionCheck("c5", 5, e, "r5", inc, "S1"),
		}, 3, ""},
		"after an escalation, the limit counts again": {[]LadoCompletionCheck{
			completionCheck("c1", 1, e, "r1", LadoCompletionEscalated, "S1"),
			completionCheck("c2", 2, e, "r2", inc, "S1"),
			completionCheck("c3", 3, e, "r3", inc, "S2"),
		}, 2, LadoCompletionMaxChecksReached},
		"observe checks do not count": {[]LadoCompletionCheck{
			completionCheck("c1", 1, o, "r1", inc, "S1"),
			completionCheck("c2", 2, o, "r2", inc, "S1"),
			completionCheck("c3", 3, e, "r3", inc, "S1"),
		}, 5, ""},
		"a complete newest": {[]LadoCompletionCheck{
			completionCheck("c1", 1, e, "r1", inc, "S1"),
			completionCheck("c2", 2, e, "r2", LadoCompletionComplete),
		}, 2, ""},
		"a waiting newest": {[]LadoCompletionCheck{
			completionCheck("c1", 1, e, "r1", inc, "S1"),
			completionCheck("c2", 2, e, "r2", inc, "S1"),
			completionCheck("c3", 3, e, "r3", LadoCompletionWaiting),
		}, 2, ""},
		"none": {nil, 5, ""},
	} {
		// The order of the input does not matter.
		checks := slices.Clone(tc.checks)
		slices.Reverse(checks)
		if got := LadoCompletionEscalationOf(checks, tc.maxChecks); got != tc.want {
			t.Errorf("%s = %q, want %q", name, got, tc.want)
		}
	}
	checks := []LadoCompletionCheck{
		completionCheck("c1", 1, e, "r1", LadoCompletionEscalated),
		completionCheck("c2", 2, e, "r2", inc),
		completionCheck("c3", 3, e, "r3", LadoCompletionEscalated),
	}
	if got := LadoCompletionEscalationCount(checks); got != 2 {
		t.Errorf("escalations = %d, want 2", got)
	}
	if LadoCompletionSessionAccepted(checks) {
		t.Error("a session without an accepted check is accepted")
	}
}

func TestLadoCompletionGateOf(t *testing.T) {
	e, o := LadoCompletionEnforce, LadoCompletionObserve
	done := func(report string) LadoCompletionDone { return LadoCompletionDone{ReportID: report, At: completionT0} }
	headFails := func(map[string]string) bool { return false }
	type want struct {
		outcome           LadoCompletionGateOutcome
		code              string
		check             LadoCompletionCheckID
		applies, released bool
		accepted          bool
	}
	for name, tc := range map[string]struct {
		checks   []LadoCompletionCheck
		done     LadoCompletionDone
		enforced bool
		headOK   func(map[string]string) bool
		want     want
	}{
		"no done yet": {nil, LadoCompletionDone{}, true, nil,
			want{LadoCompletionGateWait, LadoCodeCompletionPending, "", true, false, false}},
		"a done without its check yet": {[]LadoCompletionCheck{completionCheck("c1", 1, e, "r1", LadoCompletionComplete)}, done("r2"), true, nil,
			want{LadoCompletionGateWait, LadoCodeCompletionPending, "c1", true, false, false}},
		"waiting": {[]LadoCompletionCheck{completionCheck("c1", 1, e, "r1", LadoCompletionWaiting)}, done("r1"), true, nil,
			want{LadoCompletionGateWait, LadoCodeCompletionPending, "c1", true, false, false}},
		"judging": {[]LadoCompletionCheck{completionCheck("c1", 1, e, "r1", LadoCompletionJudging)}, done("r1"), true, nil,
			want{LadoCompletionGateWait, LadoCodeCompletionPending, "c1", true, false, false}},
		"complete": {[]LadoCompletionCheck{
			completionCheck("c1", 1, e, "r1", LadoCompletionIncomplete, "S1"),
			completionCheck("c2", 2, e, "r2", LadoCompletionComplete),
		}, done("r2"), true, nil, want{LadoCompletionGatePass, "", "c2", true, false, false}},
		"complete but stale": {[]LadoCompletionCheck{completionCheck("c1", 1, e, "r1", LadoCompletionComplete)}, done("r1"), true, headFails,
			want{LadoCompletionGateWait, LadoCodeCompletionStale, "c1", true, false, false}},
		"incomplete": {[]LadoCompletionCheck{completionCheck("c1", 1, e, "r1", LadoCompletionIncomplete, "S1")}, done("r1"), true, nil,
			want{LadoCompletionGateWait, LadoCodeCompletionIncomplete, "c1", true, false, false}},
		"judge failed waits": {[]LadoCompletionCheck{completionCheck("c1", 1, e, "r1", LadoCompletionJudgeFailed)}, done("r1"), true, nil,
			want{LadoCompletionGateWait, LadoCodeCompletionPending, "c1", true, false, false}},
		"escalated": {[]LadoCompletionCheck{completionCheck("c1", 1, e, "r1", LadoCompletionEscalated, "S1")}, done("r1"), true, nil,
			want{LadoCompletionGateEscalated, LadoCodeCompletionEscalated, "c1", true, false, false}},
		"a new done after an escalation waits": {[]LadoCompletionCheck{
			completionCheck("c1", 1, e, "r1", LadoCompletionEscalated, "S1"),
			completionCheck("c2", 2, e, "r2", LadoCompletionWaiting),
		}, done("r2"), true, nil, want{LadoCompletionGateWait, LadoCodeCompletionPending, "c2", true, false, false}},
		"a new done after an escalation passes once complete": {[]LadoCompletionCheck{
			completionCheck("c1", 1, e, "r1", LadoCompletionEscalated, "S1"),
			completionCheck("c2", 2, e, "r2", LadoCompletionComplete),
		}, done("r2"), true, nil, want{LadoCompletionGatePass, "", "c2", true, false, false}},
		"accepted passes even with a newer done": {[]LadoCompletionCheck{
			completionCheck("c1", 1, e, "r1", LadoCompletionAccepted, "S1"),
		}, done("r9"), true, headFails, want{LadoCompletionGatePass, "", "c1", true, false, true}},

		// The mode was lowered, or enforce restarted after the run began.
		"released: escalated passes as released": {[]LadoCompletionCheck{completionCheck("c1", 1, e, "r1", LadoCompletionEscalated, "S1")}, done("r1"), false, nil,
			want{LadoCompletionGatePass, LadoCodeCompletionReleased, "c1", true, true, false}},
		"released: incomplete passes as released": {[]LadoCompletionCheck{completionCheck("c1", 1, e, "r1", LadoCompletionIncomplete, "S1")}, done("r1"), false, nil,
			want{LadoCompletionGatePass, LadoCodeCompletionReleased, "c1", true, true, false}},
		"released: a complete run keeps its pass": {[]LadoCompletionCheck{completionCheck("c1", 1, e, "r1", LadoCompletionComplete)}, done("r1"), false, nil,
			want{LadoCompletionGatePass, "", "c1", true, false, false}},
		"released: a newer observe check does not undo the release": {[]LadoCompletionCheck{
			completionCheck("c1", 1, e, "r1", LadoCompletionEscalated, "S1"),
			completionCheck("c2", 2, o, "r2", LadoCompletionWaiting),
		}, done("r2"), false, nil, want{LadoCompletionGatePass, LadoCodeCompletionReleased, "c2", true, true, false}},

		// Observe: no gate.
		"observe checks only": {[]LadoCompletionCheck{completionCheck("c1", 1, o, "r1", LadoCompletionIncomplete, "S1")}, done("r1"), false, nil,
			want{LadoCompletionGatePass, "", "", false, false, false}},
		"no checks, not enforced": {nil, done("r1"), false, nil,
			want{LadoCompletionGatePass, "", "", false, false, false}},
	} {
		got := LadoCompletionGateOf(tc.checks, tc.done, tc.enforced, tc.headOK)
		if got.Outcome != tc.want.outcome || got.Code != tc.want.code || got.Check.ID != tc.want.check ||
			got.HasCheck != (tc.want.check != "") || got.Applies != tc.want.applies || got.Released != tc.want.released ||
			got.Accepted != tc.want.accepted {
			t.Errorf("%s = %+v, want %+v", name, got, tc.want)
		}
	}
}

// Both switch directions: a run that started before enforce stays observe
// (no gate), and an enforce run whose mode is lowered is released.
func TestLadoCompletionGateAcrossModeChanges(t *testing.T) {
	observe := LadoCompletionSettings{Mode: LadoCompletionObserve, MaxChecks: 5, ModeSince: completionT0}
	run := LadoExecution{StartedAt: completionT0.Add(time.Hour)}

	// observe → enforce after the run began: its checks stay observe.
	enforce := observe.Change(LadoCompletionSettings{Mode: LadoCompletionEnforce, MaxChecks: 5}, completionT0.Add(2*time.Hour))
	mode := LadoCompletionCheckMode(enforce, run, false)
	if mode != LadoCompletionObserve {
		t.Fatalf("a run begun before enforce gets %q checks", mode)
	}
	checks := []LadoCompletionCheck{completionCheck("c1", 1, mode, "r1", LadoCompletionIncomplete, "S1")}
	if g := LadoCompletionGateOf(checks, LadoCompletionDone{ReportID: "r1"}, LadoCompletionEnforced(enforce, run, false), nil); g.Applies || g.Outcome != LadoCompletionGatePass {
		t.Errorf("a run begun before enforce is gated: %+v", g)
	}

	// enforce → observe while an enforce run is escalated: released.
	enforceRun := LadoExecution{StartedAt: completionT0.Add(3 * time.Hour)}
	if LadoCompletionCheckMode(enforce, enforceRun, false) != LadoCompletionEnforce {
		t.Fatal("a run begun under enforce is not enforced")
	}
	checks = []LadoCompletionCheck{completionCheck("c1", 1, LadoCompletionEnforce, "r1", LadoCompletionEscalated, "S1")}
	done := LadoCompletionDone{ReportID: "r1"}
	if g := LadoCompletionGateOf(checks, done, LadoCompletionEnforced(enforce, enforceRun, false), nil); g.Outcome != LadoCompletionGateEscalated {
		t.Errorf("an escalated enforce run = %+v", g)
	}
	for name, lowered := range map[string]LadoCompletionSettings{
		"observe": enforce.Change(LadoCompletionSettings{Mode: LadoCompletionObserve, MaxChecks: 5}, completionT0.Add(4*time.Hour)),
		"off":     enforce.Change(LadoCompletionSettings{Mode: LadoCompletionOff, MaxChecks: 5}, completionT0.Add(4*time.Hour)),
		"enforce again": enforce.Change(LadoCompletionSettings{Mode: LadoCompletionObserve, MaxChecks: 5}, completionT0.Add(4*time.Hour)).
			Change(LadoCompletionSettings{Mode: LadoCompletionEnforce, MaxChecks: 5}, completionT0.Add(5*time.Hour)),
	} {
		g := LadoCompletionGateOf(checks, done, LadoCompletionEnforced(lowered, enforceRun, false), nil)
		if g.Outcome != LadoCompletionGatePass || !g.Released || g.Code != LadoCodeCompletionReleased {
			t.Errorf("%s: %+v, want a released pass", name, g)
		}
	}
}

func TestLadoCompletionGateVerifyItem(t *testing.T) {
	check := completionCheck("c1", 1, LadoCompletionEnforce, "r1", LadoCompletionEscalated, "S2", "S1")
	check.Escalation = LadoCompletionSameReason
	for name, tc := range map[string]struct {
		gate    LadoCompletionGate
		outcome LadoVerifyOutcome
		code    string
	}{
		"pass":      {LadoCompletionGate{Outcome: LadoCompletionGatePass, Check: check, HasCheck: true}, LadoVerifyPass, ""},
		"released":  {LadoCompletionGate{Outcome: LadoCompletionGatePass, Code: LadoCodeCompletionReleased, Check: check, HasCheck: true}, LadoVerifyPass, LadoCodeCompletionReleased},
		"pending":   {LadoCompletionGate{Outcome: LadoCompletionGateWait, Code: LadoCodeCompletionPending}, LadoVerifyWait, LadoCodeCompletionPending},
		"stale":     {LadoCompletionGate{Outcome: LadoCompletionGateWait, Code: LadoCodeCompletionStale, Check: check, HasCheck: true}, LadoVerifyWait, LadoCodeCompletionStale},
		"escalated": {LadoCompletionGate{Outcome: LadoCompletionGateEscalated, Code: LadoCodeCompletionEscalated, Check: check, HasCheck: true}, LadoVerifyFail, LadoCodeCompletionEscalated},
	} {
		item, err := tc.gate.VerifyItem()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if item.Kind != LadoVerifyCompletion || item.Outcome != tc.outcome || item.Code != tc.code {
			t.Errorf("%s = %+v", name, item)
		}
		var details LadoCompletionDetails
		if err := json.Unmarshal(item.Details, &details); err != nil {
			t.Fatal(err)
		}
		if tc.gate.HasCheck && (details.CheckID != "c1" || details.Escalation != LadoCompletionSameReason || !slices.Equal(details.Missing, []string{"S1", "S2"})) {
			t.Errorf("%s details = %+v", name, details)
		}
		if !tc.gate.HasCheck && (details.CheckID != "" || details.Missing == nil) {
			t.Errorf("%s details without a check = %s", name, item.Details)
		}
	}
	if _, err := (LadoCompletionGate{Outcome: "maybe"}).VerifyItem(); err == nil {
		t.Error("an unknown outcome made an item")
	}
	if !LadoVerifyKnownKind(LadoVerifyCompletion) || slices.Contains(LadoVerifyKinds(), LadoVerifyCompletion) {
		t.Error("completion is not an optional known kind")
	}
	// A record with the item hashes differently from one without, which
	// is why only enforce sessions get it.
	without := LadoVerification{PRURL: "u", HeadSHA: completionSHA1}
	item, _ := LadoCompletionGate{Outcome: LadoCompletionGatePass}.VerifyItem()
	with := without
	with.Items = []LadoVerifyItem{item}
	a, _ := without.SHA256()
	b, _ := with.SHA256()
	if a == b {
		t.Error("the completion item does not change the record's hash")
	}
}

func TestLadoJudgeClientRequestID(t *testing.T) {
	id := LadoJudgeClientRequestID("lado-completion-abc", 2)
	if id != "lado:judge/lado-completion-abc/2" {
		t.Fatalf("id = %q", id)
	}
	check, attempt, ok := ParseLadoJudgeClientRequestID(id)
	if !ok || check != "lado-completion-abc" || attempt != 2 {
		t.Fatalf("parse = %q %d %v", check, attempt, ok)
	}
	if !IsLadoJudgeClientRequestID(id) || !IsLadoReadOnlyClientRequestID(id) {
		t.Error("a judge id is not a read-only LADO session")
	}
	for _, s := range []string{id, "lado:judge/x/1", "lado:judge/x/integration/1", "lado:judge/"} {
		if r, ok := ParseLadoRunClientRequestID(s); ok {
			t.Errorf("%q reads as the execution %+v", s, r)
		}
	}
	for _, s := range []string{"lado:judge/x", "lado:judge/x/0", "lado:judge/x/01", "lado:judge/a/b/1", "lado:judge//1", "lado:garden/p/r/1", "lado:judge/x/one"} {
		if IsLadoJudgeClientRequestID(s) {
			t.Errorf("%q is a judge id", s)
		}
	}
	// Executions still parse.
	if r, ok := ParseLadoRunClientRequestID(LadoRunClientRequestID(LadoRunRequest{Entry: "e", Role: LadoRolePart, Part: "judge", Attempt: 1})); !ok || r.Part != "judge" {
		t.Errorf("a part named judge = %+v %v", r, ok)
	}
	hash := LadoCompletionJudgeHash(id)
	if len(hash) != 64 || hash == LadoGardenerHash(id) || hash == LadoPlanWorkerHash(id) || hash == LadoCompletionJudgeHash(LadoJudgeClientRequestID("lado-completion-abc", 3)) {
		t.Errorf("hash %q is not the judge's own", hash)
	}
}

func TestLadoCompletionSubmitGrammar(t *testing.T) {
	conditions, _ := LadoCompletionConditions(completionPlan(), LadoRoleSingle, "")
	for _, result := range []LadoCompletionResult{LadoCompletionResultComplete, LadoCompletionResultIncomplete} {
		example := LadoCompletionSubmitExample("lado-completion-abc", result)
		check, ok := LadoCompletionSubmitMatches(example)
		if !ok || check != "lado-completion-abc" {
			t.Fatalf("%s example does not match: %q", result, example)
		}
		lines := strings.Split(example, "\n")
		body := strings.Join(lines[1:len(lines)-1], "\n")
		v, err := ParseLadoCompletionVerdict([]byte(body), conditions)
		if err != nil || v.Result != result {
			t.Errorf("%s example body = %+v, %v", result, v, err)
		}
	}
	head := "ao lado completion submit --check c1 <<'EOF'"
	for name, command := range map[string]string{
		"one line":              head,
		"no delimiter at end":   head + "\n{}\n",
		"the delimiter twice":   head + "\nEOF\n{}\nEOF",
		"an unquoted delimiter": "ao lado completion submit --check c1 <<EOF\n{}\nEOF",
		"a carriage return":     head + "\n{}\r\nEOF",
		"a slash in the id":     "ao lado completion submit --check a/b <<'EOF'\n{}\nEOF",
		"a chained command":     "ao lado completion submit --check c1 && rm -rf . <<'EOF'\n{}\nEOF",
		"another flag":          "ao lado completion submit --check c1 --force <<'EOF'\n{}\nEOF",
		"no check":              "ao lado completion submit <<'EOF'\n{}\nEOF",
	} {
		if _, ok := LadoCompletionSubmitMatches(command); ok {
			t.Errorf("%s matches: %q", name, command)
		}
	}
	if _, ok := LadoCompletionSubmitMatches(head + "\n{\"result\":\"complete\"}\nEOF"); !ok {
		t.Error("any delimiter is not taken")
	}
	if !strings.Contains(LadoCompletionSubmitUsage(), LadoCompletionHeredocDelimiter) {
		t.Error("the usage lacks the delimiter")
	}
}

func TestLadoCompletionStatsOf(t *testing.T) {
	at := func(c LadoCompletionCheck, judge time.Duration, rating LadoCompletionRating) LadoCompletionCheck {
		c.StartedAt = c.CreatedAt
		if c.Result != "" {
			c.JudgedAt = c.CreatedAt.Add(judge)
		}
		c.Rating = rating
		return c
	}
	e := LadoCompletionEnforce
	checks := []LadoCompletionCheck{
		completionCheck("before", -10, e, "r0", LadoCompletionComplete),
		at(completionCheck("c1", 1, e, "r1", LadoCompletionComplete), 2*time.Minute, LadoCompletionAgree),
		at(completionCheck("c2", 2, e, "r2", LadoCompletionIncomplete, "S1"), 4*time.Minute, LadoCompletionAgree),
		at(completionCheck("c3", 3, e, "r3", LadoCompletionEscalated, "S1"), 6*time.Minute, LadoCompletionDisagree),
		at(completionCheck("c4", 4, e, "r4", LadoCompletionIncomplete, "S2"), 10*time.Minute, ""),
		at(completionCheck("c5", 5, e, "r5", LadoCompletionJudging), 0, ""),
		completionCheck("after", 60, e, "r6", LadoCompletionComplete),
	}
	costs := map[LadoCompletionCheckID]int64{"c1": 100, "c2": 300, "before": 1000, "c5": 200}
	stats := LadoCompletionStatsOf(completionT0, completionT0.Add(30*time.Minute), checks, costs)
	if stats.Checks != 5 || stats.Judged != 4 || stats.Complete != 1 || stats.Incomplete != 3 ||
		stats.ByState[LadoCompletionEscalated] != 1 || stats.ByState[LadoCompletionJudging] != 1 ||
		stats.Agree != 2 || stats.Disagree != 1 || stats.IncompleteAgree != 1 || stats.IncompleteDisagree != 1 || stats.IncompleteUnrated != 1 {
		t.Errorf("counts = %+v", stats)
	}
	if stats.JudgeMedian != 5*time.Minute || stats.JudgeMax != 10*time.Minute {
		t.Errorf("judge times = %v %v, want 5m 10m", stats.JudgeMedian, stats.JudgeMax)
	}
	if stats.CostNanos != 600 || stats.PricedChecks != 3 || stats.CostAverageNanos != 200 {
		t.Errorf("cost = %d over %d, mean %d", stats.CostNanos, stats.PricedChecks, stats.CostAverageNanos)
	}
	empty := LadoCompletionStatsOf(completionT0, time.Time{}, nil, nil)
	if empty.Checks != 0 || empty.ByState == nil || empty.CostAverageNanos != 0 {
		t.Errorf("empty = %+v", empty)
	}
	if open := LadoCompletionStatsOf(completionT0, time.Time{}, checks, nil); open.Checks != 6 {
		t.Errorf("no end: %d checks, want 6", open.Checks)
	}
}

func TestLadoCompletionLines(t *testing.T) {
	for _, e := range LadoCompletionEscalations {
		if got := LadoCompletionEscalationFromAlertValue(e.AlertValue()); got != e || !e.Valid() {
			t.Errorf("%s round trips to %q", e, got)
		}
	}
	if LadoCompletionEscalationFromAlertValue(0) != "" || LadoCompletionEscalationFromAlertValue(9) != "" {
		t.Error("an unknown alert value names a reason")
	}
	alert := LadoAlert{Kind: LadoAlertCompletionEscalated, SessionID: "s1", Level: 1, Value: LadoCompletionSameReason.AlertValue()}
	if !alert.Kind.Valid() {
		t.Fatal("completion_escalated is not a known alert")
	}
	if got := alert.Line(122); got != "LADO 알림: #122 실행 s1 의 완료 판정이 멈춤(같은 이유 3번) — 받아들이거나 직접 확인하세요" {
		t.Errorf("Korean line = %q", got)
	}
	if got := alert.LineIn(LadoResponseLanguage("en"), 122); !strings.Contains(got, "the same reason 3 times") || !strings.HasPrefix(got, LadoNoticePrefix) {
		t.Errorf("English line = %q", got)
	}
	notice := LadoNoticeCompletionObservedIn(LadoResponseLanguageKorean, 12, 3)
	if !strings.Contains(notice, "14일") || !strings.Contains(notice, "판정 12건") || !strings.Contains(notice, "incomplete 3건") ||
		!strings.Contains(notice, "Settings › Runs") || strings.HasSuffix(notice, "…") {
		t.Errorf("notice = %q", notice)
	}
	if notice := LadoNoticeCompletionObservedIn(LadoResponseLanguage("en"), 12, 3); !strings.Contains(notice, "14 days") || strings.HasSuffix(notice, "…") {
		t.Errorf("English notice = %q", notice)
	}
	if !slices.Contains(LadoUsageSessionRoles, LadoSessionJudge) || slices.Contains(LadoSessionRoles, LadoSessionJudge) || LadoSessionJudge.Valid() {
		t.Error("judge is not a usage-only role")
	}
	for _, s := range LadoCompletionStates {
		if !s.Valid() {
			t.Errorf("%s is not valid", s)
		}
	}
	if LadoCompletionRating("").Valid() || !LadoCompletionAgree.Valid() || !LadoCompletionDisagree.Valid() {
		t.Error("rating validity")
	}
	if LadoPresenceCompletionAccept != "completion.accept" || LadoPresenceCompletionSettings != "completion.settings" {
		t.Error("presence actions")
	}
}
