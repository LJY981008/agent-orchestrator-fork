package ladoverify

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// #123: the run evidence of a head's record. The evidence item stays info
// whatever the run says, and a read of the head's tree or of AO's versions
// that fails neither makes it wait nor moves the record's hash: the record
// keeps the previous record's value, else a fixed class.
func TestRecordRunEvidence(t *testing.T) {
	const skill = ".claude/skills/verify/SKILL.md"
	const shotPath, logPath = "lado/verify/login.png", "lado/verify/run.log"
	evidence := []byte("---\n" +
		"head: " + verifyHead1 + "\n" +
		"criteria:\n" +
		"  - criterion: 1\n" +
		"    note: Checked by hand.\n" +
		"run:\n" +
		"  status: done\n" +
		"  skill: " + skill + "\n" +
		"  steps:\n" +
		"    - open the app\n" +
		"  result: The login works.\n" +
		"  artifacts:\n" +
		"    - " + shotPath + "\n" +
		"    - " + logPath + "\n" +
		"---\n")
	setup := func(t *testing.T) (*verifyFixture, *runTreeGit, *runArtifacts) {
		t.Helper()
		tree := &runTreeGit{held: map[string][]string{}}
		artifacts := &runArtifacts{versions: map[string][]domain.SessionArtifactVersion{}, content: map[string][]byte{}}
		f := newVerifyFixture(t, func(deps *Deps) {
			tree.verifyGit = deps.Git.(*verifyGit)
			deps.Git, deps.Artifacts = tree, artifacts
		})
		return f, tree, artifacts
	}
	runOf := func(t *testing.T, record domain.LadoVerification) domain.LadoRunEvidence {
		t.Helper()
		item := verifyItemOf(t, record, domain.LadoVerifyEvidence)
		if item.Outcome != domain.LadoVerifyInfo || item.Code != "" {
			t.Fatalf("evidence item = %s %q, want info", item.Outcome, item.Code)
		}
		var details domain.LadoEvidenceDetails
		if err := json.Unmarshal(item.Details, &details); err != nil {
			t.Fatal(err)
		}
		if details.Run == nil {
			t.Fatalf("evidence details = %s, want a run", item.Details)
		}
		return *details.Run
	}
	// overallWithoutRun is the record's overall result with the run left
	// out of its evidence item, as before #123.
	overallWithoutRun := func(t *testing.T, record domain.LadoVerification) (domain.LadoVerifyOutcome, string) {
		t.Helper()
		items := slices.Clone(record.Items)
		for i, item := range items {
			if item.Kind != domain.LadoVerifyEvidence {
				continue
			}
			var details domain.LadoEvidenceDetails
			if err := json.Unmarshal(item.Details, &details); err != nil {
				t.Fatal(err)
			}
			details.Run = nil
			plain, err := domain.NewLadoVerifyItem(item.Kind, item.Outcome, item.Code, details)
			if err != nil {
				t.Fatal(err)
			}
			items[i] = plain
		}
		record.Items = items
		return record.Overall()
	}
	sameOverall := func(t *testing.T, record domain.LadoVerification) {
		t.Helper()
		outcome, reason := record.Overall()
		if plainOutcome, plainReason := overallWithoutRun(t, record); outcome != plainOutcome || reason != plainReason {
			t.Fatalf("Overall = %s %q, want %s %q as without the run", outcome, reason, plainOutcome, plainReason)
		}
	}

	t.Run("a run with its files and the verify skill", func(t *testing.T) {
		f, tree, artifacts := setup(t)
		exec := f.addExecution("1", verifyHead1)
		tree.hold(verifyHead1, skill)
		artifacts.add(exec.SessionID, domain.LadoEvidencePath, 1, evidence)
		artifacts.add(exec.SessionID, shotPath, 1, []byte("old"))
		artifacts.add(exec.SessionID, shotPath, 2, []byte("png"))
		f.tick()
		record := f.record(exec.SessionID, verifyHead1)
		want := domain.LadoRunEvidence{
			State: domain.LadoRunEvidencePresent, Reported: true, VerifySkill: skill, Skill: skill,
			Steps: []string{"open the app"}, Result: "The login works.",
			Artifacts: []domain.LadoRunArtifact{
				{Path: shotPath, State: domain.LadoRunArtifactFound, Version: 2, SHA256: evidenceSHA([]byte("png"))},
				{Path: logPath, State: domain.LadoRunArtifactMissing},
			},
		}
		if got := runOf(t, record); !reflect.DeepEqual(got, want) {
			t.Fatalf("run = %+v\nwant %+v", got, want)
		}
		sameOverall(t, record)
		if dirs := tree.asked(); !slices.Equal(dirs, []string{f.reads.project("p1").Path + " " + verifyHead1}) {
			t.Fatalf("trees read = %v, want the head in the project's repository", dirs)
		}

		// The reads fail on the next pass: the record keeps the run of the
		// previous one, so its hash stays.
		first := verifySHA(t, record)
		tree.setErr(errors.New("git ls-tree: fatal: unable to read tree"))
		artifacts.setErr(errors.New("artifact versions: database is locked"))
		f.clock.advance(time.Minute)
		f.tick()
		again := f.record(exec.SessionID, verifyHead1)
		if got := runOf(t, again); !reflect.DeepEqual(got, want) {
			t.Fatalf("run after failed reads = %+v\nwant the previous %+v", got, want)
		}
		if sum := verifySHA(t, again); sum != first {
			t.Fatalf("hash after failed reads = %s, want %s", sum, first)
		}
		sameOverall(t, again)
	})

	t.Run("failed reads without a previous record", func(t *testing.T) {
		f, tree, artifacts := setup(t)
		exec := f.addExecution("1", verifyHead1)
		tree.hold(verifyHead1, skill)
		artifacts.add(exec.SessionID, domain.LadoEvidencePath, 1, evidence)
		tree.setErr(errors.New("git ls-tree: fatal: unable to read tree"))
		artifacts.setErr(errors.New("artifact versions: database is locked"))
		f.tick()
		record := f.record(exec.SessionID, verifyHead1)
		want := domain.LadoRunEvidence{
			State: domain.LadoRunEvidencePresent, Reported: true, VerifySkillUnread: true, Skill: skill,
			Steps: []string{"open the app"}, Result: "The login works.",
			Artifacts: []domain.LadoRunArtifact{
				{Path: shotPath, State: domain.LadoRunArtifactUnread},
				{Path: logPath, State: domain.LadoRunArtifactUnread},
			},
		}
		if got := runOf(t, record); !reflect.DeepEqual(got, want) {
			t.Fatalf("run = %+v\nwant %+v", got, want)
		}
		sameOverall(t, record)
		first := verifySHA(t, record)
		f.clock.advance(time.Minute)
		f.tick()
		if sum := verifySHA(t, f.record(exec.SessionID, verifyHead1)); sum != first {
			t.Fatalf("second pass hash = %s, want %s", sum, first)
		}
	})

	t.Run("no evidence file and no verify skill", func(t *testing.T) {
		f, _, _ := setup(t)
		exec := f.addExecution("1", verifyHead1)
		f.tick()
		record := f.record(exec.SessionID, verifyHead1)
		want := domain.LadoRunEvidence{State: domain.LadoRunEvidenceNone, Steps: []string{}, Artifacts: []domain.LadoRunArtifact{}}
		if got := runOf(t, record); !reflect.DeepEqual(got, want) {
			t.Fatalf("run = %+v\nwant %+v", got, want)
		}
		sameOverall(t, record)
	})

	t.Run("a git that cannot list a tree's paths", func(t *testing.T) {
		// The fixture's git has no TreePaths.
		f := newVerifyFixture(t)
		exec := f.addExecution("1", verifyHead1)
		f.tick()
		if got := runOf(t, f.record(exec.SessionID, verifyHead1)); !got.VerifySkillUnread || got.VerifySkill != "" || got.State != domain.LadoRunEvidenceNone {
			t.Fatalf("run = %+v, want none with the verify skill unread", got)
		}
	})

	t.Run("a workspace repository", func(t *testing.T) {
		f, tree, _ := setup(t)
		exec, child := f.addWorkspaceExecution("2", verifyHead1)
		tree.hold(verifyHead1, ".agents/skills/verify/SKILL.md")
		f.tick()
		if got := runOf(t, f.record(exec.SessionID, verifyHead1)); got.VerifySkill != ".agents/skills/verify/SKILL.md" || got.VerifySkillUnread {
			t.Fatalf("run = %+v, want the verify skill of the child repository", got)
		}
		if dirs := tree.asked(); !slices.Contains(dirs, child+" "+verifyHead1) {
			t.Fatalf("trees read = %v, want the head in the child repository %s", dirs, child)
		}
	})
}

