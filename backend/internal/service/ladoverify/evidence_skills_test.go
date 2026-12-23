package ladoverify

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// evidenceSkillsSection is the skills section in the prompt's form.
const evidenceSkillsSection = "skills:\n" +
	"  extra: [verify, \"`/pr-description`\"]\n" +
	"  updates:\n" +
	"    - skill: ao-desktop-dev\n" +
	"      wrong: The app listens on port 3000.\n" +
	"      right: It listens on 3001 (frontend/vite.config.ts).\n" +
	"  candidates:\n" +
	"    - name: log-watch\n" +
	"      covers: how the log watch picks its targets\n"

var evidenceSkillsWant = domain.LadoSkillReport{
	Extra:      []string{"verify", "pr-description"},
	Updates:    []domain.LadoSkillUpdate{{Skill: "ao-desktop-dev", Wrong: "The app listens on port 3000.", Right: "It listens on 3001 (frontend/vite.config.ts)."}},
	Candidates: []domain.LadoSkillCandidate{{Name: "log-watch", Covers: "how the log watch picks its targets"}},
}

// evidenceSkillsWorkspaceSection is the skills section in a workspace
// project's form (#239): repo on each update and candidate, and extra names
// prefixed by their repository where two repositories have the skill.
const evidenceSkillsWorkspaceSection = "skills:\n" +
	"  extra: [back/verify, ./pr-description, ao-desktop-dev]\n" +
	"  updates:\n" +
	"    - repo: back\n" +
	"      skill: verify\n" +
	"      wrong: It runs on port 3000.\n" +
	"      right: It runs on 3001 (back/vite.config.ts).\n" +
	"    - repo: front\n" +
	"      skill: verify\n" +
	"      wrong: It runs on port 3000.\n" +
	"      right: It runs on 3002.\n" +
	"    - skill: ao-desktop-dev\n" +
	"      wrong: w\n" +
	"  candidates:\n" +
	"    - repo: services/app/\n" +
	"      name: log-watch\n" +
	"      covers: how the log watch picks its targets\n" +
	"    - repo: .\n" +
	"      name: log-watch\n" +
	"      covers: how the log watch picks its targets\n"

var evidenceSkillsWorkspaceWant = domain.LadoSkillReport{
	Extra: []string{"back/verify", "./pr-description", "ao-desktop-dev"},
	Updates: []domain.LadoSkillUpdate{
		{Repo: "back", Skill: "verify", Wrong: "It runs on port 3000.", Right: "It runs on 3001 (back/vite.config.ts)."},
		{Repo: "front", Skill: "verify", Wrong: "It runs on port 3000.", Right: "It runs on 3002."},
		{Skill: "ao-desktop-dev", Wrong: "w"},
	},
	Candidates: []domain.LadoSkillCandidate{
		{Repo: "services/app", Name: "log-watch", Covers: "how the log watch picks its targets"},
		{Repo: domain.LadoSkillRepoRoot, Name: "log-watch", Covers: "how the log watch picks its targets"},
	},
}

