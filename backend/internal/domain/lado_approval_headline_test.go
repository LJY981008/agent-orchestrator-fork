package domain

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// approvalHeadlineCase is one case of testdata/lado_approval_headline_cases.json,
// which the renderer's lib/lado-approval-headline.ts is checked against too.
type approvalHeadlineCase struct {
	Name     string               `json:"name"`
	Summary  string               `json:"summary"`
	Detail   json.RawMessage      `json:"detail"`
	Want     LadoApprovalHeadline `json:"want"`
	Original string               `json:"original"`
}

func readApprovalHeadlineCases(t *testing.T) []approvalHeadlineCase {
	t.Helper()
	raw, err := os.ReadFile("testdata/lado_approval_headline_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []approvalHeadlineCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

func TestLadoApprovalHeadlineOfFixture(t *testing.T) {
	cases := readApprovalHeadlineCases(t)
	if len(cases) < 13 {
		t.Fatalf("fixture has %d cases", len(cases))
	}
	sources := map[LadoApprovalHeadlineSource]bool{}
	kinds := map[LadoApprovalToolKind]bool{}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			if got := LadoApprovalHeadlineOf(c.Summary, c.Detail); got != c.Want {
				t.Fatalf("headline = %+v, want %+v", got, c.Want)
			}
			if got := LadoApprovalOriginal(c.Summary, c.Detail); got != c.Original {
				t.Fatalf("original = %q, want %q", got, c.Original)
			}
		})
		sources[c.Want.Source] = true
		kinds[c.Want.Kind] = true
	}
	for _, s := range []LadoApprovalHeadlineSource{LadoApprovalHeadlineReason, LadoApprovalHeadlinePurpose, LadoApprovalHeadlineDerived, LadoApprovalHeadlineNone} {
		if !sources[s] {
			t.Errorf("no case has source %q", s)
		}
	}
	for _, k := range []LadoApprovalToolKind{LadoApprovalToolCommand, LadoApprovalToolEdit, LadoApprovalToolFetch, LadoApprovalToolMCP, LadoApprovalToolOther} {
		if !kinds[k] {
			t.Errorf("no case has kind %q", k)
		}
	}
}

func TestLadoApprovalHeadlineOfOddDetails(t *testing.T) {
	for _, detail := range []string{``, `null`, `[]`, `"text"`, `{not json`, `{"input":"Bash"}`, `{"input":[1]}`} {
		h := LadoApprovalHeadlineOf("Permission required", []byte(detail))
		if h != (LadoApprovalHeadline{Kind: LadoApprovalToolOther}) {
			t.Errorf("detail %q: headline = %+v", detail, h)
		}
		if got := LadoApprovalOriginal("Permission required", []byte(detail)); got != "Permission required" {
			t.Errorf("detail %q: original = %q", detail, got)
		}
	}
	// A command named only by the detail does not take the Summary.
	h := LadoApprovalHeadlineOf("Run something", []byte(`{"command":"   "}`))
	if h.Kind != LadoApprovalToolOther || h.Source != LadoApprovalHeadlineNone {
		t.Fatalf("blank detail command: %+v", h)
	}
	// A read tool names its pattern without a path.
	h = LadoApprovalHeadlineOf("Grep", []byte(`{"toolName":"Grep","input":{"pattern":"TODO"}}`))
	if h != (LadoApprovalHeadline{Source: LadoApprovalHeadlineDerived, Kind: LadoApprovalToolRead, Target: "TODO"}) {
		t.Fatalf("grep: %+v", h)
	}
	// A search without a url names its query.
	h = LadoApprovalHeadlineOf("Search", []byte(`{"toolName":"WebSearch","input":{"query":"go 1.26 release"}}`))
	if h.Kind != LadoApprovalToolFetch || h.Target != "go 1.26 release" {
		t.Fatalf("search: %+v", h)
	}
}

func TestLadoApprovalHeadlineText(t *testing.T) {
	derived := func(kind LadoApprovalToolKind) LadoApprovalHeadline {
		return LadoApprovalHeadline{Source: LadoApprovalHeadlineDerived, Kind: kind, Target: "t"}
	}
	for _, c := range []struct {
		h      LadoApprovalHeadline
		ko, en string
	}{
		{derived(LadoApprovalToolCommand), "명령 실행: t", "Run: t"},
		{derived(LadoApprovalToolEdit), "파일 변경: t", "Edit: t"},
		{derived(LadoApprovalToolRead), "파일 읽기: t", "Read: t"},
		{derived(LadoApprovalToolFetch), "웹 가져오기: t", "Fetch: t"},
		{derived(LadoApprovalToolMCP), "MCP 도구: t", "MCP: t"},
		{derived(LadoApprovalToolOther), "", ""},
		{LadoApprovalHeadline{Source: LadoApprovalHeadlinePurpose, Kind: LadoApprovalToolCommand, Target: "git", Purpose: "변경 확인"}, "변경 확인", "변경 확인"},
		{LadoApprovalHeadline{Source: LadoApprovalHeadlineReason, Kind: LadoApprovalToolOther, Purpose: "Needs network"}, "Needs network", "Needs network"},
		{LadoApprovalHeadline{Kind: LadoApprovalToolEdit}, "", ""},
	} {
		if got := LadoApprovalHeadlineText(LadoResponseLanguageKorean, c.h); got != c.ko {
			t.Errorf("ko %+v = %q, want %q", c.h, got, c.ko)
		}
		if got := LadoApprovalHeadlineText(LadoResponseLanguageEnglish, c.h); got != c.en {
			t.Errorf("en %+v = %q, want %q", c.h, got, c.en)
		}
		if got := LadoApprovalHeadlineText(LadoResponseLanguageJapanese, c.h); got != c.en {
			t.Errorf("ja %+v = %q, want the English %q", c.h, got, c.en)
		}
	}
}

func TestLadoApprovalQuestion(t *testing.T) {
	for _, c := range readApprovalHeadlineCases(t) {
		got := LadoApprovalQuestion(LadoResponseLanguageKorean, c.Summary, c.Detail)
		text := LadoApprovalHeadlineText(LadoResponseLanguageKorean, c.Want)
		if c.Want.Source == LadoApprovalHeadlineNone {
			if got != c.Summary {
				t.Errorf("%s: question = %q, want the summary", c.Name, got)
			}
			continue
		}
		if want := text + "\n\n" + c.Original; got != want {
			t.Errorf("%s: question = %q, want %q", c.Name, got, want)
		}
		if first, _, _ := strings.Cut(got, "\n"); first == "" || strings.Contains(text, "\n") {
			t.Errorf("%s: headline is not one line: %q", c.Name, text)
		}
	}
}
