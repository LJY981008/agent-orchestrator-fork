package domain_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// validLadoSelfWatchInput is the default settings as an input, which every
// check passes.
func validLadoSelfWatchInput() domain.LadoSelfWatchInput {
	return domain.LadoSelfWatchInput{
		Enabled:                true,
		Sources:                domain.LadoSelfWatchSources(),
		Repository:             "github:owner/repo",
		ErrorMinCount:          domain.LadoSelfDefaultErrorMinCount,
		WarnMinCount:           domain.LadoSelfDefaultWarnMinCount,
		DailyIssueCap:          domain.LadoSelfDefaultDailyIssueCap,
		AutoPlan:               true,
		AutoPlanDailyCap:       domain.LadoSelfDefaultAutoPlanDailyCap,
		AnalysisDailyCap:       domain.LadoSelfDefaultAnalysisDailyCap,
		AnalysisTimeoutMinutes: domain.LadoSelfDefaultAnalysisTimeoutMinutes,
		RedactTerms:            []string{"example.test", "Acme 내부"},
	}
}

func TestDefaultLadoSelfWatchSettings(t *testing.T) {
	s := domain.DefaultLadoSelfWatchSettings("p1")
	if s.ProjectID != "p1" || s.Enabled || s.AutoPlan || s.Repository != "" {
		t.Fatalf("defaults = %+v", s)
	}
	if !slices.Equal(s.Sources, domain.LadoSelfWatchSources()) || len(s.Sources) != 5 {
		t.Fatalf("sources = %v", s.Sources)
	}
	if s.ErrorMinCount != 3 || s.WarnMinCount != 20 || s.DailyIssueCap != 3 || s.AutoPlanDailyCap != 2 ||
		s.AnalysisDailyCap != 3 || s.AnalysisTimeoutMinutes != 30 {
		t.Fatalf("numbers = %+v", s)
	}
	if s.RedactTerms == nil || len(s.RedactTerms) != 0 || s.Cursors == nil || len(s.Cursors) != 0 {
		t.Fatalf("redact %v cursors %v", s.RedactTerms, s.Cursors)
	}
	if s.MinCount(domain.LadoSelfLevelError) != 3 || s.MinCount(domain.LadoSelfLevelWarn) != 20 {
		t.Fatalf("min counts %d %d", s.MinCount(domain.LadoSelfLevelError), s.MinCount(domain.LadoSelfLevelWarn))
	}
	if s.AnalysisTimeout() != 30*time.Minute {
		t.Fatalf("timeout = %v", s.AnalysisTimeout())
	}
	s.Sources = []domain.LadoSelfWatchSource{domain.LadoSelfSourceCIFlake}
	if !s.SourceOn(domain.LadoSelfSourceCIFlake) || s.SourceOn(domain.LadoSelfSourceDaemonLog) {
		t.Fatal("SourceOn does not follow Sources")
	}
	// The list is a copy: changing it leaves the next call alone.
	list := domain.LadoSelfWatchSources()
	list[0] = "x"
	if domain.LadoSelfWatchSources()[0] != domain.LadoSelfSourceDaemonLog {
		t.Fatal("LadoSelfWatchSources shares its slice")
	}
}

func TestLadoSelfWatchEnumsValid(t *testing.T) {
	for _, s := range domain.LadoSelfWatchSources() {
		if !s.Valid() {
			t.Errorf("source %q not valid", s)
		}
	}
	if domain.LadoSelfWatchSource("docker").Valid() {
		t.Error("unknown source valid")
	}
	if !domain.LadoSelfLevelError.Valid() || !domain.LadoSelfLevelWarn.Valid() || domain.LadoSelfEventLevel("info").Valid() {
		t.Error("level validity")
	}
	states := domain.LadoSelfIncidentStates()
	want := []domain.LadoSelfIncidentState{"collecting", "queued", "analyzing", "analyzed", "filed", "linked", "held"}
	if !slices.Equal(states, want) {
		t.Fatalf("states = %v", states)
	}
	for _, s := range states {
		if !s.Valid() {
			t.Errorf("state %q not valid", s)
		}
	}
	if domain.LadoSelfIncidentState("open").Valid() {
		t.Error("unknown state valid")
	}
	for _, h := range []domain.LadoSelfHold{"", "issue_cap", "analysis_cap", "create_failed", "mode_off"} {
		if !h.Valid() {
			t.Errorf("hold %q not valid", h)
		}
	}
	if domain.LadoSelfHold("later").Valid() {
		t.Error("unknown hold valid")
	}
	if domain.LadoSelfIncidentID(42).String() != "42" {
		t.Error("incident id string")
	}
}

