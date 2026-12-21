package domain

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestLadoRoutineCategoriesValid(t *testing.T) {
	for _, c := range []LadoRoutineCategory{"ao_self", "read", "build_test", "artifact_write", "extra"} {
		if !c.Valid() {
			t.Errorf("%q should be valid", c)
		}
	}
	for _, c := range []LadoRoutineCategory{"", "write", "AO_SELF"} {
		if c.Valid() {
			t.Errorf("%q should not be valid", c)
		}
	}
	if LadoRoutineEnv != "AO_LADO_ROUTINE" {
		t.Fatalf("LadoRoutineEnv = %q", LadoRoutineEnv)
	}
	if LadoAutoApprovalRetention.Hours() != 30*24 {
		t.Fatalf("retention = %v", LadoAutoApprovalRetention)
	}
}

func TestLadoRoutineSettingsValidate(t *testing.T) {
	ok := LadoRoutineSettings{ExtraCommands: []string{"./gradlew test", "pytest", "ruff check", "make lint", "python3 scripts/check.py"}}
	if problems := ok.Validate(); len(problems) != 0 {
		t.Fatalf("valid settings refused: %+v", problems)
	}
	if problems := (LadoRoutineSettings{}).Validate(); len(problems) != 0 {
		t.Fatalf("default settings refused: %+v", problems)
	}

	cases := []struct {
		command string
		reason  string
	}{
		{"", LadoAllowanceProblemEmpty},
		{"bash -c", LadoAllowanceProblemDenied},
		{"git push", LadoAllowanceProblemDenied},
		{"ao send", LadoAllowanceProblemDenied},
		{"curl", LadoAllowanceProblemDenied},
		{"rm -rf", LadoAllowanceProblemDenied},
		{"sed", LadoAllowanceProblemDenied},
		{"python3 -c", LadoAllowanceProblemInterpreter},
		{"node", LadoAllowanceProblemInterpreter},
		{"make  lint", LadoAllowanceProblemSpacing},
		{"make lint;", LadoAllowanceProblemCharacters},
		{"pytest $(x)", LadoAllowanceProblemCharacters},
		{"-x", LadoAllowanceProblemCharacters},
		{strings.Repeat("a", LadoAllowanceCommandMaxLen+1), LadoAllowanceProblemTooLong},
	}
	for _, c := range cases {
		problems := LadoRoutineSettings{ExtraCommands: []string{c.command}}.Validate()
		if len(problems) != 1 || problems[0].Index != 0 || problems[0].Field != "value" || problems[0].Reason != c.reason {
			t.Errorf("%q: problems %+v, want %s", c.command, problems, c.reason)
		}
	}

	dup := LadoRoutineSettings{ExtraCommands: []string{"pytest", "pytest"}}.Validate()
	if len(dup) != 1 || dup[0].Index != 1 || dup[0].Reason != LadoAllowanceProblemDuplicate {
		t.Fatalf("duplicate: %+v", dup)
	}

	many := make([]string, LadoRoutineMaxExtraCommands+1)
	for i := range many {
		many[i] = "make target" + strconv.Itoa(i)
	}
	tooMany := LadoRoutineSettings{ExtraCommands: many}.Validate()
	if len(tooMany) != 1 || tooMany[0].Index != -1 || tooMany[0].Reason != LadoAllowanceProblemTooMany {
		t.Fatalf("too many: %+v", tooMany)
	}
	if problems := (LadoRoutineSettings{ExtraCommands: many[:LadoRoutineMaxExtraCommands]}).Validate(); len(problems) != 0 {
		t.Fatalf("%d commands refused: %+v", LadoRoutineMaxExtraCommands, problems)
	}
}

func TestLadoRoutineSettingsJSONAndSHA256(t *testing.T) {
	if got := (LadoRoutineSettings{}).JSON(); got != `{"disabled":false,"extraCommands":[]}` {
		t.Fatalf("default JSON = %s", got)
	}
	if (LadoRoutineSettings{}).SHA256() != (LadoRoutineSettings{ExtraCommands: []string{}}).SHA256() {
		t.Fatal("nil and empty extra commands should hash the same")
	}
	a := LadoRoutineSettings{ExtraCommands: []string{"pytest", "ruff check"}}
	b := LadoRoutineSettings{ExtraCommands: []string{"ruff check", "pytest"}}
	if a.SHA256() == b.SHA256() {
		t.Fatal("order should change the hash")
	}
	if a.SHA256() == (LadoRoutineSettings{Disabled: true, ExtraCommands: a.ExtraCommands}).SHA256() {
		t.Fatal("disabled should change the hash")
	}
	if len(a.SHA256()) != 64 {
		t.Fatalf("sha256 = %q", a.SHA256())
	}
	if got := LadoRoutineSettingsSubject("p1", a); got != "project=p1;sha256="+a.SHA256() {
		t.Fatalf("subject = %q", got)
	}
}

func TestLadoRoutineSettingsWidens(t *testing.T) {
	on := LadoRoutineSettings{}
	off := LadoRoutineSettings{Disabled: true}
	one := LadoRoutineSettings{ExtraCommands: []string{"pytest"}}
	two := LadoRoutineSettings{ExtraCommands: []string{"pytest", "ruff check"}}
	cases := []struct {
		name       string
		prev, next LadoRoutineSettings
		want       bool
	}{
		{"turn on", off, on, true},
		{"turn on with commands", off, one, true},
		{"turn off", on, off, false},
		{"turn off and add", one, LadoRoutineSettings{Disabled: true, ExtraCommands: two.ExtraCommands}, false},
		{"add a command", one, two, true},
		{"remove a command", two, one, false},
		{"reorder", two, LadoRoutineSettings{ExtraCommands: []string{"ruff check", "pytest"}}, false},
		{"replace a command", one, LadoRoutineSettings{ExtraCommands: []string{"make lint"}}, true},
		{"no change", one, one, false},
	}
	for _, c := range cases {
		if got := c.next.Widens(c.prev); got != c.want {
			t.Errorf("%s: Widens = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestClipLadoAutoApprovalCommand(t *testing.T) {
	short := "ao report --done"
	if ClipLadoAutoApprovalCommand(short) != short {
		t.Fatal("short command changed")
	}
	exact := strings.Repeat("a", LadoAutoApprovalCommandMaxLen)
	if ClipLadoAutoApprovalCommand(exact) != exact {
		t.Fatal("command at the cap changed")
	}
	long := strings.Repeat("a", LadoAutoApprovalCommandMaxLen-1) + "한글"
	got := ClipLadoAutoApprovalCommand(long)
	if len(got) > LadoAutoApprovalCommandMaxLen || !utf8.ValidString(got) {
		t.Fatalf("clipped to %d bytes, valid=%v", len(got), utf8.ValidString(got))
	}
	if got != strings.Repeat("a", LadoAutoApprovalCommandMaxLen-1) {
		t.Fatalf("clip should drop the split character, got %d bytes", len(got))
	}
}

func TestLadoPresenceRoutineSettings(t *testing.T) {
	if LadoPresenceRoutineSettings != "project.routine_settings" {
		t.Fatalf("presence action = %q", LadoPresenceRoutineSettings)
	}
}