// runTreeGit is the fixture's git with TreePaths: the paths each commit's
// tree holds, or err.
type runTreeGit struct {
	*verifyGit
	mu    sync.Mutex
	held  map[string][]string
	err   error
	reads []string
}

func (g *runTreeGit) hold(rev string, paths ...string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.held[rev] = append(g.held[rev], paths...)
}

func (g *runTreeGit) setErr(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.err = err
}

func (g *runTreeGit) asked() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.reads)
}

func (g *runTreeGit) TreePaths(_ context.Context, dir, rev string, paths []string) ([]string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.reads = append(g.reads, dir+" "+rev)
	if g.err != nil {
		return nil, g.err
	}
	var held []string
	for _, path := range paths {
		if slices.Contains(g.held[rev], path) {
			held = append(held, path)
		}
	}
	return held, nil
}

// runArtifacts is AO's artifact version store, by session and path. err
// fails the listing of every path but the evidence file's.
type runArtifacts struct {
	mu       sync.Mutex
	versions map[string][]domain.SessionArtifactVersion
	content  map[string][]byte
	err      error
}

func (a *runArtifacts) add(session domain.SessionID, path string, version int64, content []byte) {
	a.mu.Lock()
	defer a.mu.Unlock()
	v := domain.SessionArtifactVersion{SessionID: session, Path: path, Version: version, SHA256: evidenceSHA(content), Size: int64(len(content))}
	a.versions[string(session)+" "+path] = append(a.versions[string(session)+" "+path], v)
	a.content[evidenceSHA(content)] = content
}

func (a *runArtifacts) setErr(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.err = err
}

func (a *runArtifacts) Versions(_ context.Context, session domain.SessionID, path string) ([]domain.SessionArtifactVersion, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.err != nil && path != domain.LadoEvidencePath {
		return nil, a.err
	}
	return slices.Clone(a.versions[string(session)+" "+path]), nil
}

func (a *runArtifacts) Read(_ context.Context, version domain.SessionArtifactVersion) ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	content, ok := a.content[version.SHA256]
	if !ok {
		return nil, errors.New("no such version")
	}
	return content, nil
}