func TestValidateLadoSelfWatchInputAccepts(t *testing.T) {
	if err := domain.ValidateLadoSelfWatchInput(validLadoSelfWatchInput()); err != nil {
		t.Fatalf("valid input refused: %v", err)
	}
	in := validLadoSelfWatchInput()
	in.Sources = nil
	in.Repository = ""
	in.RedactTerms = nil
	in.ErrorMinCount, in.WarnMinCount = 1, 10000
	in.DailyIssueCap, in.AutoPlanDailyCap, in.AnalysisDailyCap = 1, 20, 20
	in.AnalysisTimeoutMinutes = 5
	if err := domain.ValidateLadoSelfWatchInput(in); err != nil {
		t.Fatalf("bounds refused: %v", err)
	}
	in.AnalysisTimeoutMinutes = 120
	in.ErrorMinCount = 1000
	if err := domain.ValidateLadoSelfWatchInput(in); err != nil {
		t.Fatalf("upper bounds refused: %v", err)
	}
}

func TestValidateLadoSelfWatchInputRefuses(t *testing.T) {
	many := make([]string, domain.LadoSelfMaxRedactTerms+1)
	for i := range many {
		many[i] = "term" + strings.Repeat("x", i%7) + string(rune('a'+i%26)) + strings.Repeat("y", i/26)
	}
	cases := []struct {
		name  string
		edit  func(*domain.LadoSelfWatchInput)
		field string
	}{
		{"unknown source", func(in *domain.LadoSelfWatchInput) { in.Sources = []domain.LadoSelfWatchSource{"docker"} }, "sources[0]"},
		{"duplicate source", func(in *domain.LadoSelfWatchInput) {
			in.Sources = []domain.LadoSelfWatchSource{domain.LadoSelfSourceCIFlake, domain.LadoSelfSourceCIFlake}
		}, "sources[1]"},
		{"bad repository", func(in *domain.LadoSelfWatchInput) { in.Repository = "github:owner/repo\n" }, "repository"},
		{"error min 0", func(in *domain.LadoSelfWatchInput) { in.ErrorMinCount = 0 }, "errorMinCount"},
		{"error min high", func(in *domain.LadoSelfWatchInput) { in.ErrorMinCount = 1001 }, "errorMinCount"},
		{"warn min high", func(in *domain.LadoSelfWatchInput) { in.WarnMinCount = 10001 }, "warnMinCount"},
		{"issue cap 0", func(in *domain.LadoSelfWatchInput) { in.DailyIssueCap = 0 }, "dailyIssueCap"},
		{"issue cap high", func(in *domain.LadoSelfWatchInput) { in.DailyIssueCap = 21 }, "dailyIssueCap"},
		{"auto plan cap", func(in *domain.LadoSelfWatchInput) { in.AutoPlanDailyCap = 0 }, "autoPlanDailyCap"},
		{"analysis cap", func(in *domain.LadoSelfWatchInput) { in.AnalysisDailyCap = 21 }, "analysisDailyCap"},
		{"timeout low", func(in *domain.LadoSelfWatchInput) { in.AnalysisTimeoutMinutes = 4 }, "analysisTimeoutMinutes"},
		{"timeout high", func(in *domain.LadoSelfWatchInput) { in.AnalysisTimeoutMinutes = 121 }, "analysisTimeoutMinutes"},
		{"too many terms", func(in *domain.LadoSelfWatchInput) { in.RedactTerms = many }, "redactTerms"},
		{"short term", func(in *domain.LadoSelfWatchInput) { in.RedactTerms = []string{"ok-term", "a"} }, "redactTerms[1]"},
		{"long term", func(in *domain.LadoSelfWatchInput) { in.RedactTerms = []string{strings.Repeat("가", 101)} }, "redactTerms[0]"},
		{"control term", func(in *domain.LadoSelfWatchInput) { in.RedactTerms = []string{"a\nb"} }, "redactTerms[0]"},
		{"padded term", func(in *domain.LadoSelfWatchInput) { in.RedactTerms = []string{" term"} }, "redactTerms[0]"},
		{"duplicate term", func(in *domain.LadoSelfWatchInput) { in.RedactTerms = []string{"Example", "example"} }, "redactTerms[1]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := validLadoSelfWatchInput()
			tc.edit(&in)
			err := domain.ValidateLadoSelfWatchInput(in)
			var invalid *domain.LadoSelfWatchInvalidError
			if !errors.As(err, &invalid) {
				t.Fatalf("err = %v, want *LadoSelfWatchInvalidError", err)
			}
			if invalid.Field != tc.field || invalid.Message == "" {
				t.Fatalf("field %q message %q, want field %q", invalid.Field, invalid.Message, tc.field)
			}
			if !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("error text %q does not name the field", err.Error())
			}
		})
	}
	// 100 runes of Hangul is the limit, not 100 bytes.
	in := validLadoSelfWatchInput()
	in.RedactTerms = []string{strings.Repeat("가", 100)}
	if err := domain.ValidateLadoSelfWatchInput(in); err != nil {
		t.Fatalf("100-rune term refused: %v", err)
	}
}

