package ladowatch

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// fakeSkillUse records its calls in the fixture's trace (issue #236).
type fakeSkillUse struct {
	calls int
	err   error
	trace *[]string
}

func (f *fakeSkillUse) ScanSkillUse(context.Context) error {
	f.calls++
	if f.trace != nil {
		*f.trace = append(*f.trace, "skills")
	}
	return f.err
}

func TestTickReadsSkillUseAfterCompactionsBeforeItWatches(t *testing.T) {
	f := newFixture(t)
	skills := &fakeSkillUse{trace: &f.trace}
	f.svc.SetSkillUse(skills)
	f.limitAt(t0, sessionLimit)
	f.tick(reset.Add(domain.LadoWakeResumeDelay))
	if skills.calls != 1 {
		t.Fatalf("the skill use ran %d times", skills.calls)
	}
	if len(f.trace) < 3 || f.trace[0] != "count" || f.trace[1] != "skills" || f.trace[2] != "send" {
		t.Fatalf("the tick ran %v; the skill use goes after the count and before the watch", f.trace)
	}
}

func TestTickTakesSkillUseFromDeps(t *testing.T) {
	skills := &fakeSkillUse{}
	svc := New(Deps{Store: newFakeStore(), SkillUse: skills, Log: slog.New(slog.DiscardHandler)})
	if err := svc.Tick(context.Background()); err != nil {
		t.Fatalf("tick: %v", err)
	}
	if skills.calls != 1 {
		t.Fatalf("the skill use from Deps ran %d times", skills.calls)
	}
}

func TestTickWithoutSkillUseWatches(t *testing.T) {
	f := newFixture(t)
	f.limitAt(t0, sessionLimit)
	f.tick(reset.Add(domain.LadoWakeResumeDelay))
	if len(f.trace) < 2 || f.trace[0] != "count" || f.trace[1] != "send" {
		t.Fatalf("the tick ran %v without a skill use reader", f.trace)
	}
}

func TestSkillUseErrorIsOnlyLogged(t *testing.T) {
	f := newFixture(t)
	var logs bytes.Buffer
	f.svc.deps.Log = slog.New(slog.NewTextHandler(&logs, nil))
	f.svc.SetSkillUse(&fakeSkillUse{err: errors.New("transcript table gone"), trace: &f.trace})
	f.limitAt(t0, sessionLimit)
	f.tick(reset.Add(domain.LadoWakeResumeDelay))
	if len(f.trace) < 3 || f.trace[2] != "send" {
		t.Fatalf("the tick ran %v; a failed skill use read must not stop the watch", f.trace)
	}
	if !strings.Contains(logs.String(), "transcript table gone") {
		t.Fatalf("the failure was not logged: %s", logs.String())
	}
}

func TestSkillUseStopsTheTickWhenTheContextEnds(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	f.svc.SetSkillUse(skillUseFunc(func(context.Context) error {
		cancel()
		return context.Canceled
	}))
	f.now = t0.Add(time.Minute)
	if err := f.svc.Tick(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("tick = %v, want the context's error", err)
	}
}

type skillUseFunc func(context.Context) error

func (fn skillUseFunc) ScanSkillUse(ctx context.Context) error { return fn(ctx) }
