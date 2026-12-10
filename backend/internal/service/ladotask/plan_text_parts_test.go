package ladotask

import (
	"fmt"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// The orchestrator's plan request says when to split into parallel parts
// and how, and its format names the parts list (#127: no longer by default).
func TestPlanRequestAsksForParallelParts(t *testing.T) {
	message := planRequestMessage(domain.LadoTask{ID: "lado-task-1"}, domain.LadoPlanRequest{ID: "req-1"},
		domain.LadoIssueSnapshot{ID: "github:acme/demo#1"}, "/artifacts", domain.LadoPlanRevision{})
	for _, want := range []string{
		"same phase, which run at once", "depends_on", "integration steps or to one part",
		"narrow affected_paths", "4 to 8 parts", "leave parts out and say why", "parts:\n  - id:",
		"    allow_empty: <true only for a part that may end without a commit",
		"lists their folders in repos, in the order their pull requests merge", "repos:\n  - <workspace projects only:", "done without a commit stops the run, unless the part sets allow_empty: true",
	} {
		if !strings.Contains(message, want) {
			t.Fatalf("plan request lacks %q:\n%s", want, message)
		}
	}
	for _, gone := range []string{"Plan for parallel parts by default", "2 to 8 parts"} {
		if strings.Contains(message, gone) {
			t.Fatalf("plan request still says %q:\n%s", gone, message)
		}
	}
}

// The parts guidance starts with the work that stays in one worker, before
// it says when to split, and its sizes are the domain's limits (#69, #127).
func TestPartsGuidanceStartsWithTheWorkNotToSplit(t *testing.T) {
	message := planRequestMessage(domain.LadoTask{ID: "lado-task-1"}, domain.LadoPlanRequest{ID: "req-1"},
		domain.LadoIssueSnapshot{ID: "github:acme/demo#1"}, "/artifacts", domain.LadoPlanRevision{})
	for _, want := range []string{
		fmt.Sprintf("Leave parts out when the work has at most %d steps or changes about %d files", domain.LadoPlanSmallSteps, domain.LadoPlanSmallFiles),
		"80,000 to 110,000 tokens", "the integration worker reads the whole work again",
		"leave parts out and say why in one line of the plan's prose; one worker then does the whole plan",
		"the number of phases, not the number of parts, sets the time", "about 1.07 times faster than one worker",
		fmt.Sprintf("Split the work only when it has more than %d steps and splits into at least %d independent parts that run in at most %d phases",
			domain.LadoPlanSmallSteps, domain.LadoPlanSplitMinParts, domain.LadoPlanMaxPhases),
		fmt.Sprintf("When the work has %d steps or more but does not split that way, leave parts out and say in one line of the prose why", domain.LadoPlanLargeSteps),
		fmt.Sprintf("When you split, use %d to %d parts", domain.LadoPlanSplitMinParts, domain.LadoPlanMaxParts),
		fmt.Sprintf("2 to %d steps in one package or one area (store, service, API, UI)", domain.LadoPlanPartTargetSteps),
		fmt.Sprintf("more than %d steps or more than %d affected_paths", domain.LadoPlanPartMaxSteps, domain.LadoPlanPartMaxPaths),
		"at most 4 steps", "git -C <repository folder> ls-files -- <the fixed folder of the glob> | wc -l",
		"a workspace root may not be a git repository", "single quotes",
		fmt.Sprintf("more than %d files", domain.LadoPlanPartMaxFiles),
		fmt.Sprintf("`git -C <repository folder> ls-files | wc -l` is over %d, aim for 2 steps per part", domain.LadoPlanLargeRepoFiles),
		"Keep a part's own tests, and documents only that part changes, in the part",
		"checking the parts against each other and wiring them together, files several parts change together, the full checks and the pull request",
	} {
		if !strings.Contains(message, want) {
			t.Fatalf("plan request lacks %q:\n%s", want, message)
		}
	}
	if strings.Contains(message, "Leave the steps that check, document or publish the whole work") {
		t.Fatalf("plan request still leaves every document and check out of the parts:\n%s", message)
	}
	notSplit, split := strings.Index(message, "Leave parts out when"), strings.Index(message, "Split the work only when")
	if notSplit < 0 || split < 0 || notSplit > split {
		t.Fatalf("the work not to split (at %d) does not come before the split rule (at %d):\n%s", notSplit, split, message)
	}
}

// The parts guidance asks for contracts first, so dependent parts start in
// the same phase against fakes, keeps depends_on for code a part cannot build
// without, and warns against chaining parts by layer (#127).
func TestPartsGuidanceAsksForContractsFirst(t *testing.T) {
	message := planRequestMessage(domain.LadoTask{ID: "lado-task-1"}, domain.LadoPlanRequest{ID: "req-1"},
		domain.LadoIssueSnapshot{ID: "github:acme/demo#1"}, "/artifacts", domain.LadoPlanRevision{})
	for _, want := range []string{
		"Contracts first", "a type, an API request or response, a file format, a warning code",
		"in a `## 계약` section of the plan's prose and put those parts in the same phase",
		"tests against a fake implementation of the contract (a stub, a fake response)",
		"say which fake or stub it tests against",
		"Use depends_on only when a part's code cannot build or run without an earlier part's code",
		"Do not chain parts by layer",
		fmt.Sprintf("more than %d phases with a small part is warned about as a chained split", domain.LadoPlanMaxPhases),
		"Work that can only be done in order stays in one part, or in one worker without parts",
	} {
		if !strings.Contains(message, want) {
			t.Fatalf("plan request lacks %q:\n%s", want, message)
		}
	}
	split, contracts := strings.Index(message, "Split the work only when"), strings.Index(message, "Contracts first")
	if split > contracts {
		t.Fatalf("contracts (at %d) come before the split rule (at %d):\n%s", contracts, split, message)
	}
}

// The designer and the orchestrator learn that generated files are made
// again in the integration step and how new migrations get their numbers
// (#128).
func TestPartsGuidanceCoversGeneratedFilesAndMigrations(t *testing.T) {
	message := planRequestMessage(domain.LadoTask{ID: "lado-task-1"}, domain.LadoPlanRequest{ID: "req-1"},
		domain.LadoIssueSnapshot{ID: "github:acme/demo#1"}, "/artifacts", domain.LadoPlanRevision{})
	for _, want := range []string{
		"made again by the integration steps, or by the last step when the plan has no parts",
		"part workers do not commit them",
		"`backend/internal/storage/sqlite/gen/**`: `npm run sqlc`",
		"`backend/internal/httpd/apispec/openapi.yaml`, `frontend/src/api/schema.ts`: `npm run api`",
		"`frontend/src/main/tray-catalog.generated.ts`: `node frontend/scripts/sync-tray-catalog.mjs`",
		"`backend/internal/storage/sqlite/migrations_lado/`",
		"as `<track>/*.sql` and do not choose its number",
		"LADO reserves the next free number when it dispatches the task",
		"one new file per track",
		fmt.Sprintf("numbers have %d digits or more, gets no reservation", domain.LadoMigrationTimestampWidth),
		"`npm run migration:create`", "shippedMigrations", "burnedVersion",
	} {
		if !strings.Contains(message, want) {
			t.Fatalf("plan request lacks %q:\n%s", want, message)
		}
	}
	if !strings.Contains(partsGuidance, "Generated files and migrations:") {
		t.Fatalf("the parts guidance the designer reads lacks the shared files paragraph:\n%s", partsGuidance)
	}
}

// Every part problem reads as a sentence for the plan worker's fix message.
func TestPartProblemsReadAsText(t *testing.T) {
	for _, code := range []string{
		domain.LadoPlanPartCount, domain.LadoPlanPartInvalidID, domain.LadoPlanPartDuplicateID, domain.LadoPlanPartUnknownDependency,
		domain.LadoPlanPartCycle, domain.LadoPlanPartStepOutOfRange, domain.LadoPlanPartStepShared, domain.LadoPlanPartPathOutside,
		domain.LadoPlanPartMissing, domain.LadoPlanPartRepoOutside,
		domain.LadoPlanReposInvalid, domain.LadoPlanReposMissing, domain.LadoPlanRepoUnknown,
	} {
		if text := problemText(domain.LadoPlanProblem{Code: code}); text == code {
			t.Fatalf("problem %s has no text", code)
		}
	}
}