func TestLadoSelfReportMatches(t *testing.T) {
	for _, note := range []string{
		"PreToolUse hook blocked git push",
		"permission DENIED by the classifier",
		"the gate refused the command",
		"that is not allowed here",
		"hit the Usage Limit",
		"rate limit reached, waiting",
	} {
		if !domain.LadoSelfReportMatches(note) {
			t.Errorf("%q should match", note)
		}
	}
	for _, note := range []string{"", "tests pass, PR opened", "needs a decision on the schema"} {
		if domain.LadoSelfReportMatches(note) {
			t.Errorf("%q should not match", note)
		}
	}
}

func TestLadoNoticeSelf(t *testing.T) {
	ko := domain.LadoResponseLanguageKorean
	en := domain.LadoResponseLanguageEnglish
	got := domain.LadoNoticeSelfIncidentIn(ko, 12, "store `failed`\nagain", 4, domain.LadoLogPlanRequested)
	if !strings.HasPrefix(got, domain.LadoNoticePrefix) || !strings.Contains(got, "#12") ||
		!strings.Contains(got, "4회") || !strings.Contains(got, domain.LadoLogPlanRequested) {
		t.Fatalf("ko incident = %q", got)
	}
	if strings.ContainsAny(got, "`\n") {
		t.Fatalf("kind not cleaned: %q", got)
	}
	got = domain.LadoNoticeSelfIncidentIn(en, 12, "", 4, domain.LadoLogPlanHeldCap)
	if !strings.Contains(got, "self-watch issue — #12 (error, seen 4x, held (cap))") {
		t.Fatalf("en incident = %q", got)
	}
	got = domain.LadoNoticeSelfLinkedTo(ko, 7, "", 2)
	if !strings.Contains(got, "#7") || !strings.Contains(got, "(오류, 2회)") {
		t.Fatalf("ko linked = %q", got)
	}
	if got := domain.LadoNoticeSelfLinkedTo(en, 7, "kind", 2); !strings.Contains(got, "linked to #7 (kind, seen 2x)") {
		t.Fatalf("en linked = %q", got)
	}
	if got := domain.LadoNoticeSelfCapIn(ko, 3); !strings.Contains(got, "3개") {
		t.Fatalf("ko cap = %q", got)
	}
	if got := domain.LadoNoticeSelfCapIn(en, 3); !strings.Contains(got, "daily cap of 3 issues") {
		t.Fatalf("en cap = %q", got)
	}
	if got := domain.LadoNoticeSelfAnalysisCapIn(ko, 5); !strings.Contains(got, "5번") {
		t.Fatalf("ko analysis cap = %q", got)
	}
	if got := domain.LadoNoticeSelfAnalysisCapIn(en, 5); !strings.Contains(got, "daily cap of 5 analyses") {
		t.Fatalf("en analysis cap = %q", got)
	}
	// A long kind is cut so the line keeps its count and plan.
	got = domain.LadoNoticeSelfIncidentIn(ko, 1, strings.Repeat("k", 300), 9, domain.LadoLogPlanOff)
	if !strings.Contains(got, "…") || !strings.Contains(got, "9회") {
		t.Fatalf("long kind = %q", got)
	}
}