func TestEvidenceParsesTheSkillsSection(t *testing.T) {
	empty := domain.CleanLadoSkillReport(domain.LadoSkillReport{})
	const criteria = "head: abc1234\ncriteria:\n  - criterion: 1\n    evidence:\n      - check: build\n"
	for _, c := range []struct {
		name    string
		content string
		want    domain.LadoSkillReport
		wantOK  bool
	}{
		{name: "the prompt's form", content: "---\n" + criteria + evidenceSkillsSection + "---\n\n# Evidence\n", want: evidenceSkillsWant, wantOK: true},
		{name: "no section", content: "---\n" + criteria + "---\n", want: empty, wantOK: true},
		{name: "an empty section", content: "---\n" + criteria + "skills:\n---\n", want: empty, wantOK: true},
		{name: "a section with empty lists", content: "---\nskills:\n  extra: []\n  updates: []\n---\n", want: empty, wantOK: true},
		{name: "unknown keys", content: "---\nskills:\n  agents: [x]\n  extra: [verify]\n  updates:\n    - skill: verify\n      wrong: w\n      confidence: high\n---\n",
			want: domain.LadoSkillReport{Extra: []string{"verify"}, Updates: []domain.LadoSkillUpdate{{Skill: "verify", Wrong: "w"}}, Candidates: []domain.LadoSkillCandidate{}}, wantOK: true},
		{name: "criteria of the wrong shape", content: "---\ncriteria: all of them\n" + evidenceSkillsSection + "---\n", want: evidenceSkillsWant, wantOK: true},
		// #239: a workspace report names each entry's repository, and extra
		// a skill as "<repo>/<skill>"; an entry without repo is as before.
		{name: "a workspace report", content: "---\n" + criteria + evidenceSkillsWorkspaceSection + "---\n", want: evidenceSkillsWorkspaceWant, wantOK: true},
		{name: "repo of the wrong shape", content: "---\nskills:\n  updates:\n    - repo: ../back\n      skill: verify\n      wrong: w\n  candidates:\n    - repo: \"`./`\"\n      name: x\n---\n",
			want: domain.LadoSkillReport{Extra: []string{}, Updates: []domain.LadoSkillUpdate{{Skill: "verify", Wrong: "w"}}, Candidates: []domain.LadoSkillCandidate{{Repo: domain.LadoSkillRepoRoot, Name: "x"}}}, wantOK: true},
		{name: "repo that is a list", content: "---\nskills:\n  updates:\n    - repo: [back]\n      skill: verify\n      wrong: w\n---\n"},
		{name: "a section that is text", content: "---\n" + criteria + "skills: verify was read\n---\n"},
		{name: "a section that is a list", content: "---\n" + criteria + "skills:\n  - verify\n---\n"},
		{name: "extra as text", content: "---\nskills:\n  extra: verify\n---\n"},
		{name: "an update that is a list", content: "---\nskills:\n  updates:\n    - [verify, w, r]\n---\n"},
		{name: "a candidate's text that is a mapping", content: "---\nskills:\n  candidates:\n    - name: x\n      covers: {a: b}\n---\n"},
		{name: "broken YAML", content: "---\nskills: [verify\n---\n"},
		{name: "no front matter", content: "# Evidence\n\nskills:\n  extra: [verify]\n"},
		{name: "not text", content: "---\nskills:\n  extra: [\xff]\n---\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, ok := ParseEvidenceSkills([]byte(c.content))
			if ok != c.wantOK {
				t.Fatalf("ParseEvidenceSkills ok = %v, want %v (report %+v)", ok, c.wantOK, got)
			}
			if ok && !reflect.DeepEqual(got, c.want) {
				t.Fatalf("ParseEvidenceSkills = %+v\nwant %+v", got, c.want)
			}
		})
	}

	t.Run("the other sections stay as they are", func(t *testing.T) {
		plain, err := ParseEvidence([]byte("---\n" + criteria + "---\n"))
		if err != nil {
			t.Fatal(err)
		}
		for _, section := range []string{evidenceSkillsSection, "skills: text\n", "skills:\n  extra: {a: b}\n"} {
			got, err := ParseEvidence([]byte("---\n" + criteria + section + "---\n"))
			if err != nil {
				t.Fatalf("ParseEvidence with %q: %v", section, err)
			}
			if !reflect.DeepEqual(got, plain) {
				t.Fatalf("ParseEvidence with %q = %+v, want %+v as without it", section, got, plain)
			}
		}
	})
}

