package ladoheavy

import (
	"slices"
	"strings"
)

// Heavy reports whether one command needs a turn. argv is the command's
// words with wrappers such as `ao lado heavy --` already cut off; splitting a
// shell line into commands is the caller's job. planCommands are the plan's
// test_commands, split the same way.
//
// A known tool decides by its own rule: a whole build, a whole test run, or a
// test whose name says container or integration is heavy, and a run narrowed
// to some packages, files or tests is not, even when the plan lists it, so
// the tests a worker runs often do not wait behind a long build. A command no
// rule knows is heavy when the plan lists the same words. Commands that only
// look around or move about (cd, git, grep and the like) are never heavy.
func Heavy(argv []string, planCommands [][]string) bool {
	argv = withoutAssignments(argv)
	if len(argv) == 0 {
		return false
	}
	program := programName(argv[0])
	if neverHeavy[program] {
		return false
	}
	switch toolVerdict(program, argv[1:]) {
	case verdictHeavy:
		return true
	case verdictLight:
		return false
	case verdictUnknown:
	}
	for _, planned := range planCommands {
		if sameCommand(argv, planned) {
			return true
		}
	}
	return false
}

type verdict int

const (
	verdictUnknown verdict = iota
	verdictLight
	verdictHeavy
)

func heavyIf(heavy bool) verdict {
	if heavy {
		return verdictHeavy
	}
	return verdictLight
}

// neverHeavy are programs that are not builds or tests, even when a plan's
// test_commands line holds them (`cd backend && …`, `git diff --check`).
var neverHeavy = setOf(
	".", "[", "ao", "awk", "basename", "cat", "cd", "chmod", "cmp", "command", "cp", "curl",
	"date", "df", "diff", "dirname", "du", "echo", "egrep", "exit", "export", "false", "fgrep",
	"find", "gh", "git", "glab", "grep", "head", "jq", "kill", "ln", "ls", "mkdir", "mv",
	"popd", "printf", "ps", "pushd", "pwd", "read", "rg", "rm", "rmdir", "sed", "set",
	"sleep", "sort", "source", "stat", "tail", "tar", "tee", "test", "touch", "true", "type",
	"uniq", "unset", "unzip", "wc", "wget", "which", "zip",
)

func setOf(words ...string) map[string]bool {
	set := make(map[string]bool, len(words))
	for _, word := range words {
		set[word] = true
	}
	return set
}

// programName is a program's file name in lower case without a Windows
// launcher extension, so `./gradlew`, `gradlew.bat` and `C:\x\GRADLEW.BAT`
// all read "gradlew".
func programName(program string) string {
	name := strings.ToLower(baseName(program))
	for _, ext := range []string{".exe", ".cmd", ".bat", ".ps1"} {
		if trimmed, ok := strings.CutSuffix(name, ext); ok {
			return trimmed
		}
	}
	return name
}

// withoutAssignments drops leading NAME=value words, which set the
// command's environment.
func withoutAssignments(argv []string) []string {
	for len(argv) > 0 && isAssignment(argv[0]) {
		argv = argv[1:]
	}
	return argv
}

func isAssignment(word string) bool {
	name, _, ok := strings.Cut(word, "=")
	if !ok || name == "" {
		return false
	}
	for i, r := range name {
		letter := r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z'
		digit := i > 0 && r >= '0' && r <= '9'
		if !letter && !digit {
			return false
		}
	}
	return true
}

// sameCommand compares a command with a planned one word for word, reading
// the program by programName.
func sameCommand(argv, planned []string) bool {
	planned = withoutAssignments(planned)
	if len(planned) == 0 || len(planned) != len(argv) || programName(planned[0]) != programName(argv[0]) {
		return false
	}
	return slices.Equal(argv[1:], planned[1:])
}

func toolVerdict(program string, args []string) verdict {
	switch program {
	case "go":
		return goVerdict(args)
	case "gradlew", "gradle":
		return gradleVerdict(args)
	case "mvn", "mvnw":
		return mavenVerdict(args)
	case "npm", "pnpm", "yarn", "bun":
		return packageManagerVerdict(program, args)
	case "npx", "pnpx", "bunx":
		return npxVerdict(args)
	case "vitest", "jest", "mocha", "playwright":
		return runnerVerdict(program, args)
	case "pytest":
		return pytestVerdict(args)
	case "python", "python3", "py":
		if len(args) >= 2 && args[0] == "-m" && args[1] == "pytest" {
			return pytestVerdict(args[2:])
		}
	case "cargo":
		return cargoVerdict(args)
	case "dotnet":
		return dotnetVerdict(args)
	case "bazel", "bazelisk":
		return bazelVerdict(args)
	}
	return verdictUnknown
}

// parsed is a command line split by a tool's options.
type parsed struct {
	positional []string
	flags      []string
	// afterDashes are the words after a lone "--".
	afterDashes []string
}