func TestLadoSelfAnalystClientRequestID(t *testing.T) {
	id := domain.LadoSelfAnalystClientRequestID("p-1", 42, 2)
	if id != "lado:selfwatch/p-1/42/2" {
		t.Fatalf("id = %q", id)
	}
	project, incident, attempt, ok := domain.ParseLadoSelfAnalystClientRequestID(id)
	if !ok || project != "p-1" || incident != 42 || attempt != 2 {
		t.Fatalf("parse = %q %d %d %v", project, incident, attempt, ok)
	}
	if !domain.IsLadoSelfAnalystClientRequestID(id) || !domain.IsLadoReadOnlyClientRequestID(id) {
		t.Fatal("analyst id not recognised as an analyst's or as read-only")
	}
	if domain.IsLadoAskWorkerClientRequestID(id) {
		t.Fatal("analyst id counted as an Ask worker")
	}
	if _, ok := domain.ParseLadoRunClientRequestID(id); ok {
		t.Fatal("analyst id read as a run")
	}
	for _, bad := range []string{
		"",
		"lado:selfwatch/",
		"lado:selfwatch/p-1/42",
		"lado:selfwatch/p-1/42/2/x",
		"lado:selfwatch/p/1/42/2",
		"lado:selfwatch/p-1/042/2",
		"lado:selfwatch/p-1/0/2",
		"lado:selfwatch/p-1/-4/2",
		"lado:selfwatch/p-1/42/0",
		"lado:selfwatch/p-1/42/02",
		"lado:selfwatch/p-1/42/+2",
		"lado:selfwatch/p-1/99999999999999999999/1",
		"lado:selfwatch/.p/42/1",
		"lado:garden/p-1/42/2",
	} {
		if _, _, _, ok := domain.ParseLadoSelfAnalystClientRequestID(bad); ok {
			t.Errorf("%q parsed", bad)
		}
		if strings.HasPrefix(bad, "lado:selfwatch/") {
			// A malformed analyst id is still no run and no Ask worker.
			if _, ok := domain.ParseLadoRunClientRequestID(bad); ok {
				t.Errorf("%q read as a run", bad)
			}
			if domain.IsLadoAskWorkerClientRequestID(bad) {
				t.Errorf("%q counted as an Ask worker", bad)
			}
		}
	}
	hash := domain.LadoSelfAnalystHash(id)
	if len(hash) != 64 || hash == domain.LadoGardenerHash(id) || hash == domain.LadoPlanWorkerHash(id) ||
		hash == domain.LadoCompletionJudgeHash(id) {
		t.Fatalf("hash %q not of its own", hash)
	}
	if hash != domain.LadoSelfAnalystHash(id) || hash == domain.LadoSelfAnalystHash(id+"x") {
		t.Fatal("hash not stable per id")
	}
}

// ladoSelfReportBody is the body of a report command: the lines between the
// command line and the delimiter.
func ladoSelfReportBody(t *testing.T, command string) string {
	t.Helper()
	lines := strings.Split(command, "\n")
	if len(lines) < 3 {
		t.Fatalf("command too short: %q", command)
	}
	return strings.Join(lines[1:len(lines)-1], "\n")
}

func TestLadoSelfReportCommand(t *testing.T) {
	if got := domain.LadoSelfReportCommandUsage(); got != "ao lado selfwatch report --incident <id> <<'LADO_SELF_EOF'" {
		t.Fatalf("usage = %q", got)
	}
	example := domain.LadoSelfReportCommandExample(17)
	if strings.Count(example, domain.LadoSelfHeredocDelimiter) != 2 ||
		!strings.HasSuffix(example, "\n"+domain.LadoSelfHeredocDelimiter) {
		t.Fatalf("example delimiter: %q", example)
	}
	id, ok := domain.LadoSelfReportCommandMatches(example)
	if !ok || id != 17 {
		t.Fatalf("example matches = %d %v", id, ok)
	}
	report, err := domain.ParseLadoSelfAnalysisReport(ladoSelfReportBody(t, example))
	if err != nil {
		t.Fatalf("example body refused: %v", err)
	}
	if report.Incident != 17 || report.DuplicateOf != "" || report.UpstreamCandidate ||
		!strings.HasPrefix(report.Body, "## 원인 후보") {
		t.Fatalf("example report = %+v", report)
	}
	// Any delimiter the hook takes works, used consistently.
	other := strings.ReplaceAll(example, domain.LadoSelfHeredocDelimiter, "EOF")
	if id, ok := domain.LadoSelfReportCommandMatches(other); !ok || id != 17 {
		t.Fatalf("other delimiter = %d %v", id, ok)
	}
	for name, bad := range map[string]string{
		"carriage return":  strings.ReplaceAll(example, "\n", "\r\n"),
		"no delimiter":     strings.TrimSuffix(example, "\n"+domain.LadoSelfHeredocDelimiter),
		"delimiter twice":  strings.Replace(example, "## 영향", domain.LadoSelfHeredocDelimiter, 1),
		"trailing line":    example + "\nrm -rf /",
		"wrong command":    strings.Replace(example, "selfwatch report", "selfwatch submit", 1),
		"leading zero":     strings.Replace(example, "--incident 17", "--incident 017", 1),
		"zero id":          strings.Replace(example, "--incident 17", "--incident 0", 1),
		"chained command":  strings.Replace(example, "--incident 17 ", "--incident 17 && ls ", 1),
		"one line":         "ao lado selfwatch report --incident 17 <<'LADO_SELF_EOF'",
		"unquoted heredoc": strings.Replace(example, "<<'LADO_SELF_EOF'", "<<LADO_SELF_EOF", 1),
	} {
		if _, ok := domain.LadoSelfReportCommandMatches(bad); ok {
			t.Errorf("%s matched", name)
		}
	}
}

