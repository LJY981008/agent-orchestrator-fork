package ladotask

import (
	"context"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// fakeLanguage answers ResponseLanguage like ladolanguage.File; tests change
// lang between calls as the developer changes the setting.
type fakeLanguage struct {
	lang  domain.LadoResponseLanguage
	calls int
}

func (f *fakeLanguage) ResponseLanguage(context.Context) domain.LadoResponseLanguage {
	f.calls++
	return f.lang
}

// languageStore answers the prompt source's settings, session and policy
// reads from maps: a project in LADO mode and one that is not, and the
// rules text of one approved execution.
type languageStore struct {
	lado     map[domain.ProjectID]bool
	sessions map[domain.SessionID]domain.SessionRecord
	policies map[string]domain.LadoEntryPolicy
}

func (s languageStore) LadoProjectSettings(_ context.Context, projectID domain.ProjectID) (domain.LadoProjectSettings, error) {
	return domain.LadoProjectSettings{ProjectID: projectID, LadoMode: s.lado[projectID]}, nil
}

func (s languageStore) GetSession(_ context.Context, id domain.SessionID) (domain.SessionRecord, bool, error) {
	rec, ok := s.sessions[id]
	return rec, ok, nil
}

func (s languageStore) LadoEntryPolicyByClientRequest(_ context.Context, clientRequestID string) (domain.LadoEntryPolicy, bool, error) {
	policy, ok := s.policies[clientRequestID]
	return policy, ok, nil
}

const languageRulesText = "## LADO rules\n\nWrite commit messages in Korean."

// newLanguageStore records, for harness, an orchestrator in the LADO project
// "lado" and in the plain project "plain", both plan worker roles, a worker
// LADO dispatched with its approval's rules text, and a worker with no LADO
// queue entry.
func newLanguageStore(harness domain.AgentHarness) languageStore {
	s := languageStore{
		lado:     map[domain.ProjectID]bool{"lado": true},
		sessions: map[domain.SessionID]domain.SessionRecord{},
		policies: map[string]domain.LadoEntryPolicy{"lado:lado-queue-1/1": {Ceiling: domain.PermissionModeDefault, Prompt: languageRulesText}},
	}
	for id, rec := range map[domain.SessionID]domain.SessionRecord{
		"lado-orchestrator":  {ProjectID: "lado", Kind: domain.KindOrchestrator},
		"plain-orchestrator": {ProjectID: "plain", Kind: domain.KindOrchestrator},
		"designer":           {ProjectID: "lado", Kind: domain.KindWorker, ClientRequestID: domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleDesigner, 1)},
		"critic":             {ProjectID: "lado", Kind: domain.KindWorker, ClientRequestID: domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleCritic, 1)},
		"executor":           {ProjectID: "lado", Kind: domain.KindWorker, ClientRequestID: "lado:lado-queue-1/1"},
		"plain-worker":       {ProjectID: "plain", Kind: domain.KindWorker, ClientRequestID: "ao-spawn-1"},
	} {
		rec.ID, rec.Harness = id, harness
		s.sessions[id] = rec
	}
	return s
}

// Every orchestrator and worker gets the response language section as the
// last part of its LADO section, in LADO mode or not and on either harness,
// and the section never changes whether LADO replaces AO's orchestrator
// role.
func TestStandingGivesEverySessionTheResponseLanguage(t *testing.T) {
	ctx := context.Background()
	for _, harness := range []domain.AgentHarness{domain.HarnessClaudeCode, domain.HarnessCodex} {
		store := newLanguageStore(harness)
		base := PromptSource{Settings: store, Sessions: store, Policies: store, Setup: &fakeCodexSetup{current: "codex rules"}}
		source := base
		source.Language = &fakeLanguage{lang: domain.LadoResponseLanguageJapanese}
		for _, tc := range []struct {
			id      domain.SessionID
			project domain.ProjectID
			kind    domain.SessionKind
			role    string
		}{
			{"lado-orchestrator", "lado", domain.KindOrchestrator, "## LADO project"},
			{"plain-orchestrator", "plain", domain.KindOrchestrator, ""},
			{"designer", "lado", domain.KindWorker, "## LADO plan worker"},
			{"critic", "lado", domain.KindWorker, "## LADO plan critic"},
			{"executor", "lado", domain.KindWorker, languageRulesText},
			{"plain-worker", "plain", domain.KindWorker, ""},
		} {
			t.Run(string(harness)+"/"+string(tc.id), func(t *testing.T) {
				before, err := base.Standing(ctx, tc.kind, tc.project, tc.id, harness)
				if err != nil {
					t.Fatalf("Standing without a language: %v", err)
				}
				standing, err := source.Standing(ctx, tc.kind, tc.project, tc.id, harness)
				if err != nil {
					t.Fatalf("Standing: %v", err)
				}
				section := ResponseLanguageSection(domain.LadoResponseLanguageJapanese)
				if !strings.HasSuffix(standing.Text, section) || !strings.Contains(standing.Text, "Japanese (日本語)") {
					t.Fatalf("the response language section is not the last part:\n%s", standing.Text)
				}
				if strings.Count(standing.Text, responseLanguageHeading) != 1 {
					t.Fatalf("the response language section appears more than once:\n%s", standing.Text)
				}
				if tc.role != "" && !strings.Contains(standing.Text, tc.role) {
					t.Fatalf("the role's section %q is gone:\n%s", tc.role, standing.Text)
				}
				// The section only adds to what LADO gave before.
				want := section
				if before.Text != "" {
					want = before.Text + "\n\n" + section
				}
				if standing.Text != want {
					t.Fatalf("Standing changed more than the language section:\n got %q\nwant %q", standing.Text, want)
				}
				if standing.ReplacesOrchestratorRole != before.ReplacesOrchestratorRole {
					t.Fatalf("ReplacesOrchestratorRole = %v, want %v as without the section", standing.ReplacesOrchestratorRole, before.ReplacesOrchestratorRole)
				}
				if wantSwap := tc.id == "lado-orchestrator"; standing.ReplacesOrchestratorRole != wantSwap {
					t.Fatalf("ReplacesOrchestratorRole = %v, want %v", standing.ReplacesOrchestratorRole, wantSwap)
				}
			})
		}
	}
}