// parseArgs splits args into positionals and options. An option named in
// valued takes the next word as its value unless it carries "=value".
func parseArgs(args []string, valued map[string]bool) parsed {
	var p parsed
	for i := 0; i < len(args); i++ {
		word := args[i]
		switch {
		case word == "--":
			p.afterDashes = args[i+1:]
			return p
		case strings.HasPrefix(word, "-") && len(word) > 1:
			p.flags = append(p.flags, word)
			if valued[word] && i+1 < len(args) {
				i++
			}
		default:
			p.positional = append(p.positional, word)
		}
	}
	return p
}

// has reports whether one of names was given, alone or as name=value.
func (p parsed) has(names ...string) bool {
	for _, flag := range p.flags {
		for _, name := range names {
			if flag == name || strings.HasPrefix(flag, name+"=") {
				return true
			}
		}
	}
	return false
}

var goValued = setOf(
	"-C", "-asmflags", "-bench", "-benchtime", "-blockprofile", "-count", "-covermode", "-coverpkg",
	"-coverprofile", "-cpu", "-cpuprofile", "-exec", "-fuzz", "-fuzztime", "-gcflags", "-ldflags",
	"-list", "-memprofile", "-mod", "-modfile", "-mutexprofile", "-o", "-outputdir", "-overlay",
	"-p", "-parallel", "-pgo", "-pkgdir", "-run", "-shuffle", "-skip", "-tags", "-timeout",
	"-toolexec", "-trace",
)

// goVerdict: build, test, vet and install are heavy over a `...` or `all`
// pattern and narrow over named packages.
func goVerdict(args []string) verdict {
	if len(args) == 0 {
		return verdictUnknown
	}
	switch args[0] {
	case "build", "test", "vet", "install":
	default:
		return verdictUnknown
	}
	rest := args[1:]
	if i := slices.Index(rest, "-args"); i >= 0 {
		rest = rest[:i]
	}
	for _, pkg := range parseArgs(rest, goValued).positional {
		if strings.Contains(pkg, "...") || pkg == "all" {
			return verdictHeavy
		}
	}
	return verdictLight
}

var gradleValued = setOf(
	"-x", "--exclude-task", "--tests", "-p", "--project-dir", "-I", "--init-script", "-c",
	"--settings-file", "-g", "--gradle-user-home", "--console", "--max-workers", "--warning-mode",
	"-b", "--build-file", "--include-build", "--priority", "-D", "-P", "--system-prop", "--project-prop",
)

// gradleVerdict: build, assemble and check are heavy, a test task is heavy
// unless --tests narrows it, and a task whose name says container or
// integration is always heavy.
func gradleVerdict(args []string) verdict {
	p := parseArgs(args, gradleValued)
	filtered := p.has("--tests")
	for _, task := range p.positional {
		name := strings.ToLower(task[strings.LastIndex(task, ":")+1:])
		switch {
		case strings.Contains(name, "container") || strings.Contains(name, "integration"):
			return verdictHeavy
		case name == "build" || name == "assemble" || name == "check" || name == "buildneeded" || name == "builddependents":
			return verdictHeavy
		case !filtered && (strings.HasSuffix(name, "test") || strings.HasSuffix(name, "tests")):
			return verdictHeavy
		}
	}
	return verdictLight
}

var mavenValued = setOf("-pl", "--projects", "-f", "--file", "-s", "--settings", "-T", "--threads", "-rf", "--resume-from", "-P", "--activate-profiles")

// mavenVerdict: a phase that runs the tests or packages is heavy unless
// -Dtest or -pl narrows it.
func mavenVerdict(args []string) verdict {
	p := parseArgs(args, mavenValued)
	if p.has("-Dtest", "-Dit.test", "-pl", "--projects") {
		return verdictLight
	}
	for _, goal := range p.positional {
		switch goal {
		case "test", "package", "verify", "install", "deploy", "integration-test":
			return verdictHeavy
		}
	}
	return verdictLight
}

// heavyScripts are package.json scripts heavy by name.
var heavyScripts = setOf("test", "build", "e2e", "lint", "check", "ci", "verify")

// testRunners are runners a package manager may start by name.
var testRunners = setOf("vitest", "jest", "mocha", "playwright")

var packageManagerValued = setOf("-w", "--workspace", "--filter", "-F", "--prefix", "-C", "--dir", "--cwd")

// packageManagerVerdict reads `npm test`, `npm run <script>`, `yarn <script>`
// and the exec forms. A heavy script is heavy unless more words narrow it;
// another script is for the plan to say.
func packageManagerVerdict(manager string, args []string) verdict {
	p := parseArgs(args, packageManagerValued)
	if len(p.positional) == 0 {
		return verdictUnknown
	}
	sub, rest := p.positional[0], p.positional[1:]
	var script string
	switch sub {
	case "test", "t", "tst":
		script = "test"
	case "run", "run-script":
		if len(rest) == 0 {
			return verdictUnknown
		}
		script, rest = rest[0], rest[1:]
	case "exec", "dlx", "x":
		return npxVerdict(afterWord(args, sub))
	default:
		if testRunners[sub] && manager != "npm" {
			return runnerVerdict(sub, afterWord(args, sub))
		}
		if manager == "npm" {
			return verdictUnknown
		}
		script = sub
	}
	if !heavyScript(script) {
		return verdictUnknown
	}
	if len(rest) > 0 || len(parseArgs(p.afterDashes, nil).positional) > 0 {
		return verdictLight
	}
	return verdictHeavy
}