func TestParseLadoSelfAnalysisReport(t *testing.T) {
	const body = "## 원인 후보\n1. store 잠금 — 근거: `backend/x.go:12`\n## 영향\n작업이 멈춘다\n## 확인 방법\n다시 돌린다"
	valid := "---\nincident: 9\nduplicate_of: github:owner/repo#12\nupstream_candidate: true\n---\n" + body + "\n"
	r, err := domain.ParseLadoSelfAnalysisReport(valid)
	if err != nil {
		t.Fatalf("valid refused: %v", err)
	}
	if r.Incident != 9 || r.DuplicateOf != "github:owner/repo#12" || !r.UpstreamCandidate || r.Body != body {
		t.Fatalf("report = %+v", r)
	}
	r, err = domain.ParseLadoSelfAnalysisReport(strings.ReplaceAll(valid, "\n", "\r\n"))
	if err != nil || r.Body != body {
		t.Fatalf("CRLF report = %+v, %v", r, err)
	}
	r, err = domain.ParseLadoSelfAnalysisReport(strings.Replace(valid, "github:owner/repo#12", "None", 1))
	if err != nil || r.DuplicateOf != "" {
		t.Fatalf("none = %+v, %v", r, err)
	}

	front := func(lines ...string) string { return "---\n" + strings.Join(lines, "\n") + "\n---\n" + body }
	cases := map[string]struct {
		content string
		field   string
	}{
		"not utf-8":         {"---\nincident: 1\n\xff", "content"},
		"no front matter":   {body, "content"},
		"unclosed front":    {"---\nincident: 1\n" + body, "content"},
		"unknown key":       {front("incident: 1", "duplicate_of: none", "upstream_candidate: false", "extra: 1"), "content"},
		"bad yaml":          {front("incident: [1", "duplicate_of: none", "upstream_candidate: false"), "content"},
		"missing incident":  {front("duplicate_of: none", "upstream_candidate: false"), "incident"},
		"zero incident":     {front("incident: 0", "duplicate_of: none", "upstream_candidate: false"), "incident"},
		"missing duplicate": {front("incident: 1", "upstream_candidate: false"), "duplicate_of"},
		"bad duplicate":     {front("incident: 1", "duplicate_of: owner/repo#12", "upstream_candidate: false"), "duplicate_of"},
		"missing upstream":  {front("incident: 1", "duplicate_of: none"), "upstream_candidate"},
		"no causes":         {"---\nincident: 1\nduplicate_of: none\nupstream_candidate: false\n---\n## 영향\n멈춘다", "body"},
		"empty causes":      {"---\nincident: 1\nduplicate_of: none\nupstream_candidate: false\n---\n## 원인 후보\n\n## 영향\n멈춘다", "body"},
		"empty body":        {"---\nincident: 1\nduplicate_of: none\nupstream_candidate: false\n---", "body"},
		"body too long": {
			"---\nincident: 1\nduplicate_of: none\nupstream_candidate: false\n---\n" + body + "\n" +
				strings.Repeat("x", domain.LadoSelfReportBodyMaxBytes), "body",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := domain.ParseLadoSelfAnalysisReport(tc.content)
			var invalid *domain.LadoSelfWatchInvalidError
			if !errors.As(err, &invalid) {
				t.Fatalf("err = %v, want *LadoSelfWatchInvalidError", err)
			}
			if invalid.Field != tc.field {
				t.Fatalf("field = %q (%s), want %q", invalid.Field, invalid.Message, tc.field)
			}
		})
	}
}
