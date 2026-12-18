package ladoroutine

import (
	"fmt"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// rules are the built-in commands by name.
var rules = map[string]rule{}

const build = domain.LadoRoutineBuildTest

func init() {
	rules["go"] = ruleGo
	rules["gofmt"] = ruleGofmt
	rules["npm"] = ruleNpm
	rules["npx"] = ruleNpx
	rules["golangci-lint"] = ruleGolangciLint
	rules["mkdir"] = ruleMkdir
	rules["cp"] = ruleCp
	rules["tee"] = ruleTee
}

// go test, go build, go vet

var goWriteDenied = map[string]string{
	"-o":          "결과 파일을 쓰는 플래그",
	"-exec":       "테스트 바이너리를 다른 프로그램으로 실행하는 플래그",
	"-toolexec":   "컴파일 도구를 다른 프로그램으로 실행하는 플래그",
	"-vettool":    "다른 분석 프로그램을 실행하는 플래그",
	"-ldflags":    "링커 플래그를 바꾸는 플래그",
	"-gcflags":    "컴파일러 플래그를 바꾸는 플래그",
	"-asmflags":   "어셈블러 플래그를 바꾸는 플래그",
	"-overlay":    "소스 파일을 바꿔 끼우는 플래그",
	"-modfile":    "다른 go.mod 를 읽는 플래그",
	"-pkgdir":     "설치 폴더를 바꾸는 플래그",
	"-C":          "작업 폴더를 바꾸는 플래그",
	"-args":       "나머지를 테스트 바이너리에 넘기는 플래그",
	"-c":          "테스트 바이너리를 파일로 쓰는 플래그",
	"-cpuprofile": "프로파일 파일을 쓰는 플래그", "-memprofile": "프로파일 파일을 쓰는 플래그",
	"-blockprofile": "프로파일 파일을 쓰는 플래그", "-mutexprofile": "프로파일 파일을 쓰는 플래그",
	"-trace": "추적 파일을 쓰는 플래그", "-outputdir": "결과 폴더를 바꾸는 플래그",
	"-fuzz": "퍼징은 오래 돌고 testdata 에 쓴다",
}

var goBuildNoArg = []string{"-v", "-race", "-trimpath", "-a", "-n", "-x", "-cover", "-msan", "-asan", "-buildvcs", "-work"}
var goBuildWithArg = []string{"-tags", "-mod", "-p", "-covermode", "-coverpkg"}

var goSpecs = map[string]flagSpec{
	"test": {
		noArg:   append([]string{"-short", "-failfast", "-json", "-benchmem"}, goBuildNoArg...),
		withArg: append([]string{"-count", "-run", "-skip", "-timeout", "-coverprofile", "-cpu", "-parallel", "-bench", "-benchtime", "-shuffle", "-list", "-vet", "-fullpath"}, goBuildWithArg...),
		denied:  goWriteDenied,
		goStyle: true,
	},
	"build": {noArg: goBuildNoArg, withArg: goBuildWithArg, denied: goWriteDenied, goStyle: true},
	"vet":   {noArg: []string{"-json"}, withArg: []string{"-tags", "-mod"}, denied: goWriteDenied, goStyle: true},
}

func ruleGo(c *pieceCtx) (domain.LadoRoutineCategory, string, bool) {
	if len(c.args) == 0 {
		return build, "", false
	}
	sub := c.args[0].Text
	spec, ok := goSpecs[sub]
	if !ok {
		return build, "", false
	}
	a, r := parseFlags("go "+sub, c.args[1:], spec)
	if r != "" {
		return build, r, true
	}
	for _, f := range a.values("-coverprofile") {
		if r := c.j.checkPath(f.Value.Text, c.cwd, secretIfExists); r != "" {
			return build, r, true
		}
	}
	return build, c.j.checkPackages(a.Pos, c.cwd), true
}

// checkPackages checks go package arguments: a relative or absolute one
// ("./...", "../x") must stay in the worktree; an import path is not a
// file.
func (j *judge) checkPackages(pkgs []Word, cwd string) string {
	for _, w := range pkgs {
		t := w.Text
		if !strings.HasPrefix(t, ".") && !strings.HasPrefix(t, "/") {
			continue
		}
		t = strings.TrimSuffix(strings.TrimSuffix(t, "..."), "/")
		if t == "" {
			t = "."
		}
		if r := j.checkPath(t, cwd, secretIfExists); r != "" {
			return r
		}
	}
	return ""
}

var gofmtSpec = flagSpec{
	noArg:  []string{"-l", "-d", "-s", "-e"},
	denied: map[string]string{"-w": "파일을 고쳐 쓰는 플래그", "-r": "고쳐 쓰기 규칙 플래그"},
}

func ruleGofmt(c *pieceCtx) (domain.LadoRoutineCategory, string, bool) {
	a, r := parseFlags("gofmt", c.args, gofmtSpec)
	if r != "" {
		return build, r, true
	}
	if !a.has("-l", "-d") {
		return build, "'gofmt' 는 -l·-d 로만 허용 (그 밖에는 출력이 길거나 쓰기 플래그가 섞임)", true
	}
	return build, c.j.checkPaths(a.Pos, c.cwd, secretIfExists), true
}

// npm test, npm run test|typecheck|lint|build

var npmScripts = []string{"test", "typecheck", "lint", "build"}

var npmSpec = flagSpec{
	noArg:            []string{"--silent", "-s", "--if-present"},
	withArg:          []string{"--prefix"},
	stopAtPositional: true,
}

func ruleNpm(c *pieceCtx) (domain.LadoRoutineCategory, string, bool) {
	a, r := parseFlags("npm", c.args, npmSpec)
	if len(a.Pos) == 0 && r == "" {
		return build, "", false
	}
	if r != "" {
		return build, r, true
	}
	for _, f := range a.values("--prefix") {
		if r := c.j.checkPath(f.Value.Text, c.cwd, secretNever); r != "" {
			return build, r, true
		}
	}
	sub := a.Pos[0].Text
	rest := a.Pos[1:]
	switch sub {
	case "test", "t":
	case "run", "run-script":
		if len(rest) == 0 || !contains(npmScripts, rest[0].Text) {
			script := ""
			if len(rest) > 0 {
				script = rest[0].Text
			}
			return build, fmt.Sprintf("'npm run %s' 는 자동 허용 목록에 없음 (test·typecheck·lint·build 만; 다른 스크립트는 프로젝트 추가 명령으로)", script), false
		}
		rest = rest[1:]
	default:
		return build, "", false
	}
	if len(rest) > 0 && rest[0].Text == "--" {
		rest = rest[1:]
	}
	return build, c.j.checkToolArgs(rest, c.cwd), true
}

// checkToolArgs checks arguments passed on to a test runner or linter: no
// write or exec flag, and paths in the worktree.
func (j *judge) checkToolArgs(args []Word, cwd string) string {
	for _, w := range args {
		if w.HeredocSubst {
			return "'$(cat <<...)' 치환은 허용하지 않음"
		}
		t := w.Text
		if strings.HasPrefix(t, "-") && t != "-" {
			name, val, hasEq := strings.Cut(t, "=")
			if contains(genericDenied, name) {
				return fmt.Sprintf("'%s' 는 파일을 쓰거나 설정·프로그램을 바꾸는 플래그라 묻는다", name)
			}
			if hasEq {
				if r := j.checkPath(val, cwd, secretIfExists); r != "" {
					return r
				}
			}
			continue
		}
		if r := j.checkPath(t, cwd, secretIfExists); r != "" {
			return r
		}
	}
	return ""
}

// npx vitest run, npx tsc --noEmit

var tscSpec = flagSpec{
	noArg:   []string{"--noEmit", "--pretty", "--listFiles", "--extendedDiagnostics", "--strict"},
	withArg: []string{"-p", "--project"},
}

func ruleNpx(c *pieceCtx) (domain.LadoRoutineCategory, string, bool) {
	if len(c.args) == 0 {
		return build, "", false
	}
	if strings.HasPrefix(c.args[0].Text, "-") {
		return build, fmt.Sprintf("'npx %s' 는 패키지를 받아 실행할 수 있는 플래그라 묻는다", c.args[0].Text), true
	}
	switch c.args[0].Text {
	case "vitest":
		if len(c.args) < 2 || c.args[1].Text != "run" {
			return build, "'npx vitest' 는 'run' 으로만 허용 (감시 모드는 끝나지 않음)", false
		}
		return build, c.j.checkToolArgs(c.args[2:], c.cwd), true
	case "tsc":
		a, r := parseFlags("npx tsc", c.args[1:], tscSpec)
		if r != "" {
			return build, r, true
		}
		if !a.has("--noEmit") {
			return build, "'npx tsc' 는 --noEmit 으로만 허용 (그 밖에는 파일을 쓴다)", false
		}
		if len(a.Pos) > 0 {
			return build, "'npx tsc --noEmit' 에 파일 인자는 허용하지 않음", false
		}
		for _, f := range a.values("-p", "--project") {
			if r := c.j.checkPath(f.Value.Text, c.cwd, secretNever); r != "" {
				return build, r, true
			}
		}
		return build, "", true
	}
	return build, "", false
}

var golangciSpec = flagSpec{
	noArg:   []string{"-v", "--verbose", "--fast", "--new", "--allow-parallel-runners"},
	withArg: []string{"--timeout", "--new-from-rev", "--build-tags", "-j", "--concurrency"},
	denied: map[string]string{
		"-c": "다른 설정 파일을 읽는 플래그", "--config": "다른 설정 파일을 읽는 플래그",
		"--fix": "파일을 고쳐 쓰는 플래그",
	},
}

func ruleGolangciLint(c *pieceCtx) (domain.LadoRoutineCategory, string, bool) {
	if len(c.args) == 0 || c.args[0].Text != "run" {
		return build, "", false
	}
	a, r := parseFlags("golangci-lint run", c.args[1:], golangciSpec)
	if r != "" {
		return build, r, true
	}
	return build, c.j.checkPackages(a.Pos, c.cwd), true
}

// Writes to the artifact folder: mkdir -p, cp, tee.

const artifactWrite = domain.LadoRoutineArtifactWrite

var mkdirSpec = flagSpec{noArg: []string{"-p", "-v", "--parents", "--verbose"}}

func ruleMkdir(c *pieceCtx) (domain.LadoRoutineCategory, string, bool) {
	a, r := parseFlags("mkdir", c.args, mkdirSpec)
	if r != "" {
		return artifactWrite, r, true
	}
	if len(a.Pos) == 0 {
		return artifactWrite, "'mkdir' 의 폴더가 없음", true
	}
	for _, w := range a.Pos {
		if r := c.j.artifactTarget(w.Text, c.cwd); r != "" {
			return artifactWrite, r, true
		}
	}
	return artifactWrite, "", true
}

var cpSpec = flagSpec{
	noArg: []string{"-v", "-p", "-n", "-f", "--verbose", "--no-clobber", "--force"},
	denied: map[string]string{
		"-r": "폴더를 통째로 복사하는 플래그", "-R": "폴더를 통째로 복사하는 플래그", "--recursive": "폴더를 통째로 복사하는 플래그",
		"-a": "폴더를 통째로 복사하는 플래그", "--archive": "폴더를 통째로 복사하는 플래그",
		"-t": "대상 폴더를 앞에 두는 플래그", "--target-directory": "대상 폴더를 앞에 두는 플래그",
		"-l": "링크를 만드는 플래그", "-s": "링크를 만드는 플래그", "-L": "링크를 따라가는 플래그",
	},
}

func ruleCp(c *pieceCtx) (domain.LadoRoutineCategory, string, bool) {
	a, r := parseFlags("cp", c.args, cpSpec)
	if r != "" {
		return artifactWrite, r, true
	}
	if len(a.Pos) < 2 {
		return artifactWrite, "'cp' 는 원본과 대상이 있어야 함", true
	}
	dest := a.Pos[len(a.Pos)-1]
	if r := c.j.artifactTarget(dest.Text, c.cwd); r != "" {
		return artifactWrite, r, true
	}
	return artifactWrite, c.j.checkPaths(a.Pos[:len(a.Pos)-1], c.cwd, secretAlways), true
}

var teeSpec = flagSpec{noArg: []string{"-a", "--append", "-i"}}

func ruleTee(c *pieceCtx) (domain.LadoRoutineCategory, string, bool) {
	a, r := parseFlags("tee", c.args, teeSpec)
	if r != "" {
		return artifactWrite, r, true
	}
	for _, w := range a.Pos {
		if r := c.j.artifactTarget(w.Text, c.cwd); r != "" {
			return artifactWrite, r, true
		}
	}
	c.stdinOK = true
	return artifactWrite, "", true
}
