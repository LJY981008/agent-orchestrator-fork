package ladoroutine

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

func TestSplitCommand(t *testing.T) {
	texts := func(ps []Piece) [][]string {
		var out [][]string
		for _, p := range ps {
			var ws []string
			for _, w := range p.Env {
				ws = append(ws, w.Text)
			}
			for _, w := range p.Words {
				ws = append(ws, w.Text)
			}
			out = append(out, ws)
		}
		return out
	}
	for cmd, want := range map[string][][]string{
		`a b && c 'd e' || f; g | h`:            {{"a", "b"}, {"c", "d e"}, {"f"}, {"g"}, {"h"}},
		"a\nb":                                  {{"a"}, {"b"}},
		"a \"x\ny\"":                            {{"a", "x\ny"}},
		`a "x && y" 'p | q'`:                    {{"a", "x && y", "p | q"}},
		`a x\ y`:                                {{"a", "x y"}},
		"a \\\n b":                              {{"a", "b"}},
		`a # comment && rm x`:                   {{"a"}},
		`CI=1 go test`:                          {{"CI=1", "go", "test"}},
		`a 2>&1 | b >/dev/null`:                 {{"a"}, {"b"}},
		`a "$AO_SESSION_ID" "${AO_PROJECT_ID}"`: {{"a", "$AO_SESSION_ID", "$AO_PROJECT_ID"}},
	} {
		got, err := SplitCommand(cmd)
		if err != nil {
			t.Errorf("SplitCommand(%q): %v", cmd, err)
			continue
		}
		if !reflect.DeepEqual(texts(got), want) {
			t.Errorf("SplitCommand(%q) = %q, want %q", cmd, texts(got), want)
		}
	}
	for _, cmd := range []string{
		`a $(b)`, "a `b`", `a <(b)`, `a > f`, `a >> f`, `a < f`, `a 3>&1`, `(a)`, `{ a; }`,
		`a &`, `a |& b`, `a &&`, `a |`, `a ;; b`, `a $HOME`, `a "$PATH"`, `a *`, `a ?`, `a [x]`,
		`a {x,y}`, `~/x`, `a ~/x`, `a 'unclosed`, `a "unclosed`, "a <<EOF\nx\nEOF", `a $'x'`, `a $((1+1))`,
		`a >| f`, `a <<< x`,
	} {
		if _, err := SplitCommand(cmd); err == nil {
			t.Errorf("SplitCommand(%q) succeeded, want an error", cmd)
		} else {
			var se *SplitError
			if !errors.As(err, &se) {
				t.Errorf("SplitCommand(%q) error %T is not a SplitError", cmd, err)
			}
		}
	}
	ps, err := SplitCommand("ao report --done --note \"$(cat <<'EOF'\nline `x` $y\nEOF\n)\"")
	if err != nil {
		t.Fatalf("heredoc note: %v", err)
	}
	if len(ps) != 1 || len(ps[0].Words) != 5 || !ps[0].Words[4].HeredocSubst || !strings.Contains(ps[0].Words[4].Text, "line `x` $y") {
		t.Fatalf("heredoc note pieces = %+v", ps)
	}
	ps, err = SplitCommand("tee x <<'EOF'\n$(rm -rf /)\nEOF\necho ok")
	if err != nil {
		t.Fatalf("quoted heredoc: %v", err)
	}
	if len(ps) != 2 || ps[0].Stdin == nil || ps[0].Stdin.Body != "$(rm -rf /)" || ps[1].Words[0].Text != "echo" {
		t.Fatalf("quoted heredoc pieces = %+v", ps)
	}
}

func TestResolvePathMissingThenLink(t *testing.T) {
	d := newTestDirs(t)
	// "missing/.." must not hide that "hostlink" leaves the worktree.
	for _, p := range []string{"missing/../hostlink", "missing/../out/x.txt", "docs/up/../outside"} {
		r, _ := resolvePath(p, d.worktree)
		if r != "" && within(r, d.worktree) {
			t.Errorf("resolvePath(%q) = %q, inside the worktree", p, r)
		}
	}
	if r, exists := resolvePath("docs/new/x.md", d.worktree); r != filepath.Join(d.worktree, "docs/new/x.md") || exists {
		t.Errorf("missing path = %q %v", r, exists)
	}
}

