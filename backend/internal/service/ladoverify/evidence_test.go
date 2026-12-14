package ladoverify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/ladoblob"
)

// LADO's blob store is what the daemon pins evidence files in.
var _ Blobs = (*ladoblob.Store)(nil)

func TestEvidenceParses(t *testing.T) {
	for _, c := range []struct {
		name    string
		content string
		want    EvidenceFile
		wantErr string
	}{
		{
			name: "a file in the prompt's form",
			content: "---\n" +
				"head: 0123456789abcdef0123456789abcdef01234567\n" +
				"criteria:\n" +
				"  - criterion: 1            # the 1-based number of the acceptance criterion in the approved plan\n" +
				"    evidence:\n" +
				"      - check: build\n" +
				"      - command: unit tests\n" +
				"      - commit: abc1234\n" +
				"    note: The timeout comes from the settings.\n" +
				"  - criterion: 2\n" +
				"    evidence:\n" +
				"      - commit: 1234567\n" +
				"  - criterion: 3\n" +
				"    note: Checked by hand.\n" +
				"---\n\n" +
				"# Evidence\n\nThe body is for people:\n\ncriteria:\n  - criterion: 4\n",
			want: EvidenceFile{
				Head: "0123456789abcdef0123456789abcdef01234567",
				Criteria: []EvidenceCriterion{
					{Criterion: 1, Evidence: []EvidenceEntry{{Check: "build"}, {Command: "unit tests"}, {Commit: "abc1234"}}, Note: "The timeout comes from the settings."},
					{Criterion: 2, Evidence: []EvidenceEntry{{Commit: "1234567"}}},
					{Criterion: 3, Note: "Checked by hand."},
				},
			},
		},
		{
			name: "unknown keys",
			content: "---\n" +
				"head: abc1234\n" +
				"model: claude-sonnet-5\n" +
				"criteria:\n" +
				"  - criterion: 1\n" +
				"    confidence: high\n" +
				"    evidence:\n" +
				"      - check: lint\n" +
				"        url: https://ci.example.com/runs/1\n" +
				"      - link: https://example.com/screenshot.png\n" +
				"    note: n\n" +
				"---\n",
			want: EvidenceFile{Head: "abc1234", Criteria: []EvidenceCriterion{{Criterion: 1, Evidence: []EvidenceEntry{{Check: "lint"}}, Note: "n"}}},
		},
		{name: "broken YAML", content: "---\nhead: [abc1234\ncriteria:\n  - criterion: 1\n---\n", wantErr: "front matter"},
		{name: "text where the criteria go", content: "---\ncriteria: all of them\n---\n", wantErr: "front matter"},
		{name: "plain text evidence entries", content: "---\ncriteria:\n  - criterion: 1\n    evidence:\n      - the build passed\n---\n", wantErr: "front matter"},
		{name: "front matter that is not a mapping", content: "---\n- head\n- criteria\n---\n", wantErr: "not a mapping"},
		{name: "empty front matter", content: "---\n---\n\nAll criteria are met.\n", wantErr: "empty"},
		{name: "no front matter", content: "# Evidence\n\nhead: abc1234\ncriteria:\n  - criterion: 1\n", wantErr: "no front matter"},
		{name: "not text", content: "---\nhead: \xff\xfe\n---\n", wantErr: "UTF-8"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseEvidence([]byte(c.content))
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("ParseEvidence = %+v, %v; want an error with %q", got, err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseEvidence: %v", err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("ParseEvidence = %+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestEvidenceResolvesAgainstRecords(t *testing.T) {
	head := strings.Repeat("c0ffee00", 5)
	other := strings.Repeat("deadbeef", 5)
	inRange := "2222222" + strings.Repeat("b", 33)
	fileSHA := strings.Repeat("e", 64)
	input := func(fileHead string) EvidenceInput {
		return EvidenceInput{
			File: &EvidenceFile{Head: fileHead, Criteria: []EvidenceCriterion{
				// A passed check, named without its case.
				{Criterion: 1, Evidence: []EvidenceEntry{{Check: "build"}}},
				// A failed check.
				{Criterion: 2, Evidence: []EvidenceEntry{{Check: "lint"}}},
				// A command whose newest run on the head, run-2, passed.
				{Criterion: 3, Evidence: []EvidenceEntry{{Command: "unit tests"}}},
				// A commit of the branch by its short SHA, and a claim.
				{Criterion: 4, Evidence: []EvidenceEntry{{Commit: "2222222"}, {Check: "lint"}, {Commit: "2222222"}}},
				// A commit outside merge-base..head.
				{Criterion: 5, Evidence: []EvidenceEntry{{Commit: "3333333"}}},
				// Criterion 6 is not listed; criterion 7 only has a note.
				{Criterion: 7, Note: "Checked by hand."},
				// Numbers outside the plan are ignored.
				{Criterion: 9, Evidence: []EvidenceEntry{{Check: "build"}}},
				{Criterion: 0, Evidence: []EvidenceEntry{{Check: "build"}}},
			}},
			FileRef:       &EvidenceFileRef{Session: "app-7", Path: domain.LadoEvidencePath, Version: 3, SHA256: fileSHA},
			CriteriaCount: 7,
			HeadSHA:       head,
			Checks: []domain.PullRequestCheck{
				{Name: "Build", CommitHash: head, Status: domain.PRCheckPassed},
				{Name: "lint", CommitHash: head, Status: domain.PRCheckFailed},
			},
			Commands: []domain.LadoCheckCommand{{Name: "Unit tests", Command: "go test ./..."}},
			Runs: []domain.LadoCheckRun{
				{ID: "run-1", Name: "Unit tests", Command: "go test ./...", HeadSHA: head, Status: domain.LadoCheckRunFailed, StartedAt: t0},
				{ID: "run-2", Name: "Unit tests", Command: "go test ./...", HeadSHA: head, Status: domain.LadoCheckRunPassed, StartedAt: t0.Add(time.Minute)},
				// A run of another head does not count, however new.
				{ID: "run-3", Name: "Unit tests", Command: "go test ./...", HeadSHA: other, Status: domain.LadoCheckRunPassed, StartedAt: t0.Add(time.Hour)},
			},
			Commits: []string{"1111111" + strings.Repeat("a", 33), inRange, head},
		}
	}
	fileLink := domain.LadoEvidenceLink{Criterion: 0, State: domain.LadoEvidenceFile, RefKind: domain.LadoEvidenceRefArtifactVersion,
		RefKey: "app-7/lado/evidence.md@3", SHA: fileSHA}
	inferred := func(index int) domain.LadoEvidenceLink {
		return domain.LadoEvidenceLink{Criterion: index, State: domain.LadoEvidenceInferred, RefKind: domain.LadoEvidenceRefNone}
	}
	noted := domain.LadoEvidenceLink{Criterion: 7, State: domain.LadoEvidenceClaimed, RefKind: domain.LadoEvidenceRefNone}
	build := domain.LadoEvidenceRef{Kind: domain.LadoEvidenceRefPRCheck, Key: "Build", SHA: head}
	lintClaim := domain.LadoEvidenceRef{Kind: domain.LadoEvidenceRefClaim, Key: "check: lint"}
	unitTests := domain.LadoEvidenceRef{Kind: domain.LadoEvidenceRefCheckRun, Key: "run-2", SHA: head}
	commit := domain.LadoEvidenceRef{Kind: domain.LadoEvidenceRefCommit, Key: inRange, SHA: inRange}
	commitClaim := domain.LadoEvidenceRef{Kind: domain.LadoEvidenceRefClaim, Key: "commit: 3333333"}
	criterion := func(index int, state domain.LadoEvidenceState, refs ...domain.LadoEvidenceRef) domain.LadoEvidenceCriterion {
		return domain.LadoEvidenceCriterion{Index: index, State: state, Refs: refs}
	}
	linksOf := func(criteria ...domain.LadoEvidenceCriterion) []domain.LadoEvidenceLink {
		var links []domain.LadoEvidenceLink
		for _, c := range criteria {
			if len(c.Refs) == 0 {
				links = append(links, domain.LadoEvidenceLink{Criterion: c.Index, State: c.State, RefKind: domain.LadoEvidenceRefNone})
			}
			for _, ref := range c.Refs {
				links = append(links, domain.LadoEvidenceLink{Criterion: c.Index, State: c.State, RefKind: ref.Kind, RefKey: ref.Key, SHA: ref.SHA})
			}
		}
		return links
	}

	for _, c := range []struct {
		name      string
		in        EvidenceInput
		wantLinks []domain.LadoEvidenceLink
		want      domain.LadoEvidenceDetails
		// wantRun is the run evidence; nil for none, unreported.
		wantRun *domain.LadoRunEvidence
	}{
		{
			name: "a file for the head",
			in:   input(head),
			wantLinks: append([]domain.LadoEvidenceLink{fileLink}, append(linksOf(
				criterion(1, domain.LadoEvidenceLinked, build),
				criterion(2, domain.LadoEvidenceClaimed, lintClaim),
				criterion(3, domain.LadoEvidenceLinked, unitTests),
				criterion(4, domain.LadoEvidenceLinked, commit, lintClaim),
				criterion(5, domain.LadoEvidenceClaimed, commitClaim),
			), inferred(6), noted)...),
			want: domain.LadoEvidenceDetails{FileVersion: 3, FileSHA256: fileSHA, FileHead: head, Criteria: []domain.LadoEvidenceCriterion{
				criterion(1, domain.LadoEvidenceLinked, build),
				criterion(2, domain.LadoEvidenceClaimed, lintClaim),
				criterion(3, domain.LadoEvidenceLinked, unitTests),
				criterion(4, domain.LadoEvidenceLinked, commit, lintClaim),
				criterion(5, domain.LadoEvidenceClaimed, commitClaim),
				criterion(6, domain.LadoEvidenceInferred),
				criterion(7, domain.LadoEvidenceClaimed),
			}},
		},
		{
			name: "a file that names the head by a prefix",
			in:   input(strings.ToUpper(head[:12])),
			wantLinks: append([]domain.LadoEvidenceLink{fileLink}, append(linksOf(
				criterion(1, domain.LadoEvidenceLinked, build),
				criterion(2, domain.LadoEvidenceClaimed, lintClaim),
				criterion(3, domain.LadoEvidenceLinked, unitTests),
				criterion(4, domain.LadoEvidenceLinked, commit, lintClaim),
				criterion(5, domain.LadoEvidenceClaimed, commitClaim),
			), inferred(6), noted)...),
			want: domain.LadoEvidenceDetails{FileVersion: 3, FileSHA256: fileSHA, FileHead: strings.ToUpper(head[:12]), Criteria: []domain.LadoEvidenceCriterion{
				criterion(1, domain.LadoEvidenceLinked, build),
				criterion(2, domain.LadoEvidenceClaimed, lintClaim),
				criterion(3, domain.LadoEvidenceLinked, unitTests),
				criterion(4, domain.LadoEvidenceLinked, commit, lintClaim),
				criterion(5, domain.LadoEvidenceClaimed, commitClaim),
				criterion(6, domain.LadoEvidenceInferred),
				criterion(7, domain.LadoEvidenceClaimed),
			}},
		},
		{
			name: "a file for another head",
			// Its run section (#123) says done, but for another head: the
			// worker's words stay, the state is none.
			in: func() EvidenceInput {
				in := input(other)
				in.File.Run = &EvidenceRun{Status: "done", Steps: []string{"open the app"}, Result: "It works.", Artifacts: []string{}}
				return in
			}(),
			wantRun: &domain.LadoRunEvidence{State: domain.LadoRunEvidenceNone, Reported: true, Steps: []string{"open the app"},
				Result: "It works.", Artifacts: []domain.LadoRunArtifact{}},
			wantLinks: append([]domain.LadoEvidenceLink{fileLink}, append(linksOf(
				criterion(1, domain.LadoEvidenceStale, build),
				criterion(2, domain.LadoEvidenceClaimed, lintClaim),
				criterion(3, domain.LadoEvidenceStale, unitTests),
				criterion(4, domain.LadoEvidenceStale, commit, lintClaim),
				criterion(5, domain.LadoEvidenceClaimed, commitClaim),
			), inferred(6), noted)...),
			want: domain.LadoEvidenceDetails{FileVersion: 3, FileSHA256: fileSHA, FileHead: other, Criteria: []domain.LadoEvidenceCriterion{
				criterion(1, domain.LadoEvidenceStale, build),
				criterion(2, domain.LadoEvidenceClaimed, lintClaim),
				criterion(3, domain.LadoEvidenceStale, unitTests),
				criterion(4, domain.LadoEvidenceStale, commit, lintClaim),
				criterion(5, domain.LadoEvidenceClaimed, commitClaim),
				criterion(6, domain.LadoEvidenceInferred),
				criterion(7, domain.LadoEvidenceClaimed),
			}},
		},
		{
			name: "a pinned file that could not be parsed",
			in: func() EvidenceInput {
				in := input(head)
				in.File, in.CriteriaCount = nil, 2
				return in
			}(),
			wantLinks: []domain.LadoEvidenceLink{fileLink, inferred(1), inferred(2)},
			want: domain.LadoEvidenceDetails{FileVersion: 3, FileSHA256: fileSHA, Criteria: []domain.LadoEvidenceCriterion{
				criterion(1, domain.LadoEvidenceInferred), criterion(2, domain.LadoEvidenceInferred),
			}},
		},
		{
			name:      "no file",
			in:        EvidenceInput{CriteriaCount: 2, HeadSHA: head},
			wantLinks: []domain.LadoEvidenceLink{inferred(1), inferred(2)},
			want: domain.LadoEvidenceDetails{Criteria: []domain.LadoEvidenceCriterion{
				criterion(1, domain.LadoEvidenceInferred), criterion(2, domain.LadoEvidenceInferred),
			}},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			links, item, err := ResolveEvidence(c.in)
			if err != nil {
				t.Fatalf("ResolveEvidence: %v", err)
			}
			if !reflect.DeepEqual(links, c.wantLinks) {
				t.Fatalf("links =\n%+v\nwant\n%+v", links, c.wantLinks)
			}
			// The other files have no run section (#123): the run is none
			// and unreported.
			c.want.Run = c.wantRun
			if c.want.Run == nil {
				c.want.Run = &domain.LadoRunEvidence{State: domain.LadoRunEvidenceNone}
			}
			want, err := domain.NewLadoVerifyItem(domain.LadoVerifyEvidence, domain.LadoVerifyInfo, "", c.want)
			if err != nil {
				t.Fatalf("NewLadoVerifyItem: %v", err)
			}
			if item.Kind != domain.LadoVerifyEvidence || item.Outcome != domain.LadoVerifyInfo || item.Code != "" ||
				string(item.Details) != string(want.Details) {
				t.Fatalf("item = %s %s %q %s\nwant evidence info with %s", item.Kind, item.Outcome, item.Code, item.Details, want.Details)
			}
		})
	}
}

// V1 of #15: an evidence entry that names a check command resolves to the
// run the commands item counts, matched by name and text: a pass of the
// command before its text changed, a run of a command the project no longer
// has and a newest run that did not pass are claims.
func TestEvidenceCommandRunsMatchTheCommandText(t *testing.T) {
	head := strings.Repeat("c0ffee00", 5)
	file := &EvidenceFile{Head: head, Criteria: []EvidenceCriterion{{Criterion: 1, Evidence: []EvidenceEntry{{Command: "unit"}}}}}
	passedOld := domain.LadoCheckRun{ID: "run-old", Name: "unit", Command: "go test ./pkg/a", HeadSHA: head, Status: domain.LadoCheckRunPassed, StartedAt: t0}
	for _, tc := range []struct {
		name     string
		commands []domain.LadoCheckCommand
		runs     []domain.LadoCheckRun
		want     domain.LadoEvidenceRef
	}{
		{name: "a pass of the old text", commands: []domain.LadoCheckCommand{{Name: "unit", Command: "go test ./..."}}, runs: []domain.LadoCheckRun{passedOld},
			want: domain.LadoEvidenceRef{Kind: domain.LadoEvidenceRefClaim, Key: "command: unit"}},
		{name: "a pass of the current text", commands: []domain.LadoCheckCommand{{Name: "unit", Command: "go test ./pkg/a"}}, runs: []domain.LadoCheckRun{passedOld},
			want: domain.LadoEvidenceRef{Kind: domain.LadoEvidenceRefCheckRun, Key: "run-old", SHA: head}},
		{name: "a command the project no longer has", runs: []domain.LadoCheckRun{passedOld},
			want: domain.LadoEvidenceRef{Kind: domain.LadoEvidenceRefClaim, Key: "command: unit"}},
		{name: "a newest run that failed", commands: []domain.LadoCheckCommand{{Name: "unit", Command: "go test ./pkg/a"}},
			runs: []domain.LadoCheckRun{passedOld, {ID: "run-again", Name: "unit", Command: "go test ./pkg/a", HeadSHA: head, Status: domain.LadoCheckRunFailed, StartedAt: t0.Add(time.Minute)}},
			want: domain.LadoEvidenceRef{Kind: domain.LadoEvidenceRefClaim, Key: "command: unit"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, item, err := ResolveEvidence(EvidenceInput{File: file, CriteriaCount: 1, HeadSHA: head, Commands: tc.commands, Runs: tc.runs})
			if err != nil {
				t.Fatal(err)
			}
			var details domain.LadoEvidenceDetails
			if err := json.Unmarshal(item.Details, &details); err != nil {
				t.Fatal(err)
			}
			if refs := details.Criteria[0].Refs; len(refs) != 1 || refs[0] != tc.want {
				t.Fatalf("refs = %+v, want %+v", refs, tc.want)
			}
		})
	}
}

func TestEvidencePinChecksTheHash(t *testing.T) {
	ctx := context.Background()
	const session = domain.SessionID("app-7")
	first := []byte("---\nhead: 1111111\ncriteria: []\n---\n")
	second := []byte("---\nhead: 2222222\ncriteria:\n  - criterion: 1\n    evidence:\n      - check: build\n---\n")
	version := func(n int64, content []byte) domain.SessionArtifactVersion {
		return domain.SessionArtifactVersion{SessionID: session, Path: domain.LadoEvidencePath, Version: n,
			SHA256: evidenceSHA(content), Size: int64(len(content))}
	}

	t.Run("bytes that do not match AO's record", func(t *testing.T) {
		blobs := ladoblob.New(t.TempDir())
		// The agent rewrote AO's copy of version 2 after AO recorded it.
		artifacts := &evidenceArtifacts{
			versions: []domain.SessionArtifactVersion{version(1, first), version(2, second)},
			content:  map[int64][]byte{1: first, 2: []byte("---\nhead: 2222222\ncriteria: []\n---\n")},
		}
		ref, data, err := PinEvidence(ctx, artifacts, blobs, session)
		if !errors.Is(err, ErrEvidenceHashMismatch) || ref != nil || data != nil {
			t.Fatalf("PinEvidence = %+v, %q, %v; want ErrEvidenceHashMismatch", ref, data, err)
		}
		for _, content := range [][]byte{first, second, artifacts.content[2]} {
			if _, err := blobs.Get(evidenceSHA(content), EvidenceMaxBytes); !errors.Is(err, ladoblob.ErrNotFound) {
				t.Fatalf("blob of %q: %v, want none pinned", content, err)
			}
		}
	})

	t.Run("the newest version", func(t *testing.T) {
		blobs := ladoblob.New(t.TempDir())
		artifacts := &evidenceArtifacts{
			versions: []domain.SessionArtifactVersion{version(2, second), version(1, first)},
			content:  map[int64][]byte{1: first, 2: second},
		}
		ref, data, err := PinEvidence(ctx, artifacts, blobs, session)
		if err != nil {
			t.Fatalf("PinEvidence: %v", err)
		}
		want := EvidenceFileRef{Session: session, Path: domain.LadoEvidencePath, Version: 2, SHA256: evidenceSHA(second)}
		if ref == nil || *ref != want || string(data) != string(second) {
			t.Fatalf("PinEvidence = %+v, %q; want %+v with the second version's bytes", ref, data, want)
		}
		if pinned, err := blobs.Get(evidenceSHA(second), EvidenceMaxBytes); err != nil || string(pinned) != string(second) {
			t.Fatalf("pinned blob = %q, %v; want the second version", pinned, err)
		}
		if !reflect.DeepEqual(artifacts.asked, []string{"app-7 lado/evidence.md"}) || !reflect.DeepEqual(artifacts.read, []int64{2}) {
			t.Fatalf("asked for %v and read %v, want the evidence path of app-7 and version 2 only", artifacts.asked, artifacts.read)
		}
	})

	t.Run("a file over the limit", func(t *testing.T) {
		blobs := ladoblob.New(t.TempDir())
		big := version(1, first)
		big.Size = EvidenceMaxBytes + 1
		artifacts := &evidenceArtifacts{versions: []domain.SessionArtifactVersion{big}, content: map[int64][]byte{1: first}}
		ref, data, err := PinEvidence(ctx, artifacts, blobs, session)
		if ref != nil || data != nil || err != nil || len(artifacts.read) != 0 {
			t.Fatalf("PinEvidence = %+v, %q, %v after reading %v; want nothing read or pinned", ref, data, err, artifacts.read)
		}
	})

	t.Run("no evidence file", func(t *testing.T) {
		blobs := ladoblob.New(t.TempDir())
		ref, data, err := PinEvidence(ctx, &evidenceArtifacts{}, blobs, session)
		if ref != nil || data != nil || err != nil {
			t.Fatalf("PinEvidence = %+v, %q, %v; want nil, nil, nil", ref, data, err)
		}
	})

	t.Run("versions that cannot be listed", func(t *testing.T) {
		blobs := ladoblob.New(t.TempDir())
		ref, _, err := PinEvidence(ctx, &evidenceArtifacts{err: errors.New("artifact versions: database is locked")}, blobs, session)
		if ref != nil || err == nil || !strings.Contains(err.Error(), "database is locked") {
			t.Fatalf("PinEvidence = %+v, %v; want the listing error", ref, err)
		}
	})
}

func evidenceSHA(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// evidenceArtifacts is AO's artifact version store for one session: the
// versions it recorded, and the bytes its copies hold now.
type evidenceArtifacts struct {
	versions []domain.SessionArtifactVersion
	content  map[int64][]byte
	err      error
	asked    []string
	read     []int64
}

func (a *evidenceArtifacts) Versions(_ context.Context, session domain.SessionID, path string) ([]domain.SessionArtifactVersion, error) {
	a.asked = append(a.asked, string(session)+" "+path)
	if a.err != nil {
		return nil, a.err
	}
	var versions []domain.SessionArtifactVersion
	for _, v := range a.versions {
		if v.SessionID == session && v.Path == path {
			versions = append(versions, v)
		}
	}
	return versions, nil
}

func (a *evidenceArtifacts) Read(_ context.Context, version domain.SessionArtifactVersion) ([]byte, error) {
	a.read = append(a.read, version.Version)
	content, ok := a.content[version.Version]
	if !ok {
		return nil, errors.New("no such version")
	}
	return content, nil
}

// #123: the run section is read apart from the criteria. Its text is cut,
// its steps and files capped, and a file path that could leave the
// session's artifact folder dropped; a section of the wrong shape is no
// section, and leaves the criteria as they are.
func TestEvidenceParsesTheRunSection(t *testing.T) {
	const criteria = "head: abc1234\n" +
		"criteria:\n" +
		"  - criterion: 1\n" +
		"    evidence:\n" +
		"      - check: build\n"
	wantCriteria := []EvidenceCriterion{{Criterion: 1, Evidence: []EvidenceEntry{{Check: "build"}}}}
	parse := func(t *testing.T, front string) EvidenceFile {
		t.Helper()
		file, err := ParseEvidence([]byte("---\n" + front + "---\n\n# Evidence\n"))
		if err != nil {
			t.Fatalf("ParseEvidence: %v", err)
		}
		if !reflect.DeepEqual(file.Criteria, wantCriteria) || file.Head != "abc1234" {
			t.Fatalf("ParseEvidence = %+v, want the criteria of the file without a run section", file)
		}
		return file
	}

	t.Run("a run in the prompt's form", func(t *testing.T) {
		long := strings.Repeat("가", evidenceMaxTextRunes+5)
		var steps strings.Builder
		for i := range evidenceMaxRunSteps + 2 {
			fmt.Fprintf(&steps, "    - step %d\n", i+1)
		}
		file := parse(t, criteria+
			"run:\n"+
			"  status: Done\n"+
			"  skill: .claude/skills/verify/SKILL.md\n"+
			"  steps:\n"+
			"    - \"  open   the app\n      \"\n"+
			"    - \"\"\n"+
			steps.String()+
			"  result: "+long+"\n"+
			"  artifacts:\n"+
			"    - ./lado/verify/login.png\n"+
			"    - lado/verify/login.png\n"+
			"    - /etc/passwd\n"+
			"    - ../other/secret.txt\n"+
			"    - lado/../../secret.txt\n"+
			"    - lado\\verify\\x.png\n"+
			"    - C:/x.png\n"+
			"    - lado/verify/12:30 log.txt\n"+
			"  reason: \"\"\n")
		if file.Run == nil {
			t.Fatal("Run = nil, want the run section")
		}
		run := *file.Run
		if run.Status != "done" || run.Skill != ".claude/skills/verify/SKILL.md" || run.Reason != "" {
			t.Errorf("run = %+v, want status done and the skill", run)
		}
		if run.Result != string([]rune(long)[:evidenceMaxTextRunes])+"…" {
			t.Errorf("result = %q, want it cut to %d runes", run.Result, evidenceMaxTextRunes)
		}
		if len(run.Steps) != evidenceMaxRunSteps || run.Steps[0] != "open the app" || run.Steps[1] != "step 1" {
			t.Errorf("steps = %q, want %d steps on one line without the empty one", run.Steps, evidenceMaxRunSteps)
		}
		if want := []string{"lado/verify/login.png", "lado/verify/12:30 log.txt"}; !reflect.DeepEqual(run.Artifacts, want) {
			t.Errorf("artifacts = %q, want %q", run.Artifacts, want)
		}
	})

	t.Run("not applicable", func(t *testing.T) {
		file := parse(t, criteria+"run:\n  status: not_applicable\n  reason: Only the docs change.\n")
		want := &EvidenceRun{Status: "not_applicable", Steps: []string{}, Artifacts: []string{}, Reason: "Only the docs change."}
		if !reflect.DeepEqual(file.Run, want) {
			t.Fatalf("Run = %+v, want %+v", file.Run, want)
		}
	})

	t.Run("too many files", func(t *testing.T) {
		var files strings.Builder
		for i := range evidenceMaxRunArtifacts + 3 {
			fmt.Fprintf(&files, "    - lado/verify/%d.png\n", i)
		}
		file := parse(t, criteria+"run:\n  status: done\n  artifacts:\n"+files.String())
		if file.Run == nil || len(file.Run.Artifacts) != evidenceMaxRunArtifacts || file.Run.Artifacts[0] != "lado/verify/0.png" {
			t.Fatalf("Run = %+v, want the first %d files", file.Run, evidenceMaxRunArtifacts)
		}
	})

	for _, c := range []struct{ name, run string }{
		{"no run section", ""},
		{"an empty run section", "run:\n"},
		{"a run that is text", "run: I ran it and it works\n"},
		{"a run that is a list", "run:\n  - status: done\n"},
		{"steps that are a mapping", "run:\n  status: done\n  steps:\n    open: the app\n"},
		{"a status that is a list", "run:\n  status: [done]\n  steps: [open the app]\n"},
		{"files that are a mapping", "run:\n  status: done\n  artifacts:\n    shot: lado/verify/a.png\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if file := parse(t, criteria+c.run); file.Run != nil {
				t.Fatalf("Run = %+v, want none", file.Run)
			}
		})
	}

	t.Run("a front matter that is not YAML", func(t *testing.T) {
		file, err := ParseEvidence([]byte("---\n" + criteria + "run:\n  status: done\n  steps: [open the app\n---\n"))
		if err == nil || !strings.Contains(err.Error(), "front matter") {
			t.Fatalf("ParseEvidence = %+v, %v; want the whole file refused", file, err)
		}
	})
}

// #123: the run evidence of a head. The run section's status and content
// give its state, AO's versions the state of each file it names, and the
// head's tree the verify skill; the item stays info and the criteria are
// those of the same file without a run section.
func TestEvidenceResolvesTheRun(t *testing.T) {
	head := strings.Repeat("c0ffee00", 5)
	const skill = ".claude/skills/verify/SKILL.md"
	shot := domain.LadoRunArtifact{Path: "lado/verify/login.png", State: domain.LadoRunArtifactFound, Version: 2, SHA256: strings.Repeat("a", 64)}
	resolve := func(t *testing.T, in EvidenceInput) domain.LadoEvidenceDetails {
		t.Helper()
		in.CriteriaCount, in.HeadSHA = 1, head
		_, item, err := ResolveEvidence(in)
		if err != nil {
			t.Fatalf("ResolveEvidence: %v", err)
		}
		if item.Outcome != domain.LadoVerifyInfo || item.Code != "" {
			t.Fatalf("item = %s %q, want info", item.Outcome, item.Code)
		}
		var details domain.LadoEvidenceDetails
		if err := json.Unmarshal(item.Details, &details); err != nil {
			t.Fatal(err)
		}
		if details.Run == nil {
			t.Fatalf("details = %s, want a run", item.Details)
		}
		return details
	}
	file := func(run *EvidenceRun) *EvidenceFile {
		return &EvidenceFile{Head: head, Criteria: []EvidenceCriterion{{Criterion: 1, Note: "n"}}, Run: run}
	}
	done := &EvidenceRun{Status: "done", Skill: skill, Steps: []string{"open the app", "log in"}, Result: "It works.", Artifacts: []string{shot.Path, "lado/verify/run.log", "lado/verify/other.log"}}

	for _, c := range []struct {
		name string
		in   EvidenceInput
		want domain.LadoRunEvidence
	}{
		{
			name: "a run the worker did, with its files",
			in: EvidenceInput{File: file(done), VerifySkill: VerifySkillLookup{Path: skill}, RunArtifacts: map[string]domain.LadoRunArtifact{
				shot.Path: shot,
				// A file AO holds no version of; the third could not be asked.
				"lado/verify/run.log": {State: domain.LadoRunArtifactMissing, Version: 9, SHA256: "x"},
			}},
			want: domain.LadoRunEvidence{State: domain.LadoRunEvidencePresent, Reported: true, VerifySkill: skill, Skill: skill,
				Steps: done.Steps, Result: "It works.", Artifacts: []domain.LadoRunArtifact{
					shot,
					{Path: "lado/verify/run.log", State: domain.LadoRunArtifactMissing},
					{Path: "lado/verify/other.log", State: domain.LadoRunArtifactUnread},
				}},
		},
		{
			name: "done with only a result",
			in:   EvidenceInput{File: file(&EvidenceRun{Status: "done", Result: "It works."})},
			want: domain.LadoRunEvidence{State: domain.LadoRunEvidencePresent, Reported: true, Result: "It works."},
		},
		{
			name: "done with neither a step nor a result",
			in:   EvidenceInput{File: file(&EvidenceRun{Status: "done", Skill: skill})},
			want: domain.LadoRunEvidence{State: domain.LadoRunEvidenceNone, Reported: true, Skill: skill},
		},
		{
			name: "not applicable",
			in:   EvidenceInput{File: file(&EvidenceRun{Status: "not_applicable", Reason: "Only the docs change."}), VerifySkill: VerifySkillLookup{Path: skill}},
			want: domain.LadoRunEvidence{State: domain.LadoRunEvidenceNotApplicable, Reported: true, VerifySkill: skill, Reason: "Only the docs change."},
		},
		{
			name: "none, while the head holds the verify skill",
			in:   EvidenceInput{File: file(&EvidenceRun{Status: "none", Steps: []string{"nothing"}}), VerifySkill: VerifySkillLookup{Path: skill}},
			want: domain.LadoRunEvidence{State: domain.LadoRunEvidenceNone, Reported: true, VerifySkill: skill, Steps: []string{"nothing"}},
		},
		{
			name: "a status LADO does not know",
			in:   EvidenceInput{File: file(&EvidenceRun{Status: "yes", Steps: []string{"open the app"}})},
			want: domain.LadoRunEvidence{State: domain.LadoRunEvidenceNone, Reported: true, Steps: []string{"open the app"}},
		},
		{
			name: "a run written for another head",
			in: EvidenceInput{File: &EvidenceFile{Head: strings.Repeat("deadbeef", 5), Run: done}, VerifySkill: VerifySkillLookup{Path: skill},
				RunArtifacts: map[string]domain.LadoRunArtifact{shot.Path: shot}},
			want: domain.LadoRunEvidence{State: domain.LadoRunEvidenceNone, Reported: true, VerifySkill: skill, Skill: skill,
				Steps: done.Steps, Result: "It works.", Artifacts: []domain.LadoRunArtifact{
					shot,
					{Path: "lado/verify/run.log", State: domain.LadoRunArtifactUnread},
					{Path: "lado/verify/other.log", State: domain.LadoRunArtifactUnread},
				}},
		},
		{
			name: "not applicable for another head",
			in:   EvidenceInput{File: &EvidenceFile{Head: strings.Repeat("deadbeef", 5), Run: &EvidenceRun{Status: "not_applicable", Reason: "Only the docs change."}}},
			want: domain.LadoRunEvidence{State: domain.LadoRunEvidenceNone, Reported: true, Reason: "Only the docs change."},
		},
		{
			name: "a file without a run section",
			in:   EvidenceInput{File: file(nil), VerifySkill: VerifySkillLookup{Path: skill}},
			want: domain.LadoRunEvidence{State: domain.LadoRunEvidenceNone, VerifySkill: skill},
		},
		{
			name: "no file, and a tree LADO could not read",
			in:   EvidenceInput{VerifySkill: VerifySkillLookup{Path: skill, Unread: true}},
			want: domain.LadoRunEvidence{State: domain.LadoRunEvidenceNone, VerifySkillUnread: true},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			details := resolve(t, c.in)
			want := c.want
			if want.Steps == nil {
				want.Steps = []string{}
			}
			if want.Artifacts == nil {
				want.Artifacts = []domain.LadoRunArtifact{}
			}
			if !reflect.DeepEqual(*details.Run, want) {
				t.Fatalf("run = %+v\nwant %+v", *details.Run, want)
			}
			if c.in.File != nil {
				withoutRun := *c.in.File
				withoutRun.Run = nil
				if plain := resolve(t, EvidenceInput{File: &withoutRun}); !reflect.DeepEqual(plain.Criteria, details.Criteria) {
					t.Fatalf("criteria = %+v, want those of the file without a run section %+v", details.Criteria, plain.Criteria)
				}
			}
		})
	}

	// A run section of the wrong shape leaves the criteria of the same file
	// without one; a front matter that is not YAML is no file at all.
	for _, c := range []struct {
		name, content string
		reported      bool
	}{
		{"a run that is text", "run: it works\n", false},
		{"steps that are a mapping", "run:\n  status: done\n  steps:\n    open: the app\n", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			const front = "head: " + "c0ffee0" + "\ncriteria:\n  - criterion: 1\n    evidence:\n      - commit: c0ffee0\n"
			parsed := func(run string) *EvidenceFile {
				f, err := ParseEvidence([]byte("---\n" + front + run + "---\n"))
				if err != nil {
					t.Fatalf("ParseEvidence: %v", err)
				}
				return &f
			}
			broken := resolve(t, EvidenceInput{File: parsed(c.content), Commits: []string{head}})
			plain := resolve(t, EvidenceInput{File: parsed(""), Commits: []string{head}})
			if !reflect.DeepEqual(broken.Criteria, plain.Criteria) || broken.Criteria[0].State != domain.LadoEvidenceLinked {
				t.Fatalf("criteria = %+v, want those of the file without a run section %+v", broken.Criteria, plain.Criteria)
			}
			if broken.Run.State != domain.LadoRunEvidenceNone || broken.Run.Reported != c.reported {
				t.Fatalf("run = %+v, want none and unreported", *broken.Run)
			}
		})
	}
	t.Run("a front matter that is not YAML", func(t *testing.T) {
		if _, err := ParseEvidence([]byte("---\nhead: [c0ffee0\nrun:\n  status: done\n---\n")); err == nil {
			t.Fatal("ParseEvidence = nil error, want the file refused")
		}
		// The caller then resolves without a file: every criterion is
		// inferred and the run none.
		details := resolve(t, EvidenceInput{})
		if details.Criteria[0].State != domain.LadoEvidenceInferred || details.Run.State != domain.LadoRunEvidenceNone || details.Run.Reported {
			t.Fatalf("details = %+v, want inferred and no run", details)
		}
	})
}
