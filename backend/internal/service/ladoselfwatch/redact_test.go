package ladoselfwatch

import (
	"context"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// redactSecrets are what must not leave the developer's machine. The
// tokens are built from pieces so no scanner takes them for real ones.
func redactSecrets() []string {
	return []string{
		"Acme Corp", "ACME CORP",
		string(fileOtherProject), "Billing Portal",
		fileOtherPath,
		"git.internal.example.test", "acme-team", "billing.git",
		"gitlab.example.test", "infra-team",
		"192.0.2.10", "198.51.100.7", "2001:db8::1",
		"ghp" + "_" + strings.Repeat("a1B2", 9),
		"glpat" + "-" + strings.Repeat("x9Y8", 5),
		"dev@example.test",
		fileSelfPath,
	}
}

// redactLeakyText carries every secret, the way a log line or an analysis
// report might.
func redactLeakyText() string {
	s := redactSecrets()
	return strings.Join([]string{
		"Acme Corp customer hit it; acme corp again",
		"project secret-proj (Billing Portal) at " + fileOtherPath + "/main.go:3",
		"push to ssh://git@git.internal.example.test:2222/acme-team/billing.git failed",
		"mirror https://gitlab.example.test/infra-team/deploy.git",
		"dial 192.0.2.10:443 and 198.51.100.7, then [2001:db8::1]:80",
		"token " + s[11] + " and " + s[12],
		"mail dev@example.test",
		"at " + fileSelfPath + "/backend/x.go:12",
	}, "\n")
}

func redactRequireClean(t *testing.T, name, text string) {
	t.Helper()
	for _, secret := range redactSecrets() {
		if strings.Contains(strings.ToLower(text), strings.ToLower(secret)) {
			t.Fatalf("%s has %q:\n%s", name, secret, text)
		}
	}
}

func redactHarness(t *testing.T) *fileHarness {
	t.Helper()
	h := fileNewHarness(t)
	h.svc.deps.Projects = fileFakeProjects{
		string(fileSelfProject): {{RepoOriginURL: "https://gitlab.example.test/infra-team/deploy.git"}},
	}
	return h
}

func TestRedactTheIssueHidesWhatIsNotTheIssues(t *testing.T) {
	h := redactHarness(t)
	h.analyzing(1)
	h.store.setIncident(1, func(inc *domain.LadoSelfIncident) {
		inc.Kind = "Acme Corp sync to secret-proj failed"
		inc.Location = fileOtherPath + "/sync.go"
		inc.Samples = strings.Split(redactLeakyText(), "\n")
	})
	report := fileReport(1, "", true) + "\n## 메모\n" + redactLeakyText() + "\n"
	if _, err := h.svc.SubmitReport(context.Background(), 1, fileSession, report); err != nil {
		t.Fatalf("SubmitReport: %v", err)
	}
	in := h.tasks.lastCreate(t)
	redactRequireClean(t, "title", in.Title)
	redactRequireClean(t, "body", in.Body)
	if !strings.HasPrefix(in.Title, "[upstream 후보] 자가 개선: ") {
		t.Fatalf("title = %q", in.Title)
	}
	for _, want := range []string{"## 원인 후보", "`backend/internal/service/chat/send.go:42`", "backend/x.go:12", "[REDACTED]", "[PROJECT]", "[PATH]", "[IP]", "[EMAIL]"} {
		if !strings.Contains(in.Body, want) {
			t.Fatalf("body lacks %q:\n%s", want, in.Body)
		}
	}
}

func TestRedactThePromptHidesWhatIsNotTheIssues(t *testing.T) {
	h := redactHarness(t)
	inc := analysisQueued(1, fileSelfProject)
	inc.Kind = "Acme Corp sync failed"
	inc.Samples = []string{redactLeakyText()}
	h.store.put(inc)
	prompt, err := h.svc.SelfAnalysisPrompt(context.Background(), 1)
	if err != nil {
		t.Fatalf("SelfAnalysisPrompt: %v", err)
	}
	redactRequireClean(t, "prompt", prompt)
}

func TestRedactKeepsTheIssuesOwnRepositoryAndWholeWords(t *testing.T) {
	h := redactHarness(t)
	settings, _, _ := h.store.LadoSelfWatchSettings(context.Background(), fileSelfProject)
	red := h.svc.redactSelf(context.Background(), settings)
	cases := []struct{ in, want string }{
		// The issues' repository, project and names stay.
		{"see github.com/example-owner/lado-fork#12", "see github.com/example-owner/lado-fork#12"},
		{"lado-self and LADO fork", "lado-self and LADO fork"},
		// Paths of the self project become repository-relative.
		{fileSelfPath + "/backend/x.go:12", "backend/x.go:12"},
		{"cwd " + fileSelfPath, "cwd ."},
		// A name is hidden as a word only.
		{"secret-proj failed", "[PROJECT] failed"},
		{"secret-projection failed", "secret-projection failed"},
		{"BILLING PORTAL down", "[PROJECT] down"},
		{"acme-team/billing pushed", "[REPO] pushed"},
		{"owner acme-team", "owner [OWNER]"},
		{"acme-teams", "acme-teams"},
		// A redact term is hidden anywhere, without case.
		{"xAcme Corpx", "x[REDACTED]x"},
		{"", ""},
	}
	for _, c := range cases {
		if got := red.apply(c.in); got != c.want {
			t.Errorf("apply(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if !strings.Contains(strings.Join(red.hosts, ","), "git.internal.example.test") ||
		!strings.Contains(strings.Join(red.hosts, ","), "gitlab.example.test") {
		t.Fatalf("hosts = %v", red.hosts)
	}
	for _, host := range red.hosts {
		if host == "github.com" {
			t.Fatalf("a public host is hidden: %v", red.hosts)
		}
	}
}

func TestRedactHidesShortNamesOnlyAsTerms(t *testing.T) {
	h := fileNewHarness(t)
	h.store.projects = append(h.store.projects, domain.ProjectRecord{ID: "ab", DisplayName: "QA"})
	settings, _, _ := h.store.LadoSelfWatchSettings(context.Background(), fileSelfProject)
	red := h.svc.redactSelf(context.Background(), settings)
	if got := red.apply("ab QA lab"); got != "ab QA lab" {
		t.Fatalf("apply = %q, want the short names kept", got)
	}
}
