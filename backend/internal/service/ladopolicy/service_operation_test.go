package ladopolicy

// Operating mode changes (#124): only a rule with a mechanical enforcement
// that is not protected takes one, alone and with presence, and what the
// rules observed shows on the rules without slowing the views that have none.

import (
	"context"
	"io"
	"log/slog"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// observingStore counts the observation reads and answers them with fixed
// data, so the service is checked without executions to hang outcomes on.
type observingStore struct {
	Store
	mu       sync.Mutex
	counts   map[domain.LadoRuleID]domain.LadoRuleObservationCounts
	outcomes []domain.LadoRuleOutcome
	asked    [][]domain.LadoRuleID
	listed   []int
}

func (o *observingStore) LadoRuleObservationCounts(_ context.Context, ids []domain.LadoRuleID) (map[domain.LadoRuleID]domain.LadoRuleObservationCounts, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.asked = append(o.asked, slices.Clone(ids))
	out := map[domain.LadoRuleID]domain.LadoRuleObservationCounts{}
	for _, id := range ids {
		if c, ok := o.counts[id]; ok {
			out[id] = c
		}
	}
	return out, nil
}

func (o *observingStore) ListLadoRuleObservations(_ context.Context, _ domain.LadoRuleID, limit int) ([]domain.LadoRuleOutcome, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.listed = append(o.listed, limit)
	return o.outcomes, nil
}

func (o *observingStore) reads() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.asked)
}