// #236: the skills section goes to Deps.SkillReports once per pinned version,
// and never into the evidence item or the record.
func TestRecordHandsTheSkillsSectionOn(t *testing.T) {
	const criteria = "criteria:\n  - criterion: 1\n    note: Checked by hand.\n"
	file := func(section string) []byte {
		return []byte("---\nhead: " + verifyHead1 + "\n" + criteria + section + "---\n")
	}
	setup := func(t *testing.T) (*verifyFixture, *runArtifacts, *skillReportsFake) {
		t.Helper()
		artifacts := &runArtifacts{versions: map[string][]domain.SessionArtifactVersion{}, content: map[string][]byte{}}
		reports := &skillReportsFake{}
		f := newVerifyFixture(t, func(deps *Deps) {
			deps.Artifacts, deps.SkillReports = artifacts, reports
		})
		return f, artifacts, reports
	}
	// evidenceOf is the record's evidence details without the pinned file,
	// whose sha256 differs from file to file.
	evidenceOf := func(t *testing.T, record domain.LadoVerification) domain.LadoEvidenceDetails {
		t.Helper()
		var details domain.LadoEvidenceDetails
		if err := json.Unmarshal(verifyItemOf(t, record, domain.LadoVerifyEvidence).Details, &details); err != nil {
			t.Fatal(err)
		}
		details.FileSHA256 = ""
		return details
	}

	t.Run("one report per version", func(t *testing.T) {
		f, artifacts, reports := setup(t)
		exec := f.addExecution("1", verifyHead1)
		artifacts.add(exec.SessionID, domain.LadoEvidencePath, 1, file(evidenceSkillsSection))
		f.tick()
		f.clock.advance(time.Minute)
		f.tick()
		if got := reports.got(); len(got) != 1 || got[0].session != exec.SessionID || !reflect.DeepEqual(got[0].report, evidenceSkillsWant) {
			t.Fatalf("reports = %+v, want the section once", got)
		}

		// A newer file without the section clears the waiting notes.
		artifacts.add(exec.SessionID, domain.LadoEvidencePath, 2, file(""))
		f.clock.advance(time.Minute)
		f.tick()
		got := reports.got()
		if len(got) != 2 || !got[1].report.Empty() || got[1].report.Extra == nil {
			t.Fatalf("reports = %+v, want an empty report for the file without the section", got)
		}

		// A section of the wrong shape is not handed on.
		artifacts.add(exec.SessionID, domain.LadoEvidencePath, 3, file("skills: verify\n"))
		f.clock.advance(time.Minute)
		f.tick()
		if got := reports.got(); len(got) != 2 {
			t.Fatalf("reports = %+v, want none for a section of the wrong shape", got)
		}
	})

	t.Run("the record does not hold the section", func(t *testing.T) {
		plain, plainArtifacts, _ := setup(t)
		plainExec := plain.addExecution("1", verifyHead1)
		plainArtifacts.add(plainExec.SessionID, domain.LadoEvidencePath, 1, file(""))
		plain.tick()
		want := evidenceOf(t, plain.record(plainExec.SessionID, verifyHead1))
		wantOutcome, wantReason := plain.record(plainExec.SessionID, verifyHead1).Overall()

		for _, section := range []string{evidenceSkillsSection, "skills: text\n", "skills:\n  extra: {a: b}\n"} {
			f, artifacts, _ := setup(t)
			exec := f.addExecution("1", verifyHead1)
			artifacts.add(exec.SessionID, domain.LadoEvidencePath, 1, file(section))
			f.tick()
			record := f.record(exec.SessionID, verifyHead1)
			if got := evidenceOf(t, record); !reflect.DeepEqual(got, want) {
				t.Fatalf("evidence with %q = %+v\nwant %+v as without the section", section, got, want)
			}
			if outcome, reason := record.Overall(); outcome != wantOutcome || reason != wantReason {
				t.Fatalf("Overall with %q = %s %q, want %s %q", section, outcome, reason, wantOutcome, wantReason)
			}
		}
	})

	t.Run("a failed report is tried again and keeps the record", func(t *testing.T) {
		f, artifacts, reports := setup(t)
		reports.fail(errors.New("database is locked"))
		exec := f.addExecution("1", verifyHead1)
		artifacts.add(exec.SessionID, domain.LadoEvidencePath, 1, file(evidenceSkillsSection))
		f.tick()
		first := verifySHA(t, f.record(exec.SessionID, verifyHead1))
		reports.fail(nil)
		f.clock.advance(time.Minute)
		f.tick()
		if got := reports.got(); len(got) != 2 {
			t.Fatalf("reports = %+v, want the failed one tried again", got)
		}
		if sum := verifySHA(t, f.record(exec.SessionID, verifyHead1)); sum != first {
			t.Fatalf("hash after the report = %s, want %s", sum, first)
		}
	})

	t.Run("no evidence file", func(t *testing.T) {
		f, _, reports := setup(t)
		f.addExecution("1", verifyHead1)
		f.tick()
		if got := reports.got(); len(got) != 0 {
			t.Fatalf("reports = %+v, want none without an evidence file", got)
		}
	})
}

type skillReportCall struct {
	session domain.SessionID
	report  domain.LadoSkillReport
}

// skillReportsFake is the contract's SkillReports: it records each call and
// fails with err.
type skillReportsFake struct {
	mu    sync.Mutex
	calls []skillReportCall
	err   error
}

func (r *skillReportsFake) RecordSkillReport(_ context.Context, session domain.SessionID, report domain.LadoSkillReport) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, skillReportCall{session: session, report: report})
	return r.err
}

func (r *skillReportsFake) fail(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.err = err
}

func (r *skillReportsFake) got() []skillReportCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]skillReportCall(nil), r.calls...)
}