// A kind LADO gives no section and a source without a language read add
// nothing.
func TestStandingLeavesTheResponseLanguageOut(t *testing.T) {
	ctx := context.Background()
	store := newLanguageStore(domain.HarnessClaudeCode)
	language := &fakeLanguage{lang: domain.LadoResponseLanguageEnglish}
	source := PromptSource{Settings: store, Sessions: store, Policies: store, Language: language}
	for _, kind := range []domain.SessionKind{"", "standalone"} {
		standing, err := source.Standing(ctx, kind, "lado", "plain-worker", domain.HarnessClaudeCode)
		if err != nil || standing.Text != "" || standing.ReplacesOrchestratorRole {
			t.Fatalf("Standing for kind %q = %+v, %v; want nothing", kind, standing, err)
		}
	}
	if language.calls != 0 {
		t.Fatalf("the language was read %d times for kinds that get no section", language.calls)
	}
	source.Language = nil
	for _, id := range []domain.SessionID{"lado-orchestrator", "executor", "plain-worker"} {
		rec := store.sessions[id]
		standing, err := source.Standing(ctx, rec.Kind, rec.ProjectID, id, domain.HarnessClaudeCode)
		if err != nil {
			t.Fatalf("Standing: %v", err)
		}
		if strings.Contains(standing.Text, responseLanguageHeading) {
			t.Fatalf("a source without a language gave %s a response language section:\n%s", id, standing.Text)
		}
	}
	if got := source.LanguageSection(ctx); got != "" {
		t.Fatalf("LanguageSection without a source = %q", got)
	}
}

// Each Standing reads the language again, so a changed setting reaches the
// next spawn, restore or resume.
func TestStandingFollowsAChangedResponseLanguage(t *testing.T) {
	ctx := context.Background()
	store := newLanguageStore(domain.HarnessClaudeCode)
	language := &fakeLanguage{lang: domain.LadoResponseLanguageKorean}
	source := PromptSource{Settings: store, Sessions: store, Policies: store, Language: language}
	first, err := source.Standing(ctx, domain.KindOrchestrator, "lado", "lado-orchestrator", domain.HarnessClaudeCode)
	if err != nil {
		t.Fatal(err)
	}
	language.lang = domain.LadoResponseLanguageEnglish
	second, err := source.Standing(ctx, domain.KindOrchestrator, "lado", "lado-orchestrator", domain.HarnessClaudeCode)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(first.Text, ResponseLanguageSection(domain.LadoResponseLanguageKorean)) ||
		!strings.HasSuffix(second.Text, ResponseLanguageSection(domain.LadoResponseLanguageEnglish)) {
		t.Fatalf("Standing did not follow the changed language:\nfirst:\n%s\nsecond:\n%s", first.Text, second.Text)
	}
	if strings.Contains(second.Text, "Korean (한국어)") {
		t.Fatalf("the second Standing still names Korean:\n%s", second.Text)
	}
}

// The section names the language, puts it ahead of any other instruction
// about the answer language, keeps a rule about one artifact's language to
// that artifact, and holds across long English output, compaction and
// /clear.
func TestResponseLanguageSectionText(t *testing.T) {
	for _, lang := range domain.LadoResponseLanguages() {
		section := ResponseLanguageSection(lang)
		for _, want := range []string{
			responseLanguageHeading + "\n\n",
			"Write everything you say to the developer in " + lang.Name() + ": answers, progress updates, tables, questions, reports, `ao report` notes and summaries.",
			// The answer language comes first.
			"This setting decides the language of your answers to the developer. It comes before any other instruction about which language to answer in, including one in an adopted CLAUDE.md or AGENTS.md or in a rule.",
			// An artifact's language rule stays with the artifact.
			"A rule that sets the language of a specific artifact, such as commit messages, PR/MR titles and descriptions or a plan's body, applies to that artifact only.",
			"Your messages to the developer stay in " + lang.Name() + ".",
			// When sessions slipped before.
			"Keep to " + lang.Name() + " after reading long English tool output or English documents, and after the conversation is compacted, summarized or cleared with /clear.",
			"Leave code, commands, paths, identifiers, original error text and quotations as they are.",
		} {
			if !strings.Contains(section, want) {
				t.Fatalf("the %s section lacks %q:\n%s", lang, want, section)
			}
		}
		if strings.Contains(section, "%!") || strings.Contains(section, "%[") {
			t.Fatalf("the %s section has a formatting error:\n%s", lang, section)
		}
	}
	if got, want := ResponseLanguageSection("xx"), ResponseLanguageSection(domain.LadoResponseLanguageDefault); got != want {
		t.Fatalf("an unknown language's section = %q, want the default's %q", got, want)
	}
}

// The orchestrator relays LADO's notices in the response language, no
// longer in a language it guesses.
func TestOrchestratorSectionRelaysNoticesInTheResponseLanguage(t *testing.T) {
	if strings.Contains(orchestratorSection, "in their language") {
		t.Fatalf("the orchestrator section still relays notices in their language:\n%s", orchestratorSection)
	}
	if !strings.Contains(orchestratorSection, "Tell the developer what each says, briefly, in the language the Response language section names.") {
		t.Fatalf("the orchestrator section does not point notices at the response language:\n%s", orchestratorSection)
	}
}