func heavyScript(script string) bool {
	if heavyScripts[script] {
		return true
	}
	for _, prefix := range []string{"test:", "build:", "e2e:"} {
		if strings.HasPrefix(script, prefix) {
			return true
		}
	}
	return false
}

// afterWord is args after the first word equal to word.
func afterWord(args []string, word string) []string {
	if i := slices.Index(args, word); i >= 0 {
		return args[i+1:]
	}
	return nil
}

// npxVerdict skips npx's own options and reads the program it starts.
func npxVerdict(args []string) verdict {
	for i := 0; i < len(args); i++ {
		word := args[i]
		switch {
		case word == "--":
			continue
		case word == "-p" || word == "--package" || word == "-c" || word == "--call":
			i++
		case strings.HasPrefix(word, "-"):
		default:
			program := programName(word)
			if at := strings.LastIndex(program, "@"); at > 0 {
				program = program[:at]
			}
			return toolVerdict(program, args[i+1:])
		}
	}
	return verdictUnknown
}

var runnerValued = setOf(
	"-c", "--config", "-r", "--root", "--dir", "--project", "--reporter", "--reporters", "--outputFile",
	"--output", "--pool", "--environment", "--maxWorkers", "--minWorkers", "-w", "-j", "--workers",
	"--retries", "--timeout", "--grep-invert", "--selectProjects", "--require", "--spec",
	"-t", "--testNamePattern", "-g", "--grep", "--shard", "--testPathPattern",
)

// runnerVerdict: a test runner over the whole suite is heavy; files, a
// name filter or a shard narrow it.
func runnerVerdict(runner string, args []string) verdict {
	p := parseArgs(args, runnerValued)
	positional := p.positional
	switch runner {
	case "vitest":
		if len(positional) > 0 {
			switch positional[0] {
			case "run", "watch", "dev":
				positional = positional[1:]
			case "related", "list", "bench", "init":
				return verdictLight
			}
		}
	case "playwright":
		if len(positional) == 0 || positional[0] != "test" {
			return verdictLight
		}
		positional = positional[1:]
	}
	if len(positional) > 0 || p.has("-t", "--testNamePattern", "-g", "--grep", "--shard",
		"--testPathPattern", "--listTests", "--list", "--last-failed", "--help", "-h", "--version", "-v") {
		return verdictLight
	}
	return verdictHeavy
}

var pytestValued = setOf("-k", "-m", "-c", "--rootdir", "-p", "-n", "--numprocesses", "--maxfail", "--tb", "-o", "--junitxml", "--basetemp")

// pytestVerdict: pytest with no paths and no -k runs everything.
func pytestVerdict(args []string) verdict {
	p := parseArgs(args, pytestValued)
	return heavyIf(len(p.positional) == 0 && !p.has("-k", "--lf", "--last-failed", "--co", "--collect-only"))
}

var cargoValued = setOf(
	"-p", "--package", "--bin", "--test", "--bench", "--example", "--features", "-F", "--target",
	"-j", "--jobs", "--manifest-path", "--profile", "--target-dir", "--exclude", "--color",
)

// cargoVerdict: build, test, check, clippy and bench are heavy unless a
// package, a target or a test filter narrows them.
func cargoVerdict(args []string) verdict {
	if len(args) == 0 {
		return verdictUnknown
	}
	switch args[0] {
	case "build", "b", "test", "t", "check", "c", "clippy", "bench":
	default:
		return verdictUnknown
	}
	p := parseArgs(args[1:], cargoValued)
	narrowed := len(p.positional) > 0 || len(parseArgs(p.afterDashes, nil).positional) > 0 ||
		p.has("-p", "--package", "--bin", "--test", "--bench", "--example", "--lib", "--doc")
	return heavyIf(!narrowed)
}

// dotnetVerdict: build, test and publish are heavy unless --filter narrows
// the tests.
func dotnetVerdict(args []string) verdict {
	if len(args) == 0 {
		return verdictUnknown
	}
	switch args[0] {
	case "build", "test", "publish":
	default:
		return verdictUnknown
	}
	return heavyIf(!parseArgs(args[1:], setOf("--filter")).has("--filter"))
}

// bazelVerdict: build and test over a `...` or `:all` target are heavy.
func bazelVerdict(args []string) verdict {
	if len(args) == 0 {
		return verdictUnknown
	}
	switch args[0] {
	case "build", "test":
	default:
		return verdictUnknown
	}
	for _, target := range parseArgs(args[1:], nil).positional {
		if strings.Contains(target, "...") || strings.HasSuffix(target, ":all") || strings.HasSuffix(target, ":*") {
			return verdictHeavy
		}
	}
	return verdictLight
}