func TestSecretName(t *testing.T) {
	for name, want := range map[string]bool{
		".env": true, ".env.production": true, "key.pem": true, "tls.key": true, "id_rsa": true, "id_ed25519.pub": true,
		"credentials.json": true, ".npmrc": true, ".netrc": true, "token.json": true, "client_secret.yaml": true, "api-token": true,
		"token_store.go": false, "secret_test.go": false, "id_test.go": false, "tokens.ts": false, "README.md": false, "env.go": false,
	} {
		if got := secretName(name); got != want {
			t.Errorf("secretName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestUnwrapShell(t *testing.T) {
	for cmd, want := range map[string]string{
		`/bin/zsh -lc 'go test ./... 2>&1 | tail -5'`: `go test ./... 2>&1 | tail -5`,
		`bash -c 'ls'`:                      `ls`,
		`/usr/bin/bash -lc "git status"`:    `git status`,
		`sh -c 'ao report --done --note x'`: `ao report --done --note x`,
	} {
		got, ok := UnwrapShell(cmd)
		if !ok || got != want {
			t.Errorf("UnwrapShell(%q) = %q %v, want %q", cmd, got, ok, want)
		}
	}
	for _, cmd := range []string{
		`go test ./...`, `/tmp/zsh -lc 'ls'`, `zsh -lc 'ls' && rm x`, `bash -x 'ls'`, `bash -c 'ls' extra`,
		`FOO=1 bash -c 'ls'`, `bash -c "$AO_SESSION_ID"`, `python3 -c 'print(1)'`,
	} {
		if got, ok := UnwrapShell(cmd); ok {
			t.Errorf("UnwrapShell(%q) = %q, want no unwrap", cmd, got)
		}
	}
}

func TestLaunchRoundTrip(t *testing.T) {
	s := domain.LadoRoutineSettings{ExtraCommands: []string{"pytest", "./gradlew test"}}
	v := EncodeLaunch(s, "/data/artifacts/s1")
	if v == "" || strings.ContainsAny(v, "+/=") {
		t.Fatalf("EncodeLaunch = %q", v)
	}
	l, ok := ForLaunch(map[string]string{domain.LadoWorkerEnv: "1", domain.LadoRoutineEnv: v})
	if !ok || l.ArtifactDir != "/data/artifacts/s1" || !reflect.DeepEqual(l.Settings, s.Normalized()) {
		t.Fatalf("ForLaunch = %+v %v", l, ok)
	}
	if EncodeLaunch(domain.LadoRoutineSettings{Disabled: true, ExtraCommands: []string{"pytest"}}, "/x") != "" {
		t.Fatalf("disabled settings encoded")
	}
	empty := EncodeLaunch(domain.LadoRoutineSettings{}, "")
	if l, ok := ForLaunch(map[string]string{domain.LadoWorkerEnv: "1", domain.LadoRoutineEnv: empty}); !ok || len(l.Settings.ExtraCommands) != 0 {
		t.Fatalf("empty settings = %+v %v", l, ok)
	}
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	for name, env := range map[string]map[string]string{
		"no worker":    {domain.LadoRoutineEnv: v},
		"worker 0":     {domain.LadoWorkerEnv: "0", domain.LadoRoutineEnv: v},
		"no value":     {domain.LadoWorkerEnv: "1"},
		"not base64":   {domain.LadoWorkerEnv: "1", domain.LadoRoutineEnv: "%%%"},
		"not json":     {domain.LadoWorkerEnv: "1", domain.LadoRoutineEnv: enc("x")},
		"version 2":    {domain.LadoWorkerEnv: "1", domain.LadoRoutineEnv: enc(`{"v":2,"extra":[],"artifactDir":""}`)},
		"relative dir": {domain.LadoWorkerEnv: "1", domain.LadoRoutineEnv: enc(`{"v":1,"extra":[],"artifactDir":"rel"}`)},
		"bad extra":    {domain.LadoWorkerEnv: "1", domain.LadoRoutineEnv: enc(`{"v":1,"extra":["rm -rf"],"artifactDir":""}`)},
	} {
		if l, ok := ForLaunch(env); ok {
			t.Errorf("%s: ForLaunch = %+v, want false", name, l)
		}
	}
}

func TestLaunchDecide(t *testing.T) {
	d := newTestDirs(t)
	l, ok := ForLaunch(map[string]string{
		domain.LadoWorkerEnv:  "1",
		domain.LadoRoutineEnv: EncodeLaunch(domain.LadoRoutineSettings{ExtraCommands: []string{"make lint"}}, d.artifacts),
	})
	if !ok {
		t.Fatal("ForLaunch failed")
	}
	if got := l.Decide(Input{Command: "make lint", Worktree: d.worktree}); !got.Allow || got.Category != domain.LadoRoutineExtra {
		t.Errorf("extra = %+v", got)
	}
	if got := l.Decide(Input{Tool: ToolWrite, Path: filepath.Join(d.artifacts, "x.md"), Worktree: d.worktree}); !got.Allow {
		t.Errorf("artifact write = %+v", got)
	}
}

func TestArtifactDir(t *testing.T) {
	if got := ArtifactDir("/data", "s-1"); got != filepath.Join("/data", "artifacts", "s-1") {
		t.Errorf("ArtifactDir = %q", got)
	}
}

type fakeSink struct {
	got []domain.LadoAutoApproval
	err error
}

func (f *fakeSink) RecordLadoAutoApproval(_ context.Context, a domain.LadoAutoApproval) error {
	f.got = append(f.got, a)
	return f.err
}

func TestRecord(t *testing.T) {
	t.Cleanup(func() { SetSink(nil) })
	Record(context.Background(), domain.LadoAutoApproval{Command: "x"}) // no sink: no panic
	f := &fakeSink{}
	SetSink(f)
	long := strings.Repeat("가", domain.LadoAutoApprovalCommandMaxLen)
	Record(context.Background(), domain.LadoAutoApproval{SessionID: "s1", Category: domain.LadoRoutineRead, Command: long})
	if len(f.got) != 1 || len(f.got[0].Command) > domain.LadoAutoApprovalCommandMaxLen || f.got[0].CreatedAt.IsZero() {
		t.Fatalf("recorded %+v", f.got)
	}
	f.err = os.ErrPermission
	Record(context.Background(), domain.LadoAutoApproval{Command: "y"}) // a failure only logs
	if len(f.got) != 2 {
		t.Fatalf("second record missing")
	}
}
