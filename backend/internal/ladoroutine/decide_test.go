package ladoroutine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// testDirs is a worktree and an artifact folder with the files the cases
// name: sources, secrets and links that point out of the worktree.
type testDirs struct {
	worktree, artifacts, outside string
}

func newTestDirs(t *testing.T) testDirs {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := testDirs{
		worktree:  filepath.Join(root, "wt"),
		artifacts: filepath.Join(root, "artifacts", "sess-1"),
		outside:   filepath.Join(root, "outside"),
	}
	files := map[string]string{
		"wt/go.mod":                  "module x\n",
		"wt/main.go":                 "package main\n",
		"wt/token_store.go":          "package main\n",
		"wt/secret_test.go":          "package main\n",
		"wt/.env":                    "A=1\n",
		"wt/.env.local":              "A=1\n",
		"wt/key.pem":                 "x\n",
		"wt/id_rsa":                  "x\n",
		"wt/config/credentials.json": "{}\n",
		"wt/docs/README.md":          "# x\n",
		"wt/web/package.json":        "{}\n",
		"wt/web/src/app.ts":          "x\n",
		"artifacts/sess-1/lado/a.md": "x\n",
		"outside/hostname":           "x\n",
		"outside/dir/x.txt":          "x\n",
	}
	for p, body := range files {
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	links := map[string]string{
		"wt/out":                 d.outside + "/dir",
		"wt/hostlink":            d.outside + "/hostname",
		"wt/inlink.go":           d.worktree + "/main.go",
		"wt/dangling":            root + "/nope",
		"artifacts/sess-1/leak":  d.outside,
		"wt/docs/up":             "..",
		"wt/deep":                d.worktree + "/web/src",
		"artifacts/sess-1/to-wt": d.worktree,
	}
	for p, target := range links {
		if err := os.Symlink(target, filepath.Join(root, p)); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func (d testDirs) input(command string) Input {
	return Input{Command: command, Cwd: d.worktree, Worktree: d.worktree, ArtifactDir: d.artifacts}
}

// expand fills {worktree}, {artifacts} and {outside} in a case.
func (d testDirs) expand(s string) string {
	return strings.NewReplacer("{worktree}", d.worktree, "{artifacts}", d.artifacts, "{outside}", d.outside).Replace(s)
}

func TestDecideAsks(t *testing.T) {
	d := newTestDirs(t)
	cases := map[string][]string{
		"sed": {
			`sed -n '1e date' main.go`,
			`sed -n 's/a/b/e' main.go`,
			`sed -n 's/a/b/ep' main.go`,
			`sed 's/a/b/' main.go`,
			`sed -i 's/a/b/' main.go`,
			`sed -n -i 1p main.go`,
			`sed -n 1w/tmp/x main.go`,
			`sed -n -f script.sed main.go`,
		},
		"rg": {
			`rg --pre cat foo`,
			`rg --pre=cat foo`,
			`rg --hidden foo`,
			`rg --no-ignore foo`,
			`rg -u foo`,
			`rg -uu foo`,
			`rg -L foo`,
			`rg '' -g '.env'`,
			`rg . -g '.env*'`,
			`rg '' -g.env`,
			`rg '' -g=.env`,
			`rg '' -ng '.env'`,
			`rg '' --glob '.env'`,
			`rg '' --glob=.env`,
			`rg '' --iglob '.ENV'`,
			`rg '' --iglob='.ENV'`,
			`rg '' -g '*.ts'`,
			`rg '' -g '!*.go' -g '.env'`,
			`rg '' -g ''`,
			`rg '' -t ts`,
			`rg '' -tsh`,
			`rg '' --type=all`,
			`rg -f {outside}/hostname main.go`,
			`rg -f={outside}/hostname main.go`,
			`rg '' .ssh`,
		},
		"jq": {
			`jq -n env`,
			`jq -n '$ENV'`,
			`jq -n '$ENV.HOME'`,
			`jq -n 'env.HOME'`,
			`jq -n '[1,env]'`,
			`jq -n '"\(env)"'`,
			`jq -rn 'env|keys'`,
			`jq '.a | env' web/package.json`,
			`jq -n 'import "x" as $c {search: "{outside}"}; $c'`,
			`jq -n 'include "x" {search: "{outside}"}; f'`,
			`jq '.name | modulemeta' web/package.json`,
			`jq -nf main.go`,
			`jq . {outside}/hostname`,
		},
		"grep":     {`grep -r foo .`, `grep -R foo .`, `grep -rn foo .`, `grep --recursive foo .`},
		"git grep": {`git grep -O foo`, `git grep --open-files-in-pager=vim foo`, `git grep --no-index foo`},
		"go": {
			`go test -exec /tmp/x ./...`,
			`go test -toolexec=/tmp/x ./...`,
			`go test -o bin ./...`,
			`go test -c ./...`,
			`go test -coverprofile=/tmp/c.out ./...`,
			`go vet -vettool=/tmp/x ./...`,
			`go build -o bin ./...`,
			`go run ./cmd/x`,
			`go generate ./...`,
			`go mod tidy`,
			`go install ./...`,
		},
		"sort": {`sort -o out.txt main.go`, `sort --output=out.txt main.go`},
		"find": {
			`find . -name x -exec cat '{}' ';'`,
			`find . -name '*.go' -delete`,
			`find . -fprint /tmp/x`,
			`find . -ok rm '{}' ';'`,
			`find . -execdir ls ';'`,
		},
		"env prefix": {
			`GOFLAGS=-toolexec=/tmp/x go test ./...`,
			`RIPGREP_CONFIG_PATH=/tmp/rc rg foo`,
			`BASH_ENV=/tmp/x git status`,
			`PYTEST_ADDOPTS=-p evil pytest`,
			`MAKEFLAGS=-j1 make lint`,
			`npm_config_script_shell=/tmp/x npm test`,
			`FOO=1`,
		},
		"glob": {`cat *.go`, `ls ?.go`, `cat [ab].go`, `echo {a,b}`, `cat ~/.bashrc`},
		"symlink out": {
			`cat out/x.txt`,
			`cat hostlink`,
			`cat docs/up/../outside/hostname`,
			`cat dangling`,
			`ls {outside}`,
			`cat {outside}/hostname`,
			`grep foo hostlink`,
		},
		"secret": {
			`cat .env`,
			`cat .env.local`,
			`head -5 key.pem`,
			`cat id_rsa`,
			`grep -n foo .env`,
			`cat config/credentials.json`,
			`sed -n 1p .env`,
			`git show HEAD:.env`,
			`jq . config/credentials.json`,
		},
		"outward": {
			`git push origin HEAD`,
			`git push`,
			`git merge main`,
			`git branch -D feature`,
			`git branch -d feature`,
			`git push origin --delete feature`,
			`git commit -m x`,
			`git add .`,
			`git checkout main`,
			`git reset --hard`,
			`rm -rf node_modules`,
			`rm x`,
			`curl https://example.com`,
			`curl -s -H "PRIVATE-TOKEN: x" https://gitlab.example.internal/api/v4/projects`,
			`ssh host`,
			`ao send --session other --message hi`,
			`ao session spawn --task x`,
			`ao session kill other`,
			`ao pr merge 12`,
			`ao session claim-pr 12`,
			`ao session claim-pr "$AO_SESSION_ID" 12`,
			`ao session claim-pr 12 --review=false`,
			`ao project set-config p --agent-rules x`,
			`ao lado limits release x`,
			`ao report --host cloud --done --note x`,
			`ao browser chrome setup`,
			`ao browser open file:///etc/passwd`,
			`ao browser fill-secret e1 PASSWORD`,
			`psql -h db -c "update users set a=1"`,
			`mysql -e "delete from t"`,
			`sqlite3 app.db "delete from t"`,
			`docker compose -f prod.yml up -d`,
			`gh pr merge 12`,
			`glab mr merge 12`,
			`eval x`,
			`bash -c 'ls'`,
			`python3 -c 'print(1)'`,
			`mv a b`,
			`cp main.go /tmp/x`,
			`tee main.go`,
			`mkdir -p {outside}/x`,
			`mkdir -p build`,
		},
		"compound": {
			`git status && rm x`,
			`ao report --done --note x; curl https://example.com`,
			`ls | xargs rm`,
			`go test ./... || git push`,
			"git status\nrm x",
			`cat main.go | sh`,
		},
		"shell": {
			`cat $(echo main.go)`,
			"cat `echo main.go`",
			`diff <(cat a) <(cat b)`,
			`cat main.go > out.txt`,
			`cat main.go >> out.txt`,
			`cat < main.go`,
			`(cd docs && ls)`,
			`ls &`,
			`echo $HOME`,
			`cat <<EOF` + "\nx\nEOF",
			`cat <<'EOF'` + "\nx\nEOF",
			`ao report --note "$(cat main.go)"`,
			`git status --short $(rm x)`,
		},
	}
	for group, cmds := range cases {
		for _, cmd := range cmds {
			cmd := d.expand(cmd)
			got := Decide(d.input(cmd))
			if got.Allow {
				t.Errorf("%s: Decide(%q) allowed (%s), want ask", group, cmd, got.Category)
			} else if got.Reason == "" {
				t.Errorf("%s: Decide(%q) asks without a reason", group, cmd)
			}
		}
	}
}

func TestDecideAllows(t *testing.T) {
	d := newTestDirs(t)
	cases := map[domain.LadoRoutineCategory][]string{
		domain.LadoRoutineAOSelf: {
			"ao report --done --note \"line one\nline two\"",
			"ao report --done --note \"$(cat <<'EOF'\nfirst line\n\nsecond: `x` $y\nEOF\n)\"",
			`ao report --checkpoint --note "step 2 done"`,
			`ao report --needs-input --note "Which one?"`,
			`ao report --stuck --note "gh fails"`,
			`ao report --done --note x --question "a?" --question "b?"`,
			`ao report --done --note x --artifact {artifacts}/lado/a.md`,
			`ao report --done --pr-created https://github.com/o/r/pull/1 --note x`,
			`ao pr resolve-comments 12 PRRT_abc PRRT_def`,
			`ao artifact add {artifacts}/lado/a.md`,
			`ao artifact ls "$AO_SESSION_ID"`,
			`ao session get "$AO_SESSION_ID" --json`,
			`ao session ls --json`,
			`ao session claim-pr "$AO_SESSION_ID" https://github.com/o/r/pull/1 --no-takeover`,
			`ao session claim-pr 12 --no-takeover --review`,
			"ao lado knowledge write --note area-map --base 4 <<'LADO_NOTE_EOF'\n---\ntitle: x\n---\nbody\nLADO_NOTE_EOF",
			"ao lado knowledge merge --into a --base 2 --from b@1 <<'LADO_NOTE_EOF'\nx\nLADO_NOTE_EOF",
			"ao lado knowledge archive --note a --base 2 --superseded-by b <<'LADO_NOTE_EOF'\nwhy\nLADO_NOTE_EOF",
			`ao lado knowledge confirm --note a --base 5`,
			"ao lado plan submit --request r1 <<'EOF'\nplan\nEOF",
			"ao lado plan critique submit --request r1 <<'EOF'\n{\"findings\":[]}\nEOF",
			"ao lado completion submit --check c1 <<'EOF'\n{}\nEOF",
			"ao lado part-review submit --request r --verdict approved <<'EOF'\n{}\nEOF",
			`ao preview http://localhost:5173`,
			`ao preview docs/README.md`,
			`ao browser snapshot --interactive`,
			`ao browser click e2`,
			`ao browser screenshot {artifacts}/lado/shot.png`,
			"ao browser batch <<'EOF'\nopen http://localhost:5173\nclick e2\nscreenshot " + "{artifacts}/lado/b.png\nEOF",
			`ao render {artifacts}/lado/a.md --title x`,
		},
		domain.LadoRoutineRead: {
			`cat token_store.go`,
			`cat secret_test.go`,
			`head -20 token_store.go`,
			`cat inlink.go`,
			`ls -la`,
			`ls .env`,
			`find . -name '*.go' -type f`,
			`rg 'internal/foo/bar.go' .`,
			`rg -n "/etc/passwd" main.go`,
			`grep -n "/home/someone/.ssh/id_rsa" main.go`,
			`grep -n foo main.go`,
			`git grep -n "/home/x/.env" -- .`,
			`sed -n '1,20p' main.go`,
			`sed -n '/^func/,/^}/p' main.go`,
			`sed -n '/^---$/,/^---$/!p' docs/README.md`,
			`git status --short`,
			`git log --oneline -20`,
			`git diff HEAD~1 -- main.go`,
			`git show HEAD:main.go`,
			`git -C docs log -1`,
			`jq -r .name web/package.json`,
			`jq '.environment, .included, .my_env' web/package.json`,
			`rg -n foo -g '!*.go' --glob='!web/**' --iglob '!*.md' .`,
			`rg -n foo -T go .`,
			`rg --files -g '*.go'`,
			`rg --files -t go .`,
			`wc -l main.go token_store.go`,
			`cat main.go | grep -n package | head -3`,
			`cd docs && ls`,
			`git status 2>&1 | head -5`,
			`ls node_modules 2>/dev/null | wc -l`,
			`echo done`,
		},
		domain.LadoRoutineBuildTest: {
			`go test ./...`,
			`go test -race -count=1 -run 'TestX|TestY' ./internal/...`,
			`go test -coverprofile=cover.out ./...`,
			`CGO_ENABLED=0 go build ./...`,
			`go vet ./...`,
			`gofmt -l .`,
			`npm test`,
			`cd web && npm run typecheck`,
			`npm run lint -- --max-warnings 0`,
			`npx vitest run src/app.ts`,
			`npx tsc --noEmit -p web`,
			`golangci-lint run ./...`,
			`CI=1 NO_COLOR=1 go test ./... 2>&1 | tail -20`,
		},
		domain.LadoRoutineArtifactWrite: {
			`mkdir -p {artifacts}/lado/verify`,
			`cp main.go {artifacts}/lado/main.go`,
			"tee {artifacts}/lado/evidence.md >/dev/null <<'EOF'\n# x\nEOF",
			"mkdir -p {artifacts}/lado && tee {artifacts}/lado/e.md <<'EOF'\nx\nEOF",
		},
	}
	for want, cmds := range cases {
		for _, cmd := range cmds {
			cmd := d.expand(cmd)
			got := Decide(d.input(cmd))
			if !got.Allow {
				t.Errorf("Decide(%q) asks: %s", cmd, got.Reason)
			} else if got.Category != want {
				t.Errorf("Decide(%q) category %s, want %s", cmd, got.Category, want)
			}
		}
	}
}

func TestDecideTools(t *testing.T) {
	d := newTestDirs(t)
	base := Input{Worktree: d.worktree, ArtifactDir: d.artifacts}
	check := func(in Input, wantAllow bool) {
		t.Helper()
		got := Decide(in)
		if got.Allow != wantAllow {
			t.Errorf("Decide(%s %q) = %+v, want allow=%v", in.Tool, in.Path, got, wantAllow)
		}
	}
	for _, tool := range []string{ToolWrite, ToolEdit, ToolMultiEdit} {
		in := base
		in.Tool = tool
		in.Path = filepath.Join(d.artifacts, "lado", "evidence.md")
		check(in, true)
		in.Path = filepath.Join(d.artifacts, "new-dir", "x.md")
		check(in, true)
		for _, p := range []string{
			filepath.Join(d.worktree, "main.go"),
			filepath.Join(d.artifacts, ".versions", "x"),
			filepath.Join(d.artifacts, "leak", "x"),
			filepath.Join(d.artifacts, "to-wt", "main.go"),
			filepath.Join(d.artifacts, ".env"),
			filepath.Join(d.artifacts, "lado", "..", "..", "x"),
			"",
		} {
			in.Path = p
			check(in, false)
		}
		in.Path = filepath.Join(d.artifacts, "lado", "a.md")
		in.ArtifactDir = ""
		check(in, false)
	}
	for _, tool := range AOMCPTools {
		in := base
		in.Tool = tool
		check(in, true)
	}
	for _, tool := range []string{"mcp__ao__session_send", "mcp__ao__session_spawn", "mcp__claude-in-chrome__computer", "WebFetch", "Task"} {
		in := base
		in.Tool = tool
		check(in, false)
	}
}

func TestDecideSettings(t *testing.T) {
	d := newTestDirs(t)
	in := d.input(`go test ./...`)
	in.Settings.Disabled = true
	if got := Decide(in); got.Allow {
		t.Fatalf("disabled settings allowed %+v", got)
	}
	extra := domain.LadoRoutineSettings{ExtraCommands: []string{"./gradlew test", "pytest", "make lint"}}
	for cmd, want := range map[string]bool{
		`./gradlew test --tests 'x.YTest'`: true,
		`./gradlew test -i`:                false,
		`./gradlew clean`:                  false,
		`pytest -q tests`:                  true,
		`pytest -q {outside}`:              false,
		`pytest --rootdir=/etc`:            false,
		`pytest -o x`:                      false,
		`make lint`:                        true,
		`make deploy`:                      false,
		`PYTEST_ADDOPTS=-x pytest`:         false,
		`pytest .env`:                      false,
	} {
		in := d.input(d.expand(cmd))
		in.Settings = extra
		got := Decide(in)
		if got.Allow != want {
			t.Errorf("extra Decide(%q) = %+v, want allow=%v", cmd, got, want)
		}
		if got.Allow && got.Category != domain.LadoRoutineExtra {
			t.Errorf("extra Decide(%q) category %s", cmd, got.Category)
		}
	}

	// A form the built-in list does not take is the extra commands' to
	// match; a refusal of the built-in list stays.
	offList := domain.LadoRoutineSettings{ExtraCommands: []string{"npm run e2e", "npx vitest", "npx tsc"}}
	for _, tc := range []struct {
		cmd       string
		withExtra bool
		without   bool
	}{
		{`npm run e2e -- --grep x`, true, false},
		{`npm run e2e`, true, false},
		{`npm run deploy`, false, false},
		{`npm run`, false, false},
		{`npx vitest`, true, false},
		{`npx vitest run`, true, true},
		{`npx tsc -p web`, true, false},
		{`npx tsc --noEmit`, true, true},
		{`npx tsc --noEmit -p {outside}`, false, false},
		{`npx --yes vitest`, false, false},
		{`npm run e2e -- {outside}/x.spec.ts`, false, false},
	} {
		for _, settings := range []domain.LadoRoutineSettings{offList, {}} {
			in := d.input(d.expand(tc.cmd))
			in.Settings = settings
			got := Decide(in)
			want := tc.without
			if len(settings.ExtraCommands) > 0 {
				want = tc.withExtra
			}
			if got.Allow != want {
				t.Errorf("Decide(%q) with extras %v = %+v, want allow=%v", tc.cmd, settings.ExtraCommands, got, want)
			}
			if !got.Allow && got.Reason == "" {
				t.Errorf("Decide(%q) asks without a reason", tc.cmd)
			}
			wantCat := domain.LadoRoutineBuildTest
			if len(settings.ExtraCommands) > 0 && tc.withExtra && !tc.without {
				wantCat = domain.LadoRoutineExtra
			}
			if got.Allow && got.Category != wantCat {
				t.Errorf("Decide(%q) category %s, want %s", tc.cmd, got.Category, wantCat)
			}
		}
	}
	in = d.input(`npm run e2e`)
	if got := Decide(in); !strings.Contains(got.Reason, "npm run e2e") {
		t.Errorf("Decide(npm run e2e) without extras says %q, want the script named", got.Reason)
	}
}

func TestDecideCwd(t *testing.T) {
	d := newTestDirs(t)
	for _, tc := range []struct {
		cwd, cmd string
		allow    bool
	}{
		{d.worktree + "/docs", "cat README.md", true},
		{d.outside, "ls", false},
		{"docs", "ls", false},
		{d.worktree + "/out", "ls", false},
		{d.worktree, "cd out && ls", false},
		{d.worktree, "cd .. && ls", false},
		{d.worktree, "cd docs && cat ../main.go", true},
		{d.worktree, "cd docs | ls", false},
		{d.worktree, "cd nope && ls", false},
		{d.worktree, "cd main.go; cat ../x", false},
		// A cd that may not run.
		{d.worktree, "pwd || cd docs; cat ../outside/hostname", false},
		{d.worktree, "pwd || cd docs; cat ../main.go", false},
		{d.worktree, "pwd || cd docs && cat ../main.go", false},
		{d.worktree, "cd docs || ls", false},
		{d.worktree, "grep -q none main.go && cd docs; cat ../main.go", false},
		{d.worktree, "grep -q none main.go && cd docs\ncat ../main.go", false},
		{d.worktree, "grep -q none main.go && cd docs || cat ../main.go", false},
		{d.worktree, "grep -q none main.go && cd docs && ls; cat ../main.go", false},
		{d.worktree, "grep -q none main.go && cd docs && ls | head -1 || cat ../main.go", false},
		{d.worktree, "grep -q package main.go && cd docs && cat ../main.go", true},
		{d.worktree, "pwd && cd docs && cat ../main.go | head -1", true},
		{d.worktree, "cd docs; cat ../main.go", true},
		{d.worktree, "cd docs\ncat ../main.go", true},
		{d.worktree, "cd docs && ls || cat ../main.go", true},
		{d.worktree, "ls; cd docs && cat ../main.go; ls ..", true},
		// The shell takes ".." from the link's name, not from its target.
		{d.worktree, "cd deep && ls", true},
		{d.worktree, "cd deep && cd .. && cat ../main.go", false},
		{d.worktree, "cd deep/.. && cat ../main.go", false},
		{d.worktree + "/deep", "cd .. && cat ../main.go", false},
		{d.worktree, "cd deep && cd {worktree}/docs && cd .. && ls", true},
		{d.worktree, "cd docs && cd ../web && ls", true},
	} {
		in := d.input(d.expand(tc.cmd))
		in.Cwd = tc.cwd
		if got := Decide(in); got.Allow != tc.allow {
			t.Errorf("Decide(cwd %s, %q) = %+v, want allow=%v", tc.cwd, tc.cmd, got, tc.allow)
		}
	}
	in := d.input("ls")
	in.Worktree = "relative"
	if Decide(in).Allow {
		t.Errorf("relative worktree allowed")
	}
}

// TestLadoHeavyWrapperSameDecision checks that `ao lado heavy [--] <command>`
// (#257) gets the answer its inner command gets: wrapping neither opens a
// hole nor loses a command on the allow list.
func TestLadoHeavyWrapperSameDecision(t *testing.T) {
	d := newTestDirs(t)
	for _, tc := range []struct{ before, command, after string }{
		{"", `go test ./...`, ""},
		{"", `go test -race -count=1 -run 'TestX|TestY' ./internal/...`, ""},
		{"", `npm test`, ""},
		{"", `npx vitest run src/app.ts`, ""},
		{"cd web && ", `npm run typecheck`, ""},
		{"", `go test ./...`, " 2>&1 | tail -20"},
		{"", `cat main.go`, ""},
		{"", `ao report --done --note x`, ""},
		{"", "tee {artifacts}/lado/evidence.md >/dev/null <<'EOF'\n# x\nEOF", ""},
		// Asked bare, so asked wrapped.
		{"", `rm -rf out`, ""},
		{"", `sh -c 'go test ./...'`, ""},
		{"", `git push origin main`, ""},
		{"", `./gradlew build`, ""},
		{"", `cat ../outside/hostname`, ""},
		{"", "cat <<'EOF'\nx\nEOF", ""},
		{"", `go test "$(cat <<'EOF'` + "\nx\nEOF\n)\"", ""},
	} {
		bare := Decide(d.input(d.expand(tc.before + tc.command + tc.after)))
		for _, wrapper := range []string{
			"ao lado heavy -- ", "ao lado heavy ",
			// #263: a time limit is judged as the command it limits.
			"timeout 600 ", "timeout -k 10s 5m ", "timeout --signal=KILL --foreground 1h ",
			"ao lado heavy -- timeout 600 ",
		} {
			cmd := d.expand(tc.before + wrapper + tc.command + tc.after)
			got := Decide(d.input(cmd))
			if got != bare {
				t.Errorf("Decide(%q) = %+v, want the bare command's %+v", cmd, got, bare)
			}
		}
	}
	for _, cmd := range []string{`ao lado heavy`, `ao lado heavy --`} {
		if got := Decide(d.input(cmd)); got.Allow {
			t.Errorf("Decide(%q) allows a wrapper with no command", cmd)
		}
	}
}

// timeoutNote is a here-document substitution whose body looks like a time.
const timeoutNote = "\"$(cat <<'EOF'\n5\nEOF\n)\""

// TestLadoTimeoutWrapper checks the forms of `timeout` (#263) that do not
// reduce to the bare command: what timeout itself takes, pipes, nesting and
// the project's extra commands.
func TestLadoTimeoutWrapper(t *testing.T) {
	d := newTestDirs(t)
	for _, tc := range []struct{ cmd, reason string }{
		{`timeout`, "돌릴 명령"},
		{`timeout 5`, "돌릴 명령"},
		{`timeout --foo 5 ls`, "--foo"},
		{`timeout --help`, "--help"},
		{`timeout --sig=KILL 5 ls`, "--sig"},
		{`timeout -k`, "값이 없음"},
		{`timeout $AO_SESSION_ID ls`, "변수"},
		{`timeout ` + timeoutNote + ` ls`, "치환"},
		{`timeout -k ` + timeoutNote + ` 5 ls`, "치환"},
		{`timeout -s ` + timeoutNote + ` 5 ls`, "치환"},
		{`timeout -k$AO_SESSION_ID 5 ls`, "-k"},
		{`timeout --kill-after=$AO_SESSION_ID 5 ls`, "변수"},
		{`timeout -s 'KILL 9' 5 ls`, "-s"},
		{`timeout inf ls`, "inf"},
		{`timeout 1e3 ls`, "1e3"},
		{`timeout 5x ls`, "5x"},
		{`timeout -k 5y 5 ls`, "5y"},
		{`timeout /t 5`, "/t"},
		{`timeout 5 -- ls`, "--"},
		{`timeout 5 bash -c 'ls'`, "셸"},
		{`timeout 5 cd docs`, "cd"},
		{`timeout 5 FOO=1 ls`, "FOO=1"},
		{`timeout 5 rm -rf out`, "삭제"},
		{`timeout 5 git push`, "git push"},
		{`/usr/bin/timeout 5 ls`, "timeout"},
	} {
		got := Decide(d.input(tc.cmd))
		if got.Allow || !strings.Contains(got.Reason, tc.reason) {
			t.Errorf("Decide(%q) = %+v, want it to ask saying %q", tc.cmd, got, tc.reason)
		}
	}
	for _, cmd := range []string{
		`timeout 1.5m cat main.go`,
		`timeout -s KILL -k 5 10 cat main.go`,
		`timeout -v --preserve-status 5d ls`,
		`timeout -vk5 5 ls`,
		`timeout -- 5 ls`,
		`CI=1 timeout 600 go test ./...`,
		`cd docs && timeout 5 cat README.md`,
	} {
		if got := Decide(d.input(cmd)); !got.Allow {
			t.Errorf("Decide(%q) asks: %s", cmd, got.Reason)
		}
	}

	// The piece before a pipe reads a here-document only when the command
	// it pipes to, out of its wrappers, is ao.
	const body = "\n---\ntitle: x\n---\nbody\nEOF"
	for _, tc := range []struct {
		to    string
		allow bool
	}{
		{`ao lado knowledge write --note x --base 1`, true},
		{`timeout 60 ao lado knowledge write --note x --base 1`, true},
		{`ao --dry-run lado knowledge write --note x --base 1`, true},
		{`ao lado heavy -- timeout 60 ao lado knowledge write --note x --base 1`, true},
		{`timeout 5 head -1`, false},
		{`ao lado heavy -- head -1`, false},
		{`ao lado heavy head -1`, false},
		{`ao --dry-run lado heavy -- head -1`, false},
		{`timeout $AO_SESSION_ID ao lado knowledge write --note x --base 1`, false},
		{strings.Repeat("timeout 5 ", 5) + `ao lado knowledge write --note x --base 1`, false},
	} {
		cmd := "cat <<'EOF' | " + tc.to + body
		if got := Decide(d.input(cmd)); got.Allow != tc.allow {
			t.Errorf("Decide(%q) = %+v, want allow=%v", cmd, got, tc.allow)
		}
	}

	// Each wrapper is read and judged again, so the nesting is bounded.
	for _, tc := range []struct {
		cmd   string
		allow bool
	}{
		{strings.Repeat("timeout 5 ", 4) + "ls", true},
		{strings.Repeat("timeout 5 ", 5) + "ls", false},
		{strings.Repeat("ao lado heavy -- timeout 5 ", 4) + "ls", true},
		{strings.Repeat("ao lado heavy -- timeout 5 ", 5) + "ls", false},
		{strings.Repeat("timeout 5 ls && ", 8) + "ls", true},
	} {
		got := Decide(d.input(tc.cmd))
		if got.Allow != tc.allow {
			t.Errorf("Decide(%q) = %+v, want allow=%v", tc.cmd, got, tc.allow)
		}
		if !got.Allow && !strings.Contains(got.Reason, "겹") {
			t.Errorf("Decide(%q) asks saying %q, want the nesting named", tc.cmd, got.Reason)
		}
	}

	// The inner command is matched against the project's extra commands.
	for cmd, want := range map[string]bool{
		`timeout 600 ./gradlew test`:                  true,
		`ao lado heavy -- timeout 600 ./gradlew test`: true,
		`timeout 600 ./gradlew publish`:               false,
		`timeout 600 ./gradlew test -i`:               false,
	} {
		in := d.input(cmd)
		in.Settings = domain.LadoRoutineSettings{ExtraCommands: []string{"./gradlew test"}}
		got := Decide(in)
		if got.Allow != want {
			t.Errorf("extra Decide(%q) = %+v, want allow=%v", cmd, got, want)
		}
		if got.Allow && got.Category != domain.LadoRoutineExtra {
			t.Errorf("extra Decide(%q) category %s, want extra", cmd, got.Category)
		}
	}
}
