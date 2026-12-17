package ladogate_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladogate"
)

func partReviewerSpawn(project domain.ProjectID, review domain.LadoPartReviewID) ports.SpawnConfig {
	id := domain.LadoPartReviewerClientRequestID(review)
	return ports.SpawnConfig{ProjectID: project, Kind: domain.KindWorker, ClientRequestID: id, ClientRequestHash: domain.LadoPartReviewerHash(id)}
}

// partReviewRow is the fake store's starting row for a part reviewer spawn.
func partReviewRow(project domain.ProjectID, review domain.LadoPartReviewID, until time.Time) (string, fakeLease) {
	id := domain.LadoPartReviewerClientRequestID(review)
	return id, fakeLease{project: project, hash: domain.LadoPartReviewerHash(id), leaseUntil: until}
}

// A part reviewer's client request id is LADO's (#106): it starts a worker
// only while a starting part review row asks for that very id for a task of
// the spawn's project, with the part reviewer hash, in LADO mode or not; any
// other spawn under lado:part-review/ is refused with
// LADO_PART_REVIEWER_REQUIRED.
func TestAuthorizeSpawnGrantsPartReviewersOnlyToLADO(t *testing.T) {
	ctx := context.Background()
	future := time.Now().Add(time.Hour)
	reviews := map[string]fakeLease{}
	for _, row := range []struct {
		project domain.ProjectID
		review  domain.LadoPartReviewID
		until   time.Time
	}{
		{"lado", "lado-part-review-1", future},
		{"plain", "lado-part-review-2", future},
		{"lado", "lado-part-review-old", time.Now().Add(-time.Minute)},
	} {
		id, lease := partReviewRow(row.project, row.review, row.until)
		reviews[id] = lease
	}
	grants := fakeGrants{reviews: reviews}
	gate := func(g ladogate.Grants) *ladogate.Gate {
		return ladogate.New(ladoProject(), fakeSessions{}, g, fakePolicies{}, fakeExecutions{})
	}

	if err := gate(grants).AuthorizeSpawn(ctx, partReviewerSpawn("lado", "lado-part-review-1")); err != nil {
		t.Fatalf("the part reviewer LADO starts = %v", err)
	}
	if err := gate(grants).AuthorizeSpawn(ctx, partReviewerSpawn("plain", "lado-part-review-2")); err != nil {
		t.Fatalf("a part reviewer outside LADO mode = %v", err)
	}

	wrongHash := partReviewerSpawn("lado", "lado-part-review-1")
	wrongHash.ClientRequestHash = "x"
	planHash := partReviewerSpawn("lado", "lado-part-review-1")
	planHash.ClientRequestHash = domain.LadoPlanWorkerHash(planHash.ClientRequestID)
	gardenerHash := partReviewerSpawn("lado", "lado-part-review-1")
	gardenerHash.ClientRequestHash = domain.LadoGardenerHash(gardenerHash.ClientRequestID)
	orchestrator := partReviewerSpawn("lado", "lado-part-review-1")
	orchestrator.Kind = domain.KindOrchestrator
	otherProject := partReviewerSpawn("lado", "lado-part-review-1")
	otherProject.ProjectID = "plain"
	noProject := partReviewerSpawn("lado", "lado-part-review-1")
	noProject.ProjectID = ""
	malformed := func(id string) ports.SpawnConfig {
		return ports.SpawnConfig{ProjectID: "lado", Kind: domain.KindWorker, ClientRequestID: id, ClientRequestHash: domain.LadoPartReviewerHash(id)}
	}
	refused := map[string]struct {
		gate *ladogate.Gate
		cfg  ports.SpawnConfig
	}{
		"no grant reads":        {gate(nil), partReviewerSpawn("lado", "lado-part-review-1")},
		"no starting row":       {gate(grants), partReviewerSpawn("lado", "lado-part-review-9")},
		"expired spawn request": {gate(grants), partReviewerSpawn("lado", "lado-part-review-old")},
		"wrong hash":            {gate(grants), wrongHash},
		"plan worker hash":      {gate(grants), planHash},
		"gardener hash":         {gate(grants), gardenerHash},
		"orchestrator kind":     {gate(grants), orchestrator},
		"another project":       {gate(grants), otherProject},
		"no project":            {gate(grants), noProject},
		"empty id":              {gate(grants), malformed("lado:part-review/")},
		"nested id":             {gate(grants), malformed("lado:part-review/lado-part-review-1/2")},
		"dispatch-looking id":   {gate(grants), malformed("lado:part-review/lado-queue-1/1")},
	}
	for name, tc := range refused {
		t.Run(name, func(t *testing.T) {
			requireRefusal(t, tc.gate.AuthorizeSpawn(ctx, tc.cfg), "LADO_PART_REVIEWER_REQUIRED")
		})
	}

	readErr := errors.New("disk")
	if err := gate(fakeGrants{err: readErr}).AuthorizeSpawn(ctx, partReviewerSpawn("lado", "lado-part-review-1")); !errors.Is(err, readErr) {
		t.Fatalf("a failed read = %v, want it refused with the error", err)
	}
}