// observing gives the fixture's service a store that counts observation
// reads.
func (fx *serviceFixture) observing() *observingStore {
	store := &observingStore{Store: fx.store, counts: map[domain.LadoRuleID]domain.LadoRuleObservationCounts{}}
	ids := 1000
	fx.svc = New(Deps{
		Store: store, Projects: fx.store, Blobs: fx.blobs, AOBuild: "0.42.0",
		Clock: func() time.Time { return fx.now },
		NewID: func() string {
			ids++
			return strconv.Itoa(ids)
		},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	return store
}

func TestOperationChangeIsNotEmpty(t *testing.T) {
	fx := newServiceFixture(t)
	observe := domain.LadoRuleObserve
	got, err := fx.svc.Update(context.Background(), domain.LadoRuleKoreanCommits, UpdateInput{BaseVersion: 1, Operation: &observe, DryRun: true})
	if err != nil {
		t.Fatalf("a dry run of an operation alone = %v, want no LADO_RULE_UPDATE_EMPTY", err)
	}
	if got.Applied || got.Rule.Operation != domain.LadoRuleObserve || got.Rule.Rule.Version.Number != 2 {
		t.Fatalf("dry run = applied %v, operation %q, version %d; want a version 2 in observe, not applied", got.Applied, got.Rule.Operation, got.Rule.Rule.Version.Number)
	}
	if v := fx.rule(t, domain.LadoRuleKoreanCommits).Version; v.Number != 1 || v.Content.Operation != "" {
		t.Fatalf("after the dry run the rule is at version %d in %q, want version 1 unchanged", v.Number, v.Content.Operation)
	}
}

func TestOperationChangeRefusals(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	user := fx.userRule(t, true)
	observe := domain.LadoRuleObserve
	proof := fx.presence("never-used-AAAAAAAAAAAAAAAA", false, nil)
	name := "Korean commits"
	ceiling := domain.PermissionModeBypassPermissions
	cases := []struct {
		name string
		id   domain.LadoRuleID
		in   UpdateInput
		kind apierr.Kind
		code string
	}{
		// A protected rule always enforces: its operation is refused as
		// such, before the protected check.
		{"protected gate", domain.LadoRulePlanApproval, UpdateInput{BaseVersion: 1, Operation: &observe, Presence: proof}, apierr.KindInvalid, domain.LadoRuleOperationInvalidCode},
		{"protected validator", domain.LadoRuleProtectedPaths, UpdateInput{BaseVersion: 1, Operation: &observe, Presence: proof}, apierr.KindInvalid, domain.LadoRuleOperationInvalidCode},
		// A prompt rule blocks nothing, a plan role's rule only guides.
		{"prompt rule", user.ID, UpdateInput{BaseVersion: 1, Operation: &observe, Presence: proof}, apierr.KindInvalid, domain.LadoRuleOperationInvalidCode},
		{"plan role", domain.LadoRulePlanDesigner, UpdateInput{BaseVersion: 1, Operation: &observe, Presence: proof}, apierr.KindInvalid, domain.LadoRuleOperationInvalidCode},
		// The mode changes alone.
		{"with an edit", domain.LadoRuleKoreanCommits, UpdateInput{BaseVersion: 1, Operation: &observe, Name: &name, Presence: proof}, apierr.KindInvalid, domain.LadoRuleOperationInvalidCode},
		{"with a ceiling", domain.LadoRulePermissionCeiling, UpdateInput{BaseVersion: 1, Operation: &observe, CeilingMode: &ceiling, Presence: proof}, apierr.KindInvalid, domain.LadoRuleOperationInvalidCode},
		{"unknown mode", domain.LadoRuleKoreanCommits, UpdateInput{BaseVersion: 1, Operation: ptr(domain.LadoRuleOperation("audit")), Presence: proof}, apierr.KindInvalid, domain.LadoRuleOperationInvalidCode},
		{"unknown rule", "lado-rule-missing", UpdateInput{BaseVersion: 1, Operation: &observe, Presence: proof}, apierr.KindNotFound, "LADO_RULE_NOT_FOUND"},
		{"stale base", domain.LadoRuleKoreanCommits, UpdateInput{BaseVersion: 5, Operation: &observe, Presence: proof}, apierr.KindConflict, "LADO_RULE_CHANGED"},
		// Either way needs the developer's presence.
		{"no presence", domain.LadoRuleKoreanCommits, UpdateInput{BaseVersion: 1, Operation: &observe}, apierr.KindForbidden, "LADO_PRESENCE_REQUIRED"},
	}
	before := fx.rows(t)
	for _, tc := range cases {
		_, err := fx.svc.Update(ctx, tc.id, tc.in)
		t.Run(tc.name, func(t *testing.T) { wantAPIError(t, err, tc.kind, tc.code) })
	}
	if after := fx.rows(t); after != before {
		t.Fatalf("refused changes wrote rows: %+v, want %+v", after, before)
	}
}

func TestOperationChangeWithProofRecordsAuditAndAsksForReview(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	// The Korean rule is on, and a task's approval pinned it enforcing.
	if _, err := fx.svc.SetBinding(ctx, BindingInput{RuleID: domain.LadoRuleKoreanCommits, Scope: domain.LadoScopeGlobal, State: domain.LadoBindingOn}); err != nil {
		t.Fatal(err)
	}
	task, rev := fx.plan(t, fx.task(t, "claude-code"), domain.PermissionModeAuto)
	task, snapshot := fx.approve(t, task, rev)
	want := []ImpactTask{{ID: task.ID, ProjectID: "demo", Title: task.Issue.Title, IssueRef: task.IssueRef}}

	observe, enforce := domain.LadoRuleObserve, domain.LadoRuleEnforce
	dry, err := fx.svc.Update(ctx, domain.LadoRuleKoreanCommits, UpdateInput{BaseVersion: 1, Operation: &observe, DryRun: true})
	if err != nil || dry.Applied || !reflect.DeepEqual(dry.Impact.Tasks, want) {
		t.Fatalf("dry run = (%+v, %v), want the approved task in its impact", dry, err)
	}

	nonce := "operation-nonce-AAAAAAAAAAAAAAAA"
	var asked []string
	got, err := fx.svc.Update(ctx, domain.LadoRuleKoreanCommits, UpdateInput{
		BaseVersion: 1, Operation: &observe, Reason: "try it first", Presence: fx.presence(nonce, false, &asked),
	})
	if err != nil || !got.Applied || !reflect.DeepEqual(got.Impact.Tasks, want) {
		t.Fatalf("Update = (%+v, %v), want applied with the approved task in its impact", got, err)
	}
	if wantAsked := []string{"rule.protected_change " + string(domain.LadoRuleKoreanCommits)}; !slices.Equal(asked, wantAsked) {
		t.Fatalf("presence asked for %v, want %v", asked, wantAsked)
	}
	v := got.Rule.Rule.Version
	if v.Number != 2 || v.Actor != "human" || v.Content.Operation != domain.LadoRuleObserve || got.Rule.Operation != domain.LadoRuleObserve {
		t.Fatalf("version = %+v (view operation %q), want version 2 in observe by human", v, got.Rule.Operation)
	}
	// Only the operation changed.
	before := fx.rule(t, domain.LadoRuleKoreanCommits)
	prev := v.Content
	prev.Operation = ""
	if versions, err := fx.store.ListLadoRuleVersions(ctx, domain.LadoRuleKoreanCommits); err != nil || len(versions) != 2 || prev.SHA256() != versions[0].SHA256 {
		t.Fatalf("versions = %d (%v), want 2 whose last differs from the one before only by its operation", len(versions), err)
	}
	if before.Version.Number != 2 {
		t.Fatalf("stored version %d, want 2", before.Version.Number)
	}
	event := fx.lastEvent(t)
	wantPayload := map[string]any{"from": "enforce", "to": "observe", "version": float64(2), "proof": nonce, "dev": false, "reason": "try it first"}
	if event.Action != "rule.operation_changed" || event.Actor != "human" || event.Subject != string(domain.LadoRuleKoreanCommits) || !reflect.DeepEqual(event.Payload, wantPayload) {
		t.Fatalf("audit event = %+v, want rule.operation_changed by human with %v", event, wantPayload)
	}

	// The approval pinned enforce: the task needs a new one.
	if current, err := fx.svc.CurrentSHA256(ctx, task); err != nil || current == snapshot.SHA256 {
		t.Fatalf("CurrentSHA256 = %s, %v, want another hash than the approval's", current, err)
	}
	view, err := fx.svc.Effective(ctx, EffectiveInput{TaskID: task.ID})
	if err != nil || view.Approved == nil || view.Approved.Matches || !slices.Equal(view.Approved.Changed, []domain.LadoRuleID{domain.LadoRuleKoreanCommits}) {
		t.Fatalf("approved = %+v, %v, want the Korean rule changed since", view.Approved, err)
	}

	// The same mode again changes nothing and asks for no presence.
	same, err := fx.svc.Update(ctx, domain.LadoRuleKoreanCommits, UpdateInput{BaseVersion: 2, Operation: &observe})
	if err != nil || len(same.Impact.Tasks) != 0 || same.Rule.Rule.Version.Number != 2 {
		t.Fatalf("observe again = (%+v, %v), want no change", same, err)
	}

	// Back to enforce, by development presence, stores the empty operation.
	if _, err := fx.svc.Update(ctx, domain.LadoRuleKoreanCommits, UpdateInput{BaseVersion: 2, Operation: &enforce, Presence: fx.presence("dev-operation-AAAAAAAAAAAAAAAA", true, nil)}); err != nil {
		t.Fatal(err)
	}
	if v := fx.rule(t, domain.LadoRuleKoreanCommits).Version; v.Number != 3 || v.Actor != "human:dev-presence" || v.Content.Operation != "" {
		t.Fatalf("version = %+v, want version 3 in enforce (empty) by human:dev-presence", v)
	}
	if event := fx.lastEvent(t); event.Action != "rule.operation_changed" || event.Payload["from"] != "observe" || event.Payload["to"] != "enforce" || event.Payload["dev"] != true {
		t.Fatalf("audit event = %+v, want a development change from observe to enforce", event)
	}
}

func TestViewsReadObservationsOnlyForRulesWithAnOperation(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	store := fx.observing()
	store.counts[domain.LadoRuleKoreanCommits] = domain.LadoRuleObservationCounts{Runs: 2, Heads: 5}

	// A prompt rule's dry run, which rule proposals run for each proposal,
	// reads no counts.
	created, err := fx.svc.Create(ctx, CreateInput{Name: "Small commits", Instruction: "Keep commits small.", Scope: domain.LadoScopeGlobal, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if n := store.reads(); n != 0 {
		t.Fatalf("a prompt rule's dry run read observation counts %d times, want 0", n)
	}
	if created.Rule.Operation != "" || created.Rule.ObservedRuns != 0 || created.Rule.ObservedHeads != 0 {
		t.Fatalf("prompt rule view = %+v, want no operation and no counts", created.Rule)
	}

	// The list reads them once, for the rules with an operation only.
	views, err := fx.svc.List(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if want := [][]domain.LadoRuleID{{domain.LadoRuleKoreanCommits}}; !reflect.DeepEqual(store.asked, want) {
		t.Fatalf("List read counts for %v, want one read for %v", store.asked, want)
	}
	for _, view := range views {
		switch {
		case view.Rule.ID == domain.LadoRuleKoreanCommits:
			if view.Operation != domain.LadoRuleEnforce || view.ObservedRuns != 2 || view.ObservedHeads != 5 {
				t.Errorf("Korean rule view: operation %q, runs %d, heads %d; want enforce, 2, 5", view.Operation, view.ObservedRuns, view.ObservedHeads)
			}
		case view.Operation != "" || view.ObservedRuns != 0 || view.ObservedHeads != 0:
			t.Errorf("%s view: operation %q, runs %d, heads %d; want none", view.Rule.ID, view.Operation, view.ObservedRuns, view.ObservedHeads)
		}
	}

	// A protected rule's view reads none.
	if _, _, err := fx.svc.Rule(ctx, domain.LadoRulePlanApproval); err != nil {
		t.Fatal(err)
	}
	if n := store.reads(); n != 1 {
		t.Fatalf("a protected rule's view read counts: %d reads in all, want 1", n)
	}
}

func TestObservations(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	store := fx.observing()
	store.counts[domain.LadoRuleKoreanCommits] = domain.LadoRuleObservationCounts{Runs: 1, Heads: 2}
	store.outcomes = []domain.LadoRuleOutcome{{RuleID: domain.LadoRuleKoreanCommits, HeadSHA: "abc", Outcome: domain.LadoVerifyFail}}

	got, err := fx.svc.Observations(ctx, domain.LadoRuleKoreanCommits, 7)
	if err != nil || got.Runs != 1 || got.Heads != 2 || !reflect.DeepEqual(got.Outcomes, store.outcomes) || !slices.Equal(store.listed, []int{7}) {
		t.Fatalf("Observations = (%+v, %v), listed with %v; want the store's counts and outcomes at limit 7", got, err, store.listed)
	}

	// A rule without an operation observed nothing, read nothing.
	got, err = fx.svc.Observations(ctx, domain.LadoRulePlanApproval, 20)
	if err != nil || got.Runs != 0 || got.Heads != 0 || got.Outcomes == nil || len(got.Outcomes) != 0 || len(store.listed) != 1 {
		t.Fatalf("protected rule = (%+v, %v), want zero counts and an empty list without a read", got, err)
	}

	_, err = fx.svc.Observations(ctx, "lado-rule-missing", 20)
	wantAPIError(t, err, apierr.KindNotFound, "LADO_RULE_NOT_FOUND")
}