// A part reviewer's row grants no other kind of LADO session: a dispatch id
// with the same hash and project is still the dispatcher's alone.
func TestPartReviewGrantsAreNotDispatchGrants(t *testing.T) {
	id, lease := partReviewRow("lado", "lado-part-review-1", time.Now().Add(time.Hour))
	g := ladogate.New(ladoProject(), fakeSessions{}, fakeGrants{reviews: map[string]fakeLease{id: lease}}, fakePolicies{}, fakeExecutions{})
	dispatch := ports.SpawnConfig{ProjectID: "lado", Kind: domain.KindWorker, ClientRequestID: "lado:lado-queue-1/1", ClientRequestHash: lease.hash}
	requireRefusal(t, g.AuthorizeSpawn(context.Background(), dispatch), "LADO_TASK_REQUIRED")
}

// A part reviewer runs read-only (domain.IsLadoReadOnlyClientRequestID) in
// the rules' ceiling at most, as a plan worker and a gardener do: under an
// auto ceiling its turns and config cannot ask for bypass, and it keeps its
// agent and interface. A malformed id under the prefix is not read-only.
func TestPartReviewersStayReadOnlyAtTheRulesCeiling(t *testing.T) {
	ctx := context.Background()
	sessions := fakeSessions{records: map[domain.SessionID]domain.SessionRecord{
		"review-1": {ID: "review-1", ProjectID: "lado", Kind: domain.KindWorker, ClientRequestID: domain.LadoPartReviewerClientRequestID("lado-part-review-1")},
		"fake-1":   {ID: "fake-1", ProjectID: "lado", Kind: domain.KindWorker, ClientRequestID: "lado:part-review/a/b"},
	}}
	g := ladogate.New(ladoProject(), sessions, fakeGrants{}, fakePolicies{}, fakeExecutions{})
	g.SetCeilings(fakeCeilings{ceiling: domain.PermissionModeAuto})
	if !g.ReadOnlySession(ctx, "review-1") {
		t.Fatal("a part reviewer is not read-only")
	}
	if g.ReadOnlySession(ctx, "fake-1") {
		t.Fatal("a malformed part reviewer id is read-only")
	}
	turn, err := g.ClampTurnSettings(ctx, "review-1", ports.ChatTurnSettings{Approval: domain.PermissionModeBypassPermissions})
	if err != nil || turn.Approval != domain.PermissionModeAuto {
		t.Fatalf("a part reviewer's bypass turn under an auto ceiling = %+v, %v; want auto", turn, err)
	}
	requireRefusal(t, g.AuthorizeConfigMode(ctx, "review-1", domain.PermissionModeBypassPermissions), "LADO_APPROVAL_ABOVE_CEILING")
	requireRefusal(t, g.AuthorizeExecutionChange(ctx, "review-1"), "LADO_EXECUTION_FIXED")
}
