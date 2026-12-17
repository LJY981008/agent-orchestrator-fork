package ladopolicy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

var serviceEpoch = time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC)

// fakeBlobs is the blob store of pinned plans.
type fakeBlobs struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (b *fakeBlobs) put(content string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	sum := sha256.Sum256([]byte(content))
	key := hex.EncodeToString(sum[:])
	b.data[key] = []byte(content)
	return key
}

func (b *fakeBlobs) Get(sum string, limit int64) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	data, ok := b.data[sum]
	switch {
	case !ok:
		return nil, fmt.Errorf("blob %s is missing", sum)
	case int64(len(data)) > limit:
		return nil, fmt.Errorf("blob %s is over %d bytes", sum, limit)
	}
	return data, nil
}

// serviceFixture is a policy service on a real store, with the built-in
// rules seeded and two LADO projects, demo and other.
type serviceFixture struct {
	svc   *Service
	store *sqlite.Store
	raw   *sql.DB
	blobs *fakeBlobs
	now   time.Time
	tasks int
	plans int
}

func newServiceFixture(t *testing.T) *serviceFixture {
	t.Helper()
	fx := newBareServiceFixture(t)
	if err := fx.svc.EnsureBuiltins(context.Background()); err != nil {
		t.Fatalf("EnsureBuiltins: %v", err)
	}
	return fx
}

// newBareServiceFixture is newServiceFixture before the daemon seeds the
// built-in rules.
func newBareServiceFixture(t *testing.T) *serviceFixture {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	store := sqlitetest.MustOpenAt(t, dir)
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "ao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open raw connection: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	fx := &serviceFixture{store: store, raw: raw, blobs: &fakeBlobs{data: map[string][]byte{}}, now: serviceEpoch}
	for _, project := range []domain.ProjectRecord{
		{ID: "demo", DisplayName: "Demo", Path: t.TempDir(), RegisteredAt: serviceEpoch},
		{ID: "other", DisplayName: "Other", Path: t.TempDir(), RegisteredAt: serviceEpoch},
	} {
		if err := store.UpsertProject(ctx, project); err != nil {
			t.Fatalf("seed project %s: %v", project.ID, err)
		}
		if _, err := store.SetLadoMode(ctx, domain.ProjectID(project.ID), true, serviceEpoch); err != nil {
			t.Fatalf("turn on LADO mode for %s: %v", project.ID, err)
		}
	}
	ids := 0
	fx.svc = New(Deps{
		Store:    store,
		Projects: store,
		Blobs:    fx.blobs,
		AOBuild:  "0.42.0",
		Clock:    func() time.Time { return fx.now },
		NewID: func() string {
			ids++
			return strconv.Itoa(ids)
		},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	return fx
}

// task adds a task of demo with an open issue, run by agent.
func (fx *serviceFixture) task(t *testing.T, agent string) domain.LadoTask {
	t.Helper()
	return fx.taskOf(t, "demo", agent)
}

// taskOf adds a task of the project with an open issue, run by agent.
func (fx *serviceFixture) taskOf(t *testing.T, project domain.ProjectID, agent string) domain.LadoTask {
	t.Helper()
	fx.tasks++
	n := fx.tasks
	task, err := fx.store.CreateLadoTask(context.Background(), domain.LadoTask{
		ID:        domain.LadoTaskID(fmt.Sprintf("lado-task-%d", n)),
		ProjectID: project,
		Repo:      domain.TrackerRepo{Provider: domain.TrackerProviderGitHub, Native: "acme/demo"},
		IssueRef:  domain.IssueID(fmt.Sprintf("github:acme/demo#%d", n)),
		Issue: domain.LadoObservedIssue{
			Title:          fmt.Sprintf("Task %d", n),
			State:          domain.IssueOpen,
			URL:            fmt.Sprintf("https://github.com/acme/demo/issues/%d", n),
			SnapshotSHA256: strings.Repeat("1", 64),
			ObservedAt:     fx.now,
		},
		Agent:     agent,
		CreatedAt: fx.now,
		UpdatedAt: fx.now,
	})
	if err != nil {
		t.Fatalf("CreateLadoTask: %v", err)
	}
	return task
}

const planTemplate = `---
task: %s
issue: %s
base_ref: main
steps:
  - Add the login route
acceptance_criteria:
  - A user can sign in
affected_paths:
  - backend/**
test_commands:
  - go test ./...
risk: low
permission_ceiling: %s
review:
  required: false
plan_source: issue
---

Plan.
`

// plan pins a revision of the task's plan that asks for ceiling, as the task
// service does, and returns the task as the store reads it then.
func (fx *serviceFixture) plan(t *testing.T, task domain.LadoTask, ceiling domain.PermissionMode) (domain.LadoTask, domain.LadoPlanRevision) {
	t.Helper()
	ctx := context.Background()
	fx.plans++
	sum := fx.blobs.put(fmt.Sprintf(planTemplate, task.ID, task.IssueRef, ceiling))
	req, err := fx.store.CreateLadoPlanRequest(ctx, domain.LadoPlanRequest{
		ID:                  domain.LadoPlanRequestID(fmt.Sprintf("lado-plan-request-%d", fx.plans)),
		TaskID:              task.ID,
		SessionID:           "demo-orchestrator-1",
		IssueSnapshotSHA256: strings.Repeat("1", 64),
		RequestedAt:         fx.now,
	})
	if err != nil {
		t.Fatalf("CreateLadoPlanRequest: %v", err)
	}
	rev, created, err := fx.store.PinLadoPlanRevision(ctx, domain.LadoPlanRevision{
		ID:                  domain.LadoPlanRevisionID(fmt.Sprintf("lado-plan-%d", fx.plans)),
		TaskID:              task.ID,
		RequestID:           req.ID,
		SessionID:           "demo-orchestrator-1",
		Path:                domain.LadoPlanPath(task.ID),
		ArtifactVersion:     fx.plans,
		Source:              "agent",
		SHA256:              sum,
		BaseRef:             "main",
		BaseSHA:             strings.Repeat("c", 40),
		IssueSnapshotSHA256: strings.Repeat("1", 64),
		CreatedAt:           fx.now,
	})
	if err != nil || !created {
		t.Fatalf("PinLadoPlanRevision = (%v, %v), want a new revision", created, err)
	}
	return fx.reload(t, task.ID), rev
}

// approve approves the revision with the rules' snapshot of it and queues it
// as "lado-queue-<revision>", as the task service does, and returns the task
// and the stored snapshot.
func (fx *serviceFixture) approve(t *testing.T, task domain.LadoTask, rev domain.LadoPlanRevision) (domain.LadoTask, domain.LadoPolicySnapshot) {
	t.Helper()
	ctx := context.Background()
	snapshot, err := fx.svc.Snapshot(ctx, task, rev)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	id := domain.LadoPlanApprovalID("lado-approval-" + string(rev.ID))
	proof := domain.LadoPresenceProof{
		Nonce: "approve-" + string(rev.ID) + "-AAAAAAAAAAAAAAAA", Action: domain.LadoPresencePlanApprove, SubjectID: string(rev.ID),
		ExpiresAt: fx.now.Add(time.Minute), UsedAt: fx.now,
	}
	if _, _, err := fx.store.ApproveLadoPlan(ctx,
		domain.LadoPlanApproval{ID: id, RevisionID: rev.ID, TaskID: task.ID, SHA256: rev.SHA256, ProofNonce: proof.Nonce, ApprovedAt: fx.now},
		proof,
		domain.LadoAuditEvent{At: fx.now, Actor: "human", Action: "plan.approved", SubjectKind: "plan_revision", SubjectID: string(rev.ID), Payload: json.RawMessage(`{}`)},
		&snapshot, &domain.LadoQueueEntry{ID: queueEntryOf(rev)},
	); err != nil {
		t.Fatalf("ApproveLadoPlan: %v", err)
	}
	stored, ok, err := fx.store.LadoPolicySnapshot(ctx, id)
	if err != nil || !ok {
		t.Fatalf("LadoPolicySnapshot = (%v, %v)", ok, err)
	}
	return fx.reload(t, task.ID), stored
}

// queueEntryOf names the queue entry approve gives the revision's approval.
func queueEntryOf(rev domain.LadoPlanRevision) domain.LadoQueueEntryID {
	return domain.LadoQueueEntryID("lado-queue-" + string(rev.ID))
}

// approvedTask adds a task of demo run by agent whose plan the developer
// approved under the rules as they are now.
func (fx *serviceFixture) approvedTask(t *testing.T, agent string) domain.LadoTask {
	t.Helper()
	task, rev := fx.plan(t, fx.task(t, agent), domain.PermissionModeAuto)
	task, _ = fx.approve(t, task, rev)
	return task
}

func (fx *serviceFixture) reload(t *testing.T, id domain.LadoTaskID) domain.LadoTask {
	t.Helper()
	task, ok, err := fx.store.LadoTask(context.Background(), id)
	if err != nil || !ok {
		t.Fatalf("LadoTask %s = (%v, %v)", id, ok, err)
	}
	return task
}

// userRule creates a user rule at Global, on or off.
func (fx *serviceFixture) userRule(t *testing.T, on bool) domain.LadoRule {
	t.Helper()
	got, err := fx.svc.Create(context.Background(), CreateInput{
		Name: "Test before commit", Category: "git", Instruction: "Run the tests before every commit.",
		Scope: domain.LadoScopeGlobal, On: on,
	})
	if err != nil || !got.Applied {
		t.Fatalf("Create = (%+v, %v), want an applied rule", got, err)
	}
	return got.Rule.Rule
}

// presence returns a presence check that hands out a proof with the nonce
// and records what it was asked for.
func (fx *serviceFixture) presence(nonce string, dev bool, asked *[]string) func(action, subject string) (domain.LadoPresenceProof, error) {
	return func(action, subject string) (domain.LadoPresenceProof, error) {
		if asked != nil {
			*asked = append(*asked, action+" "+subject)
		}
		return domain.LadoPresenceProof{
			Nonce: nonce, Action: action, SubjectID: subject, Dev: dev, ExpiresAt: fx.now.Add(time.Minute), UsedAt: fx.now,
		}, nil
	}
}

type ruleRows struct{ rules, versions, bindings, events, proofs int }

func (fx *serviceFixture) rows(t *testing.T) ruleRows {
	t.Helper()
	var rows ruleRows
	for table, n := range map[string]*int{
		"lado_rules":           &rows.rules,
		"lado_rule_versions":   &rows.versions,
		"lado_rule_bindings":   &rows.bindings,
		"lado_audit_events":    &rows.events,
		"lado_presence_proofs": &rows.proofs,
	} {
		if err := fx.raw.QueryRow("SELECT COUNT(*) FROM " + table).Scan(n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
	}
	return rows
}

type auditRow struct {
	Actor, Action, Subject string
	Payload                map[string]any
}

// events returns the audit log, oldest first.
func (fx *serviceFixture) events(t *testing.T) []auditRow {
	t.Helper()
	rows, err := fx.raw.Query(`SELECT actor, action, subject_id, payload_json FROM lado_audit_events ORDER BY id`)
	if err != nil {
		t.Fatalf("read audit events: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var events []auditRow
	for rows.Next() {
		var event auditRow
		var payload string
		if err := rows.Scan(&event.Actor, &event.Action, &event.Subject, &payload); err != nil {
			t.Fatalf("scan audit event: %v", err)
		}
		if err := json.Unmarshal([]byte(payload), &event.Payload); err != nil {
			t.Fatalf("decode audit payload %s: %v", payload, err)
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read audit events: %v", err)
	}
	return events
}

func (fx *serviceFixture) lastEvent(t *testing.T) auditRow {
	t.Helper()
	events := fx.events(t)
	if len(events) == 0 {
		t.Fatal("the audit log is empty")
	}
	return events[len(events)-1]
}

func (fx *serviceFixture) rule(t *testing.T, id domain.LadoRuleID) domain.LadoRule {
	t.Helper()
	rule, ok, err := fx.store.LadoRule(context.Background(), id)
	if err != nil || !ok {
		t.Fatalf("LadoRule %s = (%v, %v)", id, ok, err)
	}
	return rule
}

// entry returns the rule's entry in a resolution.
func entry(t *testing.T, r Resolution, id domain.LadoRuleID) Entry {
	t.Helper()
	for _, e := range r.Entries {
		if e.Rule.ID == id {
			return e
		}
	}
	t.Fatalf("rule %s is not in the resolution", id)
	return Entry{}
}

// wantAPIError fails unless err is an API error of the kind with one of the
// codes.
func wantAPIError(t *testing.T, err error, kind apierr.Kind, codes ...string) {
	t.Helper()
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Kind != kind || !slices.Contains(codes, apiErr.Code) {
		t.Fatalf("error = %#v, want kind %d with code %v", err, kind, codes)
	}
}

func ptr[T any](v T) *T { return &v }

func TestCreateRuleAtEachScope(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	task := fx.task(t, "claude-code")
	create := func(t *testing.T, in CreateInput) RuleView {
		t.Helper()
		in.Name, in.Category, in.Instruction = "Test before commit", "git", "Run the tests before every commit."
		got, err := fx.svc.Create(ctx, in)
		if err != nil || !got.Applied {
			t.Fatalf("Create(%+v) = (%+v, %v), want an applied rule", in, got, err)
		}
		rule := got.Rule.Rule
		if v := rule.Version; v.Number != 1 || v.Actor != "api" || v.ID == "" || rule.Builtin || rule.Protected ||
			!slices.Equal(v.Content.Enforcement, []domain.LadoEnforcement{domain.LadoEnforcementPrompt}) {
			t.Fatalf("created rule = %+v, want a user prompt rule at version 1 by api", rule)
		}
		if event := fx.lastEvent(t); event.Action != "rule.created" || event.Actor != "api" || event.Subject != string(rule.ID) {
			t.Fatalf("audit event = %+v, want rule.created by api", event)
		}
		if stored := fx.rule(t, rule.ID); !reflect.DeepEqual(stored, rule) {
			t.Fatalf("stored rule = %+v, want the returned %+v", stored, rule)
		}
		return got.Rule
	}
	effective := func(t *testing.T, in EffectiveInput, id domain.LadoRuleID) Entry {
		t.Helper()
		view, err := fx.svc.Effective(ctx, in)
		if err != nil {
			t.Fatalf("Effective(%+v): %v", in, err)
		}
		return entry(t, view.Resolution, id)
	}

	t.Run("global on", func(t *testing.T) {
		got := create(t, CreateInput{Scope: domain.LadoScopeGlobal, On: true})
		if got.Rule.Global != domain.LadoBindingOn || len(got.Rule.Overrides) != 0 {
			t.Fatalf("rule = %+v, want on at Global without overrides", got.Rule)
		}
		for _, project := range []domain.ProjectID{"demo", "other"} {
			if e := effective(t, EffectiveInput{ProjectID: project}, got.Rule.ID); !e.On || e.Source.Scope != domain.LadoScopeGlobal {
				t.Fatalf("%s: entry = %+v, want on from Global", project, e)
			}
		}
	})
	t.Run("global off", func(t *testing.T) {
		got := create(t, CreateInput{Scope: domain.LadoScopeGlobal})
		if got.Rule.Global != domain.LadoBindingOff || len(got.Rule.Overrides) != 0 {
			t.Fatalf("rule = %+v, want off at Global without overrides", got.Rule)
		}
		if e := effective(t, EffectiveInput{ProjectID: "demo"}, got.Rule.ID); e.On {
			t.Fatalf("entry = %+v, want off", e)
		}
	})
	t.Run("project", func(t *testing.T) {
		got := create(t, CreateInput{Scope: domain.LadoScopeProject, ScopeID: "demo", On: true})
		want := []domain.LadoRuleBinding{{RuleID: got.Rule.ID, Scope: domain.LadoScopeProject, ScopeID: "demo", State: domain.LadoBindingForceOn, UpdatedAt: fx.now}}
		if got.Rule.Global != domain.LadoBindingOff || !reflect.DeepEqual(got.Rule.Overrides, want) {
			t.Fatalf("rule = %+v, want off at Global and forced on for demo", got.Rule)
		}
		if label := got.Labels[LabelKey(domain.LadoScopeProject, "demo")]; label != "Demo" {
			t.Fatalf("labels = %v, want demo named Demo", got.Labels)
		}
		if e := effective(t, EffectiveInput{ProjectID: "demo"}, got.Rule.ID); !e.On || e.Source.Scope != domain.LadoScopeProject {
			t.Fatalf("demo: entry = %+v, want on from the project", e)
		}
		if e := effective(t, EffectiveInput{ProjectID: "other"}, got.Rule.ID); e.On {
			t.Fatalf("other: entry = %+v, want off", e)
		}
	})
	t.Run("task", func(t *testing.T) {
		got := create(t, CreateInput{Scope: domain.LadoScopeTask, ScopeID: string(task.ID)})
		want := []domain.LadoRuleBinding{{RuleID: got.Rule.ID, Scope: domain.LadoScopeTask, ScopeID: string(task.ID), State: domain.LadoBindingForceOn, UpdatedAt: fx.now}}
		if got.Rule.Global != domain.LadoBindingOff || !reflect.DeepEqual(got.Rule.Overrides, want) {
			t.Fatalf("rule = %+v, want off at Global and forced on for the task", got.Rule)
		}
		if label := got.Labels[LabelKey(domain.LadoScopeTask, string(task.ID))]; label != "Task 1" {
			t.Fatalf("labels = %v, want the task named by its issue title", got.Labels)
		}
		if e := effective(t, EffectiveInput{TaskID: task.ID}, got.Rule.ID); !e.On || e.Source.Scope != domain.LadoScopeTask {
			t.Fatalf("task: entry = %+v, want on from the task", e)
		}
		if e := effective(t, EffectiveInput{ProjectID: "demo"}, got.Rule.ID); e.On {
			t.Fatalf("demo: entry = %+v, want off", e)
		}
	})

	cancelled := fx.task(t, "claude-code")
	if _, _, err := fx.store.CancelLadoTask(ctx, cancelled.ID, fx.now); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("규", maxNameRunes+1)
	refused := []struct {
		name string
		in   CreateInput
		kind apierr.Kind
		code string
	}{
		{"cancelled task", CreateInput{Name: "N", Instruction: "I", Scope: domain.LadoScopeTask, ScopeID: string(cancelled.ID)}, apierr.KindConflict, "LADO_TASK_CANCELLED"},
		{"unknown project", CreateInput{Name: "N", Instruction: "I", Scope: domain.LadoScopeProject, ScopeID: "missing"}, apierr.KindNotFound, "LADO_SCOPE_NOT_FOUND"},
		{"unknown scope", CreateInput{Name: "N", Instruction: "I", Scope: "team", ScopeID: "demo"}, apierr.KindInvalid, "LADO_BINDING_SCOPE_INVALID"},
		{"no name", CreateInput{Name: "  ", Instruction: "I", Scope: domain.LadoScopeGlobal}, apierr.KindInvalid, "LADO_RULE_NAME_REQUIRED"},
		{"long name", CreateInput{Name: long, Instruction: "I", Scope: domain.LadoScopeGlobal}, apierr.KindInvalid, "LADO_RULE_NAME_TOO_LONG"},
		{"no instruction", CreateInput{Name: "N", Scope: domain.LadoScopeGlobal}, apierr.KindInvalid, "LADO_RULE_INSTRUCTION_REQUIRED"},
		{"unknown conflict", CreateInput{Name: "N", Instruction: "I", Conflicts: []domain.LadoRuleID{"lado-rule-missing"}, Scope: domain.LadoScopeGlobal}, apierr.KindInvalid, "LADO_RULE_CONFLICT_UNKNOWN"},
		{"protected conflict", CreateInput{Name: "N", Instruction: "I", Conflicts: []domain.LadoRuleID{domain.LadoRulePlanApproval}, Scope: domain.LadoScopeGlobal}, apierr.KindInvalid, "LADO_RULE_CONFLICT_PROTECTED"},
	}
	before := fx.rows(t)
	for _, tc := range refused {
		_, err := fx.svc.Create(ctx, tc.in)
		wantAPIError(t, err, tc.kind, tc.code)
	}
	// A rule cannot name itself: it has no id before it exists, so an edit
	// tries.
	rule := fx.rule(t, domain.LadoRuleKoreanCommits)
	_, err := fx.svc.Update(ctx, rule.ID, UpdateInput{BaseVersion: 1, Conflicts: &[]domain.LadoRuleID{rule.ID}})
	wantAPIError(t, err, apierr.KindInvalid, "LADO_RULE_CONFLICT_SELF")
	if after := fx.rows(t); after != before {
		t.Fatalf("rows after refused changes = %+v, want %+v", after, before)
	}
	// The limit counts characters, not bytes.
	if _, err := fx.svc.Create(ctx, CreateInput{Name: long[:len(long)-len("규")], Instruction: "I", Scope: domain.LadoScopeGlobal, DryRun: true}); err != nil {
		t.Fatalf("a %d-character name = %v, want it accepted", maxNameRunes, err)
	}
}

func TestUpdateRuleAddsAVersion(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	rule := fx.userRule(t, true)

	got, err := fx.svc.Update(ctx, rule.ID, UpdateInput{BaseVersion: 1, Instruction: ptr("Write the test first."), Reason: "clearer"})
	if err != nil || !got.Applied {
		t.Fatalf("Update = (%+v, %v), want applied", got, err)
	}
	if v := got.Rule.Rule.Version; v.Number != 2 || v.Content.Instruction != "Write the test first." || v.Actor != "api" || v.SHA256 != v.Content.SHA256() {
		t.Fatalf("version = %+v, want version 2 by api with the new instruction", v)
	}
	event := fx.lastEvent(t)
	if event.Action != "rule.updated" || event.Actor != "api" || event.Subject != string(rule.ID) ||
		event.Payload["version"] != float64(2) || event.Payload["reason"] != "clearer" {
		t.Fatalf("audit event = %+v, want rule.updated of version 2", event)
	}

	before := fx.rows(t)
	same, err := fx.svc.Update(ctx, rule.ID, UpdateInput{BaseVersion: 2, Name: ptr(" Test before commit "), Instruction: ptr("Write the test first.\n")})
	if err != nil || same.Rule.Rule.Version.Number != 2 {
		t.Fatalf("an edit that changes nothing = (%+v, %v), want version 2 kept", same, err)
	}
	if after := fx.rows(t); after != before {
		t.Fatalf("rows after an edit that changes nothing = %+v, want %+v", after, before)
	}
	_, versions, err := fx.svc.Rule(ctx, rule.ID)
	if err != nil || len(versions) != 2 || versions[0].Content.Instruction != "Run the tests before every commit." || versions[1].Content.Instruction != "Write the test first." {
		t.Fatalf("versions = %+v, %v, want the first and the edited one", versions, err)
	}
}

func TestUpdateRuleRefusesAStaleBase(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	rule := fx.userRule(t, false)
	if _, err := fx.svc.Update(ctx, rule.ID, UpdateInput{BaseVersion: 1, Instruction: ptr("Second.")}); err != nil {
		t.Fatal(err)
	}

	before := fx.rows(t)
	for _, dryRun := range []bool{false, true} {
		_, err := fx.svc.Update(ctx, rule.ID, UpdateInput{BaseVersion: 1, Instruction: ptr("Third."), DryRun: dryRun})
		wantAPIError(t, err, apierr.KindConflict, "LADO_RULE_CHANGED")
		var apiErr *apierr.Error
		if !errors.As(err, &apiErr) || apiErr.Details["baseVersion"] != 1 {
			t.Fatalf("details = %v, want the stale base", apiErr.Details)
		}
	}
	if after := fx.rows(t); after != before {
		t.Fatalf("rows after a stale edit = %+v, want %+v", after, before)
	}
	if got := fx.rule(t, rule.ID).Version; got.Number != 2 || got.Content.Instruction != "Second." {
		t.Fatalf("active version = %+v, want version 2 kept", got)
	}
}

// A deleted rule stays in the conflicts of a rule that named it, so the
// editor sends it back with every change of the list. It must not block the
// change; a rule the change adds is still checked.
func TestUpdateKeepsConflictsWithADeletedRule(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	create := func(name string, conflicts ...domain.LadoRuleID) domain.LadoRule {
		t.Helper()
		got, err := fx.svc.Create(ctx, CreateInput{Name: name, Instruction: name + ".", Conflicts: conflicts, Scope: domain.LadoScopeGlobal})
		if err != nil || !got.Applied {
			t.Fatalf("Create %s = (%+v, %v), want an applied rule", name, got, err)
		}
		return got.Rule.Rule
	}
	b := create("Squash merges")
	a := create("Merge commits", b.ID)
	// No snapshot used B, so it can be deleted.
	if err := fx.svc.Delete(ctx, b.ID); err != nil {
		t.Fatalf("Delete B: %v", err)
	}
	c := create("Linear history")

	got, err := fx.svc.Update(ctx, a.ID, UpdateInput{BaseVersion: 1, Conflicts: &[]domain.LadoRuleID{b.ID, c.ID}})
	if err != nil || !got.Applied {
		t.Fatalf("adding C next to the deleted B = (%+v, %v), want applied", got, err)
	}
	want := []domain.LadoRuleID{b.ID, c.ID}
	slices.Sort(want)
	if v := fx.rule(t, a.ID).Version; v.Number != 2 || !slices.Equal(v.Content.Conflicts, want) {
		t.Fatalf("A's active version = %+v, want version 2 conflicting with %v", v, want)
	}

	before := fx.rows(t)
	for code, added := range map[string]domain.LadoRuleID{
		"LADO_RULE_CONFLICT_UNKNOWN":   "lado-rule-missing",
		"LADO_RULE_CONFLICT_SELF":      a.ID,
		"LADO_RULE_CONFLICT_PROTECTED": domain.LadoRulePlanApproval,
	} {
		_, err := fx.svc.Update(ctx, a.ID, UpdateInput{BaseVersion: 2, Conflicts: &[]domain.LadoRuleID{b.ID, c.ID, added}})
		wantAPIError(t, err, apierr.KindInvalid, code)
	}
	// A new rule has no list to keep: every rule it names must exist.
	_, err = fx.svc.Create(ctx, CreateInput{Name: "Rebase", Instruction: "Rebase.", Conflicts: []domain.LadoRuleID{b.ID}, Scope: domain.LadoScopeGlobal})
	wantAPIError(t, err, apierr.KindInvalid, "LADO_RULE_CONFLICT_UNKNOWN")
	if after := fx.rows(t); after != before {
		t.Fatalf("rows after the refused changes = %+v, want %+v", after, before)
	}
}

// HARNESS 15.3: the protected gates stay on whatever an API caller asks.
func TestProtectedRulesRefuseBindingsArchiveAndDelete(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	task := fx.task(t, "claude-code")
	before := fx.rows(t)
	for _, id := range []domain.LadoRuleID{domain.LadoRulePlanApproval, domain.LadoRulePermissionCeiling} {
		attempts := []struct {
			name string
			run  func() error
		}{
			{"task force_off", func() error {
				_, err := fx.svc.SetBinding(ctx, BindingInput{RuleID: id, Scope: domain.LadoScopeTask, ScopeID: string(task.ID), State: domain.LadoBindingForceOff})
				return err
			}},
			{"task force_off as a dry run", func() error {
				_, err := fx.svc.SetBinding(ctx, BindingInput{RuleID: id, Scope: domain.LadoScopeTask, ScopeID: string(task.ID), State: domain.LadoBindingForceOff, DryRun: true})
				return err
			}},
			{"global off", func() error {
				_, err := fx.svc.SetBinding(ctx, BindingInput{RuleID: id, Scope: domain.LadoScopeGlobal, State: domain.LadoBindingOff})
				return err
			}},
			{"archive", func() error {
				_, err := fx.svc.Update(ctx, id, UpdateInput{BaseVersion: 1, Archived: ptr(true)})
				return err
			}},
			{"rename", func() error {
				_, err := fx.svc.Update(ctx, id, UpdateInput{BaseVersion: 1, Name: ptr("Optional")})
				return err
			}},
			{"delete", func() error { return fx.svc.Delete(ctx, id) }},
		}
		for _, attempt := range attempts {
			err := attempt.run()
			if attempt.name == "delete" {
				// Every protected rule is built in; either refusal holds.
				wantAPIError(t, err, apierr.KindForbidden, "LADO_RULE_PROTECTED", "LADO_RULE_BUILTIN")
				continue
			}
			wantAPIError(t, err, apierr.KindForbidden, "LADO_RULE_PROTECTED")
		}
	}
	bypass := domain.PermissionModeBypassPermissions
	_, err := fx.svc.Update(ctx, domain.LadoRulePlanApproval, UpdateInput{BaseVersion: 1, CeilingMode: &bypass, Presence: fx.presence("approval-mode-AAAAAAAAAAAAAAAA", false, nil)})
	wantAPIError(t, err, apierr.KindForbidden, "LADO_RULE_PROTECTED")
	if after := fx.rows(t); after != before {
		t.Fatalf("rows after refused changes = %+v, want %+v", after, before)
	}
	view, err := fx.svc.Effective(ctx, EffectiveInput{TaskID: task.ID})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []domain.LadoRuleID{domain.LadoRulePlanApproval, domain.LadoRulePermissionCeiling} {
		if e := entry(t, view.Resolution, id); !e.On {
			t.Fatalf("%s = %+v, want on", id, e)
		}
	}
}

// HARNESS 15.3: an agent calling the API cannot raise its own ceiling; only
// the desktop app's confirmation carries presence.
func TestCeilingChangeNeedsPresence(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	bypass := domain.PermissionModeBypassPermissions
	before := fx.rows(t)

	_, err := fx.svc.Update(ctx, domain.LadoRulePermissionCeiling, UpdateInput{BaseVersion: 1, CeilingMode: &bypass})
	wantAPIError(t, err, apierr.KindForbidden, "LADO_PRESENCE_REQUIRED")
	invalid := apierr.Forbidden("LADO_PRESENCE_INVALID", "The confirmation could not be verified.")
	_, err = fx.svc.Update(ctx, domain.LadoRulePermissionCeiling, UpdateInput{
		BaseVersion: 1, CeilingMode: &bypass,
		Presence: func(string, string) (domain.LadoPresenceProof, error) { return domain.LadoPresenceProof{}, invalid },
	})
	if !errors.Is(err, invalid) {
		t.Fatalf("a refused proof = %v, want the presence check's error", err)
	}
	for _, mode := range []domain.PermissionMode{domain.PermissionModeDefault, "yolo"} {
		_, err := fx.svc.Update(ctx, domain.LadoRulePermissionCeiling, UpdateInput{BaseVersion: 1, CeilingMode: &mode, Presence: fx.presence("never-used-AAAAAAAAAAAAAAAA", false, nil)})
		wantAPIError(t, err, apierr.KindInvalid, "LADO_RULE_CEILING_INVALID")
	}
	_, err = fx.svc.Update(ctx, domain.LadoRuleKoreanCommits, UpdateInput{BaseVersion: 1, CeilingMode: &bypass})
	wantAPIError(t, err, apierr.KindInvalid, "LADO_RULE_CEILING_INVALID")
	if after := fx.rows(t); after != before {
		t.Fatalf("rows after refused ceiling changes = %+v, want %+v", after, before)
	}

	// Showing the change needs no presence and keeps nothing.
	preview, err := fx.svc.Update(ctx, domain.LadoRulePermissionCeiling, UpdateInput{BaseVersion: 1, CeilingMode: &bypass, DryRun: true})
	if err != nil || preview.Applied || string(preview.Rule.Rule.Version.Content.Config) != `{"mode":"bypass-permissions"}` {
		t.Fatalf("dry run = (%+v, %v), want the change shown and not applied", preview, err)
	}
	if after := fx.rows(t); after != before {
		t.Fatalf("rows after a dry run = %+v, want %+v", after, before)
	}
	if got := fx.rule(t, domain.LadoRulePermissionCeiling).Version; got.Number != 1 || string(got.Content.Config) != `{"mode":"auto"}` {
		t.Fatalf("ceiling = %+v, want version 1 at auto", got)
	}
}

func TestCeilingChangeWithProofRecordsAudit(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	bypass := domain.PermissionModeBypassPermissions
	nonce := "ceiling-nonce-AAAAAAAAAAAAAAAA"
	var asked []string

	got, err := fx.svc.Update(ctx, domain.LadoRulePermissionCeiling, UpdateInput{
		BaseVersion: 1, CeilingMode: &bypass, Reason: "trusted repository", Presence: fx.presence(nonce, false, &asked),
	})
	if err != nil || !got.Applied {
		t.Fatalf("Update = (%+v, %v), want applied", got, err)
	}
	if want := []string{"rule.protected_change agent.permission.ceiling"}; !slices.Equal(asked, want) {
		t.Fatalf("presence asked for %v, want %v", asked, want)
	}
	if v := got.Rule.Rule.Version; v.Number != 2 || string(v.Content.Config) != `{"mode":"bypass-permissions"}` || v.Actor != "human" {
		t.Fatalf("version = %+v, want version 2 at bypass-permissions by human", v)
	}
	event := fx.lastEvent(t)
	want := map[string]any{"from": "auto", "to": "bypass-permissions", "version": float64(2), "proof": nonce, "dev": false, "reason": "trusted repository"}
	if event.Action != "rule.protected_changed" || event.Actor != "human" || event.Subject != string(domain.LadoRulePermissionCeiling) || !reflect.DeepEqual(event.Payload, want) {
		t.Fatalf("audit event = %+v, want rule.protected_changed by human with %v", event, want)
	}
	var action, subject string
	if err := fx.raw.QueryRow(`SELECT action, subject_id FROM lado_presence_proofs WHERE nonce = ?`, nonce).Scan(&action, &subject); err != nil ||
		action != domain.LadoPresenceRuleChange || subject != string(domain.LadoRulePermissionCeiling) {
		t.Fatalf("stored proof = (%q, %q, %v), want the rule change's", action, subject, err)
	}
	view, err := fx.svc.Effective(ctx, EffectiveInput{ProjectID: "demo"})
	if err != nil || view.Ceiling != bypass {
		t.Fatalf("effective ceiling = %q, %v, want bypass-permissions", view.Ceiling, err)
	}

	// Development presence is recorded as such.
	accept := domain.PermissionModeAcceptEdits
	if _, err := fx.svc.Update(ctx, domain.LadoRulePermissionCeiling, UpdateInput{BaseVersion: 2, CeilingMode: &accept, Presence: fx.presence("dev-nonce-AAAAAAAAAAAAAAAA", true, nil)}); err != nil {
		t.Fatal(err)
	}
	if v := fx.rule(t, domain.LadoRulePermissionCeiling).Version; v.Number != 3 || v.Actor != "human:dev-presence" {
		t.Fatalf("version = %+v, want version 3 by human:dev-presence", v)
	}
	if event := fx.lastEvent(t); event.Actor != "human:dev-presence" || event.Payload["dev"] != true || event.Payload["from"] != "bypass-permissions" {
		t.Fatalf("audit event = %+v, want a development change from bypass-permissions", event)
	}
}

func TestCeilingChangeRefusesReplayedProof(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	nonce := "ceiling-nonce-AAAAAAAAAAAAAAAA"
	bypass, accept := domain.PermissionModeBypassPermissions, domain.PermissionModeAcceptEdits
	if _, err := fx.svc.Update(ctx, domain.LadoRulePermissionCeiling, UpdateInput{BaseVersion: 1, CeilingMode: &bypass, Presence: fx.presence(nonce, false, nil)}); err != nil {
		t.Fatal(err)
	}

	before := fx.rows(t)
	_, err := fx.svc.Update(ctx, domain.LadoRulePermissionCeiling, UpdateInput{BaseVersion: 2, CeilingMode: &accept, Presence: fx.presence(nonce, false, nil)})
	wantAPIError(t, err, apierr.KindForbidden, "LADO_PRESENCE_REPLAYED")
	if after := fx.rows(t); after != before {
		t.Fatalf("rows after a replayed proof = %+v, want %+v", after, before)
	}
	if v := fx.rule(t, domain.LadoRulePermissionCeiling).Version; v.Number != 2 || string(v.Content.Config) != `{"mode":"bypass-permissions"}` {
		t.Fatalf("ceiling = %+v, want version 2 kept", v)
	}
}

// HARNESS §14: the protected paths change only with the desktop app's
// confirmation, as the ceiling does; a dry run shows the change without one.
// The worker's text and the validator follow the new globs.
func TestProtectedPathsChangeNeedsPresence(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	id := domain.LadoRuleProtectedPaths
	task := fx.approvedTask(t, "claude-code")
	seeded := fx.rule(t, id).Version
	globs := &domain.LadoProtectedPathsConfig{Globs: []string{".github/**", " infra/** ", "Makefile"}}
	const changed = `{"globs":[".github/**","infra/**","Makefile"]}`
	before := fx.rows(t)

	_, err := fx.svc.Update(ctx, id, UpdateInput{BaseVersion: 1, Paths: globs})
	wantAPIError(t, err, apierr.KindForbidden, "LADO_PRESENCE_REQUIRED")
	invalid := apierr.Forbidden("LADO_PRESENCE_INVALID", "The confirmation could not be verified.")
	_, err = fx.svc.Update(ctx, id, UpdateInput{
		BaseVersion: 1, Paths: globs,
		Presence: func(string, string) (domain.LadoPresenceProof, error) { return domain.LadoPresenceProof{}, invalid },
	})
	if !errors.Is(err, invalid) {
		t.Fatalf("a refused proof = %v, want the presence check's error", err)
	}

	// Globs a plan could not name are refused before presence, with the
	// index of the glob at fault.
	tooMany := make([]string, domain.LadoProtectedPathsMax+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("dir%d/**", i)
	}
	for _, c := range []struct {
		globs  []string
		index  int
		reason string
	}{
		{nil, 0, "required"},
		{[]string{"docs/**", "/etc/**"}, 1, "invalid"},
		{[]string{"docs/**", "src/../../outside"}, 1, "invalid"},
		{[]string{"docs/**", "   "}, 1, "invalid"},
		{[]string{`C:\repo\**`}, 0, "invalid"},
		{tooMany, domain.LadoProtectedPathsMax, "too_many"},
	} {
		_, err := fx.svc.Update(ctx, id, UpdateInput{BaseVersion: 1, Paths: &domain.LadoProtectedPathsConfig{Globs: c.globs}, Presence: fx.presence("never-used-AAAAAAAAAAAAAAAA", false, nil)})
		wantAPIError(t, err, apierr.KindInvalid, "LADO_PROTECTED_PATHS_INVALID")
		var apiErr *apierr.Error
		if errors.As(err, &apiErr); apiErr.Details["index"] != c.index || apiErr.Details["reason"] != c.reason {
			t.Fatalf("globs %q: details = %v, want index %d, reason %s", c.globs, apiErr.Details, c.index, c.reason)
		}
	}

	// Only this rule has paths, and its other content stays protected.
	bypass := domain.PermissionModeBypassPermissions
	for _, attempt := range []struct {
		name string
		id   domain.LadoRuleID
		in   UpdateInput
		kind apierr.Kind
		code string
	}{
		{"paths for the Korean rule", domain.LadoRuleKoreanCommits, UpdateInput{BaseVersion: 1, Paths: globs}, apierr.KindInvalid, "LADO_PROTECTED_PATHS_INVALID"},
		{"paths for the ceiling", domain.LadoRulePermissionCeiling, UpdateInput{BaseVersion: 1, Paths: globs}, apierr.KindInvalid, "LADO_PROTECTED_PATHS_INVALID"},
		{"paths for another gate", domain.LadoRuleTestsMustPass, UpdateInput{BaseVersion: 1, Paths: globs}, apierr.KindForbidden, "LADO_RULE_PROTECTED"},
		{"its instruction", id, UpdateInput{BaseVersion: 1, Instruction: ptr("Change anything.")}, apierr.KindForbidden, "LADO_RULE_PROTECTED"},
		{"paths and an archive", id, UpdateInput{BaseVersion: 1, Paths: globs, Archived: ptr(true)}, apierr.KindForbidden, "LADO_RULE_PROTECTED"},
		{"a ceiling mode", id, UpdateInput{BaseVersion: 1, CeilingMode: &bypass}, apierr.KindInvalid, "LADO_RULE_CEILING_INVALID"},
		{"a stale base", id, UpdateInput{BaseVersion: 2, Paths: globs}, apierr.KindConflict, "LADO_RULE_CHANGED"},
	} {
		attempt.in.Presence = fx.presence("never-used-AAAAAAAAAAAAAAAA", false, nil)
		_, err := fx.svc.Update(ctx, attempt.id, attempt.in)
		var apiErr *apierr.Error
		if !errors.As(err, &apiErr) || apiErr.Kind != attempt.kind || apiErr.Code != attempt.code {
			t.Fatalf("%s: error = %#v, want %s", attempt.name, err, attempt.code)
		}
	}
	if after := fx.rows(t); after != before {
		t.Fatalf("rows after refused changes = %+v, want %+v", after, before)
	}

	// A dry run shows the version and what it reaches, needs no presence and
	// keeps nothing.
	preview, err := fx.svc.Update(ctx, id, UpdateInput{BaseVersion: 1, Paths: globs, DryRun: true})
	if err != nil || preview.Applied || preview.Rule.Rule.Version.Number != 2 || string(preview.Rule.Rule.Version.Content.Config) != changed {
		t.Fatalf("dry run = (%+v, %v), want version 2 shown and not applied", preview, err)
	}
	if want := []ImpactTask{{ID: task.ID, ProjectID: "demo", Title: task.Issue.Title, IssueRef: task.IssueRef}}; !reflect.DeepEqual(preview.Impact.Tasks, want) {
		t.Fatalf("dry run impact = %+v, want the approved task", preview.Impact.Tasks)
	}
	if after := fx.rows(t); after != before {
		t.Fatalf("rows after a dry run = %+v, want %+v", after, before)
	}

	// With a proof the globs become version 2 by the human.
	nonce := "paths-nonce-AAAAAAAAAAAAAAAA"
	var asked []string
	got, err := fx.svc.Update(ctx, id, UpdateInput{BaseVersion: 1, Paths: globs, Reason: "infra is shared", Presence: fx.presence(nonce, false, &asked)})
	if err != nil || !got.Applied {
		t.Fatalf("Update = (%+v, %v), want applied", got, err)
	}
	if want := []string{"rule.protected_change paths.protected"}; !slices.Equal(asked, want) {
		t.Fatalf("presence asked for %v, want %v", asked, want)
	}
	v := got.Rule.Rule.Version
	if v.Number != 2 || v.Actor != "human" || string(v.Content.Config) != changed || v.Content.Name != seeded.Content.Name ||
		v.Content.Instruction != seeded.Content.Instruction || !slices.Equal(v.Content.Enforcement, seeded.Content.Enforcement) {
		t.Fatalf("version = %+v, want version 2 by human with only the globs changed", v)
	}
	event := fx.lastEvent(t)
	want := map[string]any{
		"from":    []any{".github/**", ".gitlab-ci.yml", ".gitlab/**", "**/CLAUDE.md", "**/AGENTS.md", ".claude/**", ".codex/**", ".mcp.json", ".ao/**"},
		"to":      []any{".github/**", "infra/**", "Makefile"},
		"version": float64(2), "proof": nonce, "dev": false, "reason": "infra is shared",
	}
	if event.Action != "rule.protected_changed" || event.Actor != "human" || event.Subject != string(id) || !reflect.DeepEqual(event.Payload, want) {
		t.Fatalf("audit event = %+v, want rule.protected_changed by human with %v", event, want)
	}
	var action, subject string
	if err := fx.raw.QueryRow(`SELECT action, subject_id FROM lado_presence_proofs WHERE nonce = ?`, nonce).Scan(&action, &subject); err != nil ||
		action != domain.LadoPresenceRuleChange || subject != string(id) {
		t.Fatalf("stored proof = (%q, %q, %v), want the rule change's", action, subject, err)
	}
	view, err := fx.svc.Effective(ctx, EffectiveInput{TaskID: task.ID})
	if err != nil {
		t.Fatal(err)
	}
	newGlobs := func(v SnapshotValidator) bool {
		return v.Kind == ValidatorProtectedPaths && string(v.Config) == changed
	}
	if !strings.Contains(view.Prompt, "Protected paths: `.github/**`, `infra/**`, `Makefile`") || !slices.ContainsFunc(view.Content.Validators, newGlobs) {
		t.Fatalf("effective = prompt %q, validators %+v; want the new globs", view.Prompt, view.Content.Validators)
	}
	if view.Approved == nil || view.Approved.Matches || !slices.Equal(view.Approved.Changed, []domain.LadoRuleID{id}) {
		t.Fatalf("approved = %+v, want the task's approval to need review for the protected paths", view.Approved)
	}

	// A proof is used once.
	before = fx.rows(t)
	_, err = fx.svc.Update(ctx, id, UpdateInput{BaseVersion: 2, Paths: &domain.LadoProtectedPathsConfig{Globs: []string{".github/**"}}, Presence: fx.presence(nonce, false, nil)})
	wantAPIError(t, err, apierr.KindForbidden, "LADO_PRESENCE_REPLAYED")
	if after := fx.rows(t); after != before {
		t.Fatalf("rows after a replayed proof = %+v, want %+v", after, before)
	}
	// The globs the rule has already change nothing and need no presence.
	same, err := fx.svc.Update(ctx, id, UpdateInput{BaseVersion: 2, Paths: globs})
	if err != nil || !same.Applied || same.Rule.Rule.Version.Number != 2 {
		t.Fatalf("the same globs = (%+v, %v), want nothing to change", same, err)
	}
	if after := fx.rows(t); after != before {
		t.Fatalf("rows after the same globs = %+v, want %+v", after, before)
	}

	// Development presence is recorded as such.
	if _, err := fx.svc.Update(ctx, id, UpdateInput{BaseVersion: 2, Paths: &domain.LadoProtectedPathsConfig{Globs: []string{".github/**"}}, Presence: fx.presence("dev-nonce-AAAAAAAAAAAAAAAA", true, nil)}); err != nil {
		t.Fatal(err)
	}
	if v := fx.rule(t, id).Version; v.Number != 3 || v.Actor != "human:dev-presence" || string(v.Content.Config) != `{"globs":[".github/**"]}` {
		t.Fatalf("version = %+v, want version 3 by human:dev-presence", v)
	}
	if event := fx.lastEvent(t); event.Actor != "human:dev-presence" || event.Payload["dev"] != true {
		t.Fatalf("audit event = %+v, want a development change", event)
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	task := fx.approvedTask(t, "claude-code")
	user := fx.userRule(t, false)
	bypass := domain.PermissionModeBypassPermissions
	before := fx.rows(t)

	created, err := fx.svc.Create(ctx, CreateInput{Name: "N", Instruction: "I", Scope: domain.LadoScopeTask, ScopeID: string(task.ID), DryRun: true})
	if err != nil || created.Applied || created.Rule.Rule.Version.Number != 1 || len(created.Rule.Rule.Overrides) != 1 {
		t.Fatalf("Create dry run = (%+v, %v), want the rule it would make", created, err)
	}
	updated, err := fx.svc.Update(ctx, user.ID, UpdateInput{BaseVersion: 1, Instruction: ptr("Changed."), DryRun: true})
	if err != nil || updated.Applied || updated.Rule.Rule.Version.Number != 2 {
		t.Fatalf("Update dry run = (%+v, %v), want the version it would add", updated, err)
	}
	archived, err := fx.svc.Update(ctx, user.ID, UpdateInput{BaseVersion: 1, Archived: ptr(true), DryRun: true})
	if err != nil || archived.Applied || archived.Rule.Rule.ArchivedAt.IsZero() {
		t.Fatalf("archive dry run = (%+v, %v), want the rule archived", archived, err)
	}
	bound, err := fx.svc.SetBinding(ctx, BindingInput{RuleID: domain.LadoRuleKoreanCommits, Scope: domain.LadoScopeGlobal, State: domain.LadoBindingOn, DryRun: true})
	if err != nil || bound.Applied || bound.Rule.Rule.Global != domain.LadoBindingOn {
		t.Fatalf("SetBinding dry run = (%+v, %v), want the binding it would set", bound, err)
	}
	ceiling, err := fx.svc.Update(ctx, domain.LadoRulePermissionCeiling, UpdateInput{BaseVersion: 1, CeilingMode: &bypass, DryRun: true})
	if err != nil || ceiling.Applied {
		t.Fatalf("ceiling dry run = (%+v, %v), want it shown without presence", ceiling, err)
	}
	if after := fx.rows(t); after != before {
		t.Fatalf("rows after dry runs = %+v, want %+v", after, before)
	}
	if got := fx.rule(t, user.ID); got.Version.Number != 1 || !got.ArchivedAt.IsZero() {
		t.Fatalf("user rule = %+v, want version 1, not archived", got)
	}
	if got := fx.rule(t, domain.LadoRuleKoreanCommits); got.Global != domain.LadoBindingOff {
		t.Fatalf("Korean rule = %+v, want it still off", got)
	}
	if rules, err := fx.svc.List(ctx, true); err != nil || len(rules) != 11 {
		t.Fatalf("List = %d rules, %v, want the 10 built-in and 1 user rule", len(rules), err)
	}
	// Asking for what is already so writes nothing either.
	same, err := fx.svc.SetBinding(ctx, BindingInput{RuleID: user.ID, Scope: domain.LadoScopeGlobal, State: domain.LadoBindingOff})
	if err != nil || !same.Applied || len(same.Impact.Tasks) != 0 {
		t.Fatalf("binding to the current state = (%+v, %v)", same, err)
	}
	if after := fx.rows(t); after != before {
		t.Fatalf("rows after a binding to the current state = %+v, want %+v", after, before)
	}
}

func TestSetBindingChecksScopeAndState(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	task := fx.task(t, "claude-code")
	korean := domain.LadoRuleKoreanCommits
	refused := []struct {
		name string
		in   BindingInput
		kind apierr.Kind
		code string
	}{
		{"force_on at Global", BindingInput{RuleID: korean, Scope: domain.LadoScopeGlobal, State: domain.LadoBindingForceOn}, apierr.KindInvalid, "LADO_BINDING_STATE_INVALID"},
		{"inherit at Global", BindingInput{RuleID: korean, Scope: domain.LadoScopeGlobal, State: domain.LadoBindingInherit}, apierr.KindInvalid, "LADO_BINDING_STATE_INVALID"},
		{"on for a project", BindingInput{RuleID: korean, Scope: domain.LadoScopeProject, ScopeID: "demo", State: domain.LadoBindingOn}, apierr.KindInvalid, "LADO_BINDING_STATE_INVALID"},
		{"Global with an id", BindingInput{RuleID: korean, Scope: domain.LadoScopeGlobal, ScopeID: "demo", State: domain.LadoBindingOn}, apierr.KindInvalid, "LADO_BINDING_SCOPE_INVALID"},
		{"a task without an id", BindingInput{RuleID: korean, Scope: domain.LadoScopeTask, State: domain.LadoBindingForceOn}, apierr.KindInvalid, "LADO_BINDING_SCOPE_INVALID"},
		{"an unknown task", BindingInput{RuleID: korean, Scope: domain.LadoScopeTask, ScopeID: "lado-task-missing", State: domain.LadoBindingForceOn}, apierr.KindNotFound, "LADO_SCOPE_NOT_FOUND"},
		{"an unknown rule", BindingInput{RuleID: "lado-rule-missing", Scope: domain.LadoScopeGlobal, State: domain.LadoBindingOn}, apierr.KindNotFound, "LADO_RULE_NOT_FOUND"},
	}
	before := fx.rows(t)
	for _, tc := range refused {
		_, err := fx.svc.SetBinding(ctx, tc.in)
		wantAPIError(t, err, tc.kind, tc.code)
	}
	if after := fx.rows(t); after != before {
		t.Fatalf("rows after refused bindings = %+v, want %+v", after, before)
	}

	// A cancelled task takes no new binding, but its old one can go.
	forced := BindingInput{RuleID: korean, Scope: domain.LadoScopeTask, ScopeID: string(task.ID), State: domain.LadoBindingForceOn}
	if _, err := fx.svc.SetBinding(ctx, forced); err != nil {
		t.Fatal(err)
	}
	if _, _, err := fx.store.CancelLadoTask(ctx, task.ID, fx.now); err != nil {
		t.Fatal(err)
	}
	forced.State = domain.LadoBindingForceOff
	_, err := fx.svc.SetBinding(ctx, forced)
	wantAPIError(t, err, apierr.KindConflict, "LADO_TASK_CANCELLED")
	forced.State = domain.LadoBindingInherit
	got, err := fx.svc.SetBinding(ctx, forced)
	if err != nil || !got.Applied || len(got.Rule.Rule.Overrides) != 0 || len(fx.rule(t, korean).Overrides) != 0 {
		t.Fatalf("inherit on a cancelled task = (%+v, %v), want the binding removed", got, err)
	}
	if event := fx.lastEvent(t); event.Payload["from"] != "force_on" || event.Payload["to"] != "inherit" {
		t.Fatalf("audit event = %+v, want force_on to inherit", event)
	}
}

// HARNESS 15.4: turning a rule off and archiving it keeps its versions and
// every approval's snapshot as they were.
func TestDisablingKeepsHistoryAndSnapshots(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	rule := fx.userRule(t, true)
	if _, err := fx.svc.Update(ctx, rule.ID, UpdateInput{BaseVersion: 1, Instruction: ptr("Second wording.")}); err != nil {
		t.Fatal(err)
	}
	task, rev := fx.plan(t, fx.task(t, "claude-code"), domain.PermissionModeAuto)
	task, approved := fx.approve(t, task, rev)
	var content SnapshotContent
	if err := json.Unmarshal(approved.Content, &content); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(content.Rules, func(r SnapshotRule) bool { return r.RuleID == rule.ID && r.Version == 2 }) {
		t.Fatalf("snapshot rules = %+v, want version 2 of %s", content.Rules, rule.ID)
	}

	project := BindingInput{RuleID: rule.ID, Scope: domain.LadoScopeProject, ScopeID: "demo", State: domain.LadoBindingForceOn}
	if _, err := fx.svc.SetBinding(ctx, project); err != nil {
		t.Fatal(err)
	}
	if effective, err := fx.svc.Effective(ctx, EffectiveInput{TaskID: task.ID}); err != nil || effective.Approved == nil || effective.Approved.Matches ||
		!slices.Equal(effective.Approved.Changed, []domain.LadoRuleID{rule.ID}) {
		t.Fatalf("on from the project now: approved = %+v, %v, want the rule changed", effective.Approved, err)
	}
	project.State = domain.LadoBindingInherit
	if _, err := fx.svc.SetBinding(ctx, project); err != nil {
		t.Fatal(err)
	}
	if effective, err := fx.svc.Effective(ctx, EffectiveInput{TaskID: task.ID}); err != nil || effective.Approved == nil || !effective.Approved.Matches ||
		effective.Task.State() != domain.LadoTaskQueued {
		t.Fatalf("back to the approved rules: approved = %+v, %v, want a match", effective.Approved, err)
	}
	if _, err := fx.svc.Update(ctx, rule.ID, UpdateInput{BaseVersion: 2, Instruction: ptr("Third wording.")}); err != nil {
		t.Fatal(err)
	}
	if effective, err := fx.svc.Effective(ctx, EffectiveInput{TaskID: task.ID}); err != nil || effective.Approved == nil ||
		!slices.Equal(effective.Approved.Changed, []domain.LadoRuleID{rule.ID}) || len(effective.Approved.Removed) != 0 {
		t.Fatalf("after a new version: approved = %+v, %v, want the rule changed", effective.Approved, err)
	}
	if _, err := fx.svc.SetBinding(ctx, BindingInput{RuleID: rule.ID, Scope: domain.LadoScopeGlobal, State: domain.LadoBindingOff}); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.svc.Update(ctx, rule.ID, UpdateInput{BaseVersion: 3, Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if event := fx.lastEvent(t); event.Action != "rule.archived" || event.Actor != "api" {
		t.Fatalf("audit event = %+v, want rule.archived by api", event)
	}

	view, versions, err := fx.svc.Rule(ctx, rule.ID)
	if err != nil || view.Rule.ArchivedAt.IsZero() || view.Rule.Global != domain.LadoBindingOff {
		t.Fatalf("rule = %+v, %v, want it off and archived", view.Rule, err)
	}
	if len(versions) != 3 || versions[0].Content.Instruction != "Run the tests before every commit." || versions[1].Content.Instruction != "Second wording." {
		t.Fatalf("versions = %+v, want every version kept", versions)
	}
	_, err = fx.svc.SetBinding(ctx, BindingInput{RuleID: rule.ID, Scope: domain.LadoScopeGlobal, State: domain.LadoBindingOn})
	wantAPIError(t, err, apierr.KindConflict, "LADO_RULE_ARCHIVED")
	if listed, err := fx.svc.List(ctx, false); err != nil || slices.ContainsFunc(listed, func(v RuleView) bool { return v.Rule.ID == rule.ID }) {
		t.Fatalf("List without archived = %+v, %v, want the rule left out", listed, err)
	}
	stored, ok, err := fx.store.LadoPolicySnapshot(ctx, task.Plan.Approval.ID)
	sum := sha256.Sum256(stored.Content)
	if err != nil || !ok || !bytes.Equal(stored.Content, approved.Content) || stored.SHA256 != approved.SHA256 || hex.EncodeToString(sum[:]) != approved.SHA256 {
		t.Fatalf("stored snapshot = %+v, %v, %v, want the approved bytes and hash", stored, ok, err)
	}
	effective, err := fx.svc.Effective(ctx, EffectiveInput{TaskID: task.ID})
	if err != nil {
		t.Fatal(err)
	}
	got := effective.Approved
	if got == nil || got.Matches || got.Snapshot.SHA256 != approved.SHA256 || got.RevisionNumber != rev.Number ||
		!slices.Equal(got.Removed, []domain.LadoRuleID{rule.ID}) || len(got.Added) != 0 || len(got.Changed) != 0 {
		t.Fatalf("approved = %+v, want the old snapshot with the rule removed since", got)
	}
	if state := effective.Task.State(); state != domain.LadoTaskReviewRequired {
		t.Fatalf("task state = %s, want review_required", state)
	}

	unarchived, err := fx.svc.Update(ctx, rule.ID, UpdateInput{BaseVersion: 3, Archived: ptr(false)})
	if err != nil || !unarchived.Rule.Rule.ArchivedAt.IsZero() || unarchived.Rule.Rule.Version.Number != 3 {
		t.Fatalf("unarchive = (%+v, %v), want the rule back at version 3", unarchived, err)
	}
	if event := fx.lastEvent(t); event.Action != "rule.unarchived" || event.Actor != "api" {
		t.Fatalf("audit event = %+v, want rule.unarchived by api", event)
	}
}

func TestDeleteRule(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	unused := fx.userRule(t, false)
	if err := fx.svc.Delete(ctx, unused.ID); err != nil {
		t.Fatalf("deleting an unused rule = %v", err)
	}
	_, _, err := fx.svc.Rule(ctx, unused.ID)
	wantAPIError(t, err, apierr.KindNotFound, "LADO_RULE_NOT_FOUND")
	if event := fx.lastEvent(t); event.Action != "rule.deleted" || event.Actor != "api" || event.Subject != string(unused.ID) {
		t.Fatalf("audit event = %+v, want rule.deleted by api", event)
	}

	used := fx.userRule(t, true)
	fx.approvedTask(t, "claude-code")
	before := fx.rows(t)
	err = fx.svc.Delete(ctx, used.ID)
	wantAPIError(t, err, apierr.KindConflict, "LADO_RULE_REFERENCED")
	err = fx.svc.Delete(ctx, domain.LadoRuleKoreanCommits)
	wantAPIError(t, err, apierr.KindForbidden, "LADO_RULE_BUILTIN")
	err = fx.svc.Delete(ctx, "lado-rule-missing")
	wantAPIError(t, err, apierr.KindNotFound, "LADO_RULE_NOT_FOUND")
	if after := fx.rows(t); after != before {
		t.Fatalf("rows after refused deletes = %+v, want %+v", after, before)
	}
	if got := fx.rule(t, used.ID); got.Version.Number != 1 {
		t.Fatalf("used rule = %+v, want it kept", got)
	}
}

func TestEnsureBuiltinsSeedsOnce(t *testing.T) {
	fx := newServiceFixture(t) // the first call
	ctx := context.Background()
	if _, err := fx.svc.SetBinding(ctx, BindingInput{RuleID: domain.LadoRuleKoreanCommits, Scope: domain.LadoScopeGlobal, State: domain.LadoBindingOn}); err != nil {
		t.Fatal(err)
	}
	if err := fx.svc.EnsureBuiltins(ctx); err != nil {
		t.Fatalf("second EnsureBuiltins: %v", err)
	}

	if rows := fx.rows(t); rows.rules != 10 || rows.versions != 10 || rows.bindings != 10 {
		t.Fatalf("rows = %+v, want 10 rules with one version and one binding each", rows)
	}
	var seeded []auditRow
	for _, event := range fx.events(t) {
		if event.Action == "rule.created" {
			seeded = append(seeded, event)
		}
	}
	if len(seeded) != 10 {
		t.Fatalf("rule.created events = %+v, want 10", seeded)
	}
	for _, event := range seeded {
		if event.Actor != "lado" || !reflect.DeepEqual(event.Payload, map[string]any{"version": float64(1), "builtin": true}) {
			t.Fatalf("seed event = %+v, want lado's with version 1, builtin", event)
		}
	}
	rules, err := fx.svc.List(ctx, true)
	if err != nil || len(rules) != 10 {
		t.Fatalf("List = %+v, %v, want 10 rules", rules, err)
	}
	global := map[domain.LadoRuleID]domain.LadoBindingState{
		domain.LadoRulePlanApproval:        domain.LadoBindingOn,
		domain.LadoRulePermissionCeiling:   domain.LadoBindingOn,
		domain.LadoRuleKoreanCommits:       domain.LadoBindingOn, // the developer's change stays
		domain.LadoRuleSetupPresence:       domain.LadoBindingOn,
		domain.LadoRuleIntegrationApproval: domain.LadoBindingOn,
		domain.LadoRuleNoDirectWrite:       domain.LadoBindingOn,
		domain.LadoRuleTestsMustPass:       domain.LadoBindingOn,
		domain.LadoRuleProtectedPaths:      domain.LadoBindingOn,
		domain.LadoRulePlanDesigner:        domain.LadoBindingOn,
		domain.LadoRulePlanCritic:          domain.LadoBindingOn,
	}
	for _, view := range rules {
		rule := view.Rule
		if want, ok := global[rule.ID]; !ok || rule.Global != want || !rule.Builtin || rule.Version.Number != 1 || rule.Version.Actor != "lado" ||
			!strings.HasPrefix(string(rule.Version.ID), "lado-rule-version-") || !rule.CreatedAt.Equal(serviceEpoch) {
			t.Fatalf("rule = %+v, want a built-in seeded once", rule)
		}
	}
}

// stepSevenKorean is the Korean commit rule as steps 5 to 7 seeded it, its
// built-in version 1: text for the worker only.
var stepSevenKorean = domain.LadoRuleContent{
	Name:        "Commit messages in Korean",
	Category:    "git",
	Instruction: "Write Git commit subjects and bodies primarily in Korean. Conventional Commit prefixes such as feat, fix, docs, refactor, test and chore may stay in English.",
	Enforcement: []domain.LadoEnforcement{domain.LadoEnforcementPrompt},
}

// seedStepSevenBuiltins seeds the built-in rules as the daemon of step 7 did:
// the Korean commit rule at its built-in version 1 and no gates of a pull
// request.
func (fx *serviceFixture) seedStepSevenBuiltins(t *testing.T) {
	t.Helper()
	var seeds []domain.LadoRuleSeed
	for _, rule := range Builtins() {
		switch rule.ID {
		case domain.LadoRulePlanApproval, domain.LadoRulePermissionCeiling, domain.LadoRuleSetupPresence:
		case domain.LadoRuleKoreanCommits:
			rule = builtin(domain.LadoRule{ID: rule.ID, Global: rule.Global}, stepSevenKorean)
		default:
			continue
		}
		rule.CreatedAt = fx.now
		rule.Version.ID = domain.LadoRuleVersionID("step7-" + string(rule.ID))
		rule.Version.CreatedAt = fx.now
		seeds = append(seeds, domain.LadoRuleSeed{Rule: rule, Event: domain.LadoAuditEvent{
			At: fx.now, Actor: "lado", Action: "rule.created", SubjectKind: "rule", SubjectID: string(rule.ID), Payload: json.RawMessage(builtinPayload),
		}})
	}
	if added, err := fx.store.EnsureLadoBuiltinRules(context.Background(), seeds); err != nil || len(added) != 4 {
		t.Fatalf("seed the step 7 built-ins = %v, %v", added, err)
	}
}

// upgradeEvents returns the audit log's rule.builtin_upgraded events.
func (fx *serviceFixture) upgradeEvents(t *testing.T) []auditRow {
	t.Helper()
	var upgrades []auditRow
	for _, event := range fx.events(t) {
		if event.Action == "rule.builtin_upgraded" {
			upgrades = append(upgrades, event)
		}
	}
	return upgrades
}

// HARNESS §5, §14: the Korean commit rule's built-in version 2 adds the commit
// message validator. A store that holds version 1 unchanged gets version 2 as
// its next version by lado, once; a rule the developer changed keeps its
// versions; a store without the rule seeds version 2's content directly.
func TestEnsureBuiltinsUpgradesAnUnchangedKoreanRule(t *testing.T) {
	ctx := context.Background()
	current := Builtins()[2].Version.Content
	if Builtins()[2].ID != domain.LadoRuleKoreanCommits || current.SHA256() == stepSevenKorean.SHA256() {
		t.Fatalf("the third built-in is %s with content %+v, want the Korean rule's version 2", Builtins()[2].ID, current)
	}
	versions := func(t *testing.T, fx *serviceFixture) []domain.LadoRuleVersion {
		t.Helper()
		got, err := fx.store.ListLadoRuleVersions(ctx, domain.LadoRuleKoreanCommits)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	t.Run("unchanged version 1 gets version 2", func(t *testing.T) {
		fx := newBareServiceFixture(t)
		fx.seedStepSevenBuiltins(t)
		// The developer turned the rule on; the binding stays.
		if _, err := fx.svc.SetBinding(ctx, BindingInput{RuleID: domain.LadoRuleKoreanCommits, Scope: domain.LadoScopeGlobal, State: domain.LadoBindingOn}); err != nil {
			t.Fatal(err)
		}
		fx.now = fx.now.Add(time.Hour)
		if err := fx.svc.EnsureBuiltins(ctx); err != nil {
			t.Fatalf("EnsureBuiltins: %v", err)
		}

		got := versions(t, fx)
		if len(got) != 2 || got[0].SHA256 != stepSevenKorean.SHA256() || got[0].Actor != "lado" {
			t.Fatalf("versions = %+v, want version 1 kept and one more", got)
		}
		if v := got[1]; v.Number != 2 || v.Actor != "lado" || v.SHA256 != current.SHA256() || !v.CreatedAt.Equal(fx.now) ||
			!slices.Equal(v.Content.Enforcement, []domain.LadoEnforcement{domain.LadoEnforcementPrompt, domain.LadoEnforcementValidator}) ||
			string(v.Content.Config) != `{"language":"ko","allowPrefixes":["feat","fix","docs","refactor","test","chore","style","perf","build","ci","revert"]}` ||
			v.Content.Instruction != stepSevenKorean.Instruction || v.Content.Name != stepSevenKorean.Name {
			t.Fatalf("version 2 = %+v, want the built-in's version 2 by lado", v)
		}
		if rule := fx.rule(t, domain.LadoRuleKoreanCommits); rule.Global != domain.LadoBindingOn || rule.Version.Number != 2 || !rule.CreatedAt.Equal(serviceEpoch) {
			t.Fatalf("rule = %+v, want version 2 active, still on and created at the first seed", rule)
		}
		upgrades := fx.upgradeEvents(t)
		want := map[string]any{"from": float64(1), "to": float64(2)}
		if len(upgrades) != 1 || upgrades[0].Actor != "lado" || upgrades[0].Subject != string(domain.LadoRuleKoreanCommits) || !reflect.DeepEqual(upgrades[0].Payload, want) {
			t.Fatalf("upgrade events = %+v, want one by lado for the Korean rule with %v", upgrades, want)
		}
		// The gates of a pull request are seeded on the same start.
		if rows := fx.rows(t); rows.rules != 10 || rows.versions != 11 {
			t.Fatalf("rows = %+v, want 10 rules and 11 versions", rows)
		}
		view, err := fx.svc.Effective(ctx, EffectiveInput{ProjectID: "demo"})
		if err != nil || !slices.ContainsFunc(view.Content.Validators, func(v SnapshotValidator) bool { return v.Kind == ValidatorCommitMessageLocale }) {
			t.Fatalf("validators = %+v, %v, want the commit message validator", view.Content.Validators, err)
		}

		// A second start writes nothing.
		before := fx.rows(t)
		fx.now = fx.now.Add(time.Hour)
		if err := fx.svc.EnsureBuiltins(ctx); err != nil {
			t.Fatalf("second EnsureBuiltins: %v", err)
		}
		if after := fx.rows(t); after != before {
			t.Fatalf("rows after a second start = %+v, want %+v", after, before)
		}
	})

	t.Run("a rule the developer changed keeps its versions", func(t *testing.T) {
		fx := newBareServiceFixture(t)
		fx.seedStepSevenBuiltins(t)
		edited, err := fx.svc.Update(ctx, domain.LadoRuleKoreanCommits, UpdateInput{BaseVersion: 1, Instruction: ptr("커밋 메시지는 한국어로 쓴다.")})
		if err != nil || !edited.Applied {
			t.Fatalf("Update = (%+v, %v)", edited, err)
		}
		if err := fx.svc.EnsureBuiltins(ctx); err != nil {
			t.Fatalf("EnsureBuiltins: %v", err)
		}
		got := versions(t, fx)
		if len(got) != 2 || got[1].Actor != "api" || got[1].Content.Instruction != "커밋 메시지는 한국어로 쓴다." ||
			!slices.Equal(got[1].Content.Enforcement, []domain.LadoEnforcement{domain.LadoEnforcementPrompt}) || string(got[1].Content.Config) != `{}` {
			t.Fatalf("versions = %+v, want the developer's version 2 active, without the validator", got)
		}
		if upgrades := fx.upgradeEvents(t); len(upgrades) != 0 {
			t.Fatalf("upgrade events = %+v, want none", upgrades)
		}
		if rows := fx.rows(t); rows.rules != 10 {
			t.Fatalf("rows = %+v, want the gates seeded next to the kept rule", rows)
		}
	})

	t.Run("a missing rule is seeded at version 2's content", func(t *testing.T) {
		fx := newServiceFixture(t)
		got := versions(t, fx)
		if len(got) != 1 || got[0].Number != 1 || got[0].Actor != "lado" || got[0].SHA256 != current.SHA256() {
			t.Fatalf("versions = %+v, want one version by lado with the current content", got)
		}
		if upgrades := fx.upgradeEvents(t); len(upgrades) != 0 {
			t.Fatalf("upgrade events = %+v, want none", upgrades)
		}
		before := fx.rows(t)
		if err := fx.svc.EnsureBuiltins(ctx); err != nil {
			t.Fatalf("second EnsureBuiltins: %v", err)
		}
		if after := fx.rows(t); after != before {
			t.Fatalf("rows after a second start = %+v, want %+v", after, before)
		}
	})
}

// HARNESS 15.7: an agent that cannot take the rules' text blocks the task.
func TestEffectiveBlocksAnUnsupportedAgent(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	task := fx.task(t, "cursor")
	if _, err := fx.svc.SetBinding(ctx, BindingInput{RuleID: domain.LadoRuleKoreanCommits, Scope: domain.LadoScopeGlobal, State: domain.LadoBindingOn}); err != nil {
		t.Fatal(err)
	}

	view, err := fx.svc.Effective(ctx, EffectiveInput{TaskID: task.ID})
	if err != nil {
		t.Fatal(err)
	}
	// The protected gates of a pull request reach the worker as text too.
	unsupported := domain.LadoPolicyProblem{
		Code: ProblemCapabilityUnsupported, Severity: domain.LadoSeverityBlocking,
		Rules: []domain.LadoRuleID{
			domain.LadoRuleKoreanCommits, domain.LadoRuleNoDirectWrite, domain.LadoRuleIntegrationApproval,
			domain.LadoRuleProtectedPaths, domain.LadoRuleTestsMustPass,
		},
		Details: map[string]string{"agent": "cursor", "capability": string(CapabilityPrompt)},
	}
	if !view.Blocking() || !slices.ContainsFunc(view.Problems, func(p domain.LadoPolicyProblem) bool { return reflect.DeepEqual(p, unsupported) }) {
		t.Fatalf("problems = %+v, want the prompt rules blocking cursor", view.Problems)
	}
	inherited := domain.LadoStageResolved{Harness: "cursor", Source: domain.LadoStageFromExecutionStage}
	reviewer := domain.LadoStageResolved{Harness: domain.HarnessClaudeCode, Source: domain.LadoStageFromReviewer}
	if want := (AgentChoice{Harness: "cursor", Source: AgentFromTask, Stages: AgentStages{PartReview: inherited, Integration: inherited,
		BoundaryReview: reviewer, Resolve: inherited}}); view.Agent != want || view.Task == nil || view.Task.ID != task.ID || view.Approved != nil {
		t.Fatalf("view = %+v, want cursor from the task and no approval", view)
	}

	if _, _, err := fx.store.SetLadoTaskPreferences(ctx, task.ID, "claude-code", "", fx.now); err != nil {
		t.Fatal(err)
	}
	view, err = fx.svc.Effective(ctx, EffectiveInput{TaskID: task.ID})
	if err != nil || view.Blocking() {
		t.Fatalf("claude-code: problems = %+v, %v, want nothing blocking", view.Problems, err)
	}
	if !strings.Contains(view.Prompt, "### Commit messages in Korean") {
		t.Fatalf("prompt = %q, want the Korean rule", view.Prompt)
	}
}

// A plan that leaves permission_ceiling out runs its worker in the rules'
// ceiling (#171): bypass-permissions under a bypass ceiling, auto under the
// default auto one, with no problem that blocks the approval.
func TestSnapshotOfAPlanWithoutACeilingTakesTheRulesCeiling(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	read := func(task domain.LadoTask, rev domain.LadoPlanRevision) SnapshotContent {
		t.Helper()
		snapshot, err := fx.svc.Snapshot(ctx, task, rev)
		if err != nil || snapshot.Blocking {
			t.Fatalf("Snapshot = %+v, %v; want one that does not block", snapshot, err)
		}
		var content SnapshotContent
		if err := json.Unmarshal(snapshot.Content, &content); err != nil {
			t.Fatal(err)
		}
		return content
	}
	task, rev := fx.plan(t, fx.task(t, "claude-code"), "")
	if content := read(task, rev); content.Agent.PermissionMode != domain.PermissionModeAuto || content.PermissionCeiling != domain.PermissionModeAuto {
		t.Fatalf("under an auto ceiling: agent %+v, ceiling %q; want auto", content.Agent, content.PermissionCeiling)
	}

	bypass := domain.PermissionModeBypassPermissions
	if _, err := fx.svc.Update(ctx, domain.LadoRulePermissionCeiling, UpdateInput{
		BaseVersion: 1, CeilingMode: &bypass, Presence: fx.presence("ceiling-171-AAAAAAAAAAAAAAAA", false, nil),
	}); err != nil {
		t.Fatal(err)
	}
	task, rev = fx.plan(t, fx.task(t, "claude-code"), "")
	if content := read(task, rev); content.Agent.PermissionMode != bypass || content.PermissionCeiling != bypass {
		t.Fatalf("under a bypass ceiling: agent %+v, ceiling %q; want bypass-permissions", content.Agent, content.PermissionCeiling)
	}
	// A plan that names a lower mode keeps it.
	task, rev = fx.plan(t, fx.task(t, "claude-code"), domain.PermissionModeAcceptEdits)
	if content := read(task, rev); content.Agent.PermissionMode != domain.PermissionModeAcceptEdits {
		t.Fatalf("a plan asking for accept-edits runs in %q", content.Agent.PermissionMode)
	}
}

func TestSnapshotMatchesCurrentSHA(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	task, rev := fx.plan(t, fx.task(t, "claude-code"), domain.PermissionModeAcceptEdits)

	snapshot, err := fx.svc.Snapshot(ctx, task, rev)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(snapshot.Content)
	if !strings.HasPrefix(string(snapshot.ID), "lado-snapshot-") || hex.EncodeToString(sum[:]) != snapshot.SHA256 || snapshot.Blocking {
		t.Fatalf("snapshot = %+v, want a new id and the hash of its content, not blocking", snapshot)
	}
	wantRules := []domain.LadoPolicySnapshotRule{}
	for _, id := range []domain.LadoRuleID{
		domain.LadoRulePermissionCeiling, domain.LadoRuleNoDirectWrite, domain.LadoRuleIntegrationApproval, domain.LadoRuleProtectedPaths,
		domain.LadoRulePlanApproval, domain.LadoRuleSetupPresence, domain.LadoRuleTestsMustPass,
	} {
		wantRules = append(wantRules, domain.LadoPolicySnapshotRule{RuleID: id, VersionID: fx.rule(t, id).Version.ID})
	}
	if !reflect.DeepEqual(snapshot.Rules, wantRules) {
		t.Fatalf("snapshot rules = %+v, want the protected rules' versions %+v", snapshot.Rules, wantRules)
	}
	current, err := fx.svc.CurrentSHA256(ctx, task)
	if err != nil || current != snapshot.SHA256 {
		t.Fatalf("CurrentSHA256 = %s, %v, want the snapshot's %s", current, err, snapshot.SHA256)
	}
	again, err := fx.svc.Snapshot(ctx, task, rev)
	if err != nil || again.SHA256 != snapshot.SHA256 || !bytes.Equal(again.Content, snapshot.Content) || again.ID == snapshot.ID {
		t.Fatalf("second snapshot = %+v, %v, want the same content under a new id", again, err)
	}
	view, err := fx.svc.Effective(ctx, EffectiveInput{TaskID: task.ID})
	if err != nil || view.SHA256 != snapshot.SHA256 || view.Mode != domain.PermissionModeAcceptEdits {
		t.Fatalf("effective = %s at %s, %v, want the snapshot at the plan's accept-edits", view.SHA256, view.Mode, err)
	}

	// A binding of another task leaves it; one of this task changes it.
	other := fx.task(t, "claude-code")
	if _, err := fx.svc.SetBinding(ctx, BindingInput{RuleID: domain.LadoRuleKoreanCommits, Scope: domain.LadoScopeTask, ScopeID: string(other.ID), State: domain.LadoBindingForceOn}); err != nil {
		t.Fatal(err)
	}
	if current, err := fx.svc.CurrentSHA256(ctx, task); err != nil || current != snapshot.SHA256 {
		t.Fatalf("after another task's binding = %s, %v, want %s", current, err, snapshot.SHA256)
	}
	if _, err := fx.svc.SetBinding(ctx, BindingInput{RuleID: domain.LadoRuleKoreanCommits, Scope: domain.LadoScopeTask, ScopeID: string(task.ID), State: domain.LadoBindingForceOn}); err != nil {
		t.Fatal(err)
	}
	if event := fx.lastEvent(t); event.Action != "rule.binding_set" || event.Actor != "api" ||
		!reflect.DeepEqual(event.Payload, map[string]any{"scope": "task", "scopeId": string(task.ID), "from": "inherit", "to": "force_on"}) {
		t.Fatalf("audit event = %+v, want rule.binding_set from inherit to force_on", event)
	}
	if current, err := fx.svc.CurrentSHA256(ctx, task); err != nil || current == snapshot.SHA256 {
		t.Fatalf("after the task's binding = %s, %v, want another hash", current, err)
	}
}

// countingStore counts the rule reads of the service.
type countingStore struct {
	Store
	mu    sync.Mutex
	lists int
}

func (c *countingStore) ListLadoRules(ctx context.Context, includeArchived bool) ([]domain.LadoRule, error) {
	c.mu.Lock()
	c.lists++
	c.mu.Unlock()
	return c.Store.ListLadoRules(ctx, includeArchived)
}

// countingProjects counts the reads of each project.
type countingProjects struct {
	Projects
	mu    sync.Mutex
	reads map[string]int
}

func (c *countingProjects) GetProject(ctx context.Context, id string) (domain.ProjectRecord, bool, error) {
	c.mu.Lock()
	c.reads[id]++
	c.mu.Unlock()
	return c.Projects.GetProject(ctx, id)
}

func TestCurrentSHA256sMatchesOneByOne(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	bound := fx.approvedTask(t, "claude-code")
	if _, err := fx.svc.SetBinding(ctx, BindingInput{RuleID: domain.LadoRuleKoreanCommits, Scope: domain.LadoScopeTask, ScopeID: string(bound.ID), State: domain.LadoBindingForceOn}); err != nil {
		t.Fatal(err)
	}
	lower, _ := fx.plan(t, fx.task(t, "claude-code"), domain.PermissionModeAcceptEdits)
	unreadable, rev := fx.plan(t, fx.task(t, "claude-code"), domain.PermissionModeAuto)
	fx.blobs.mu.Lock()
	delete(fx.blobs.data, rev.SHA256)
	fx.blobs.mu.Unlock()
	tasks := []domain.LadoTask{
		fx.approvedTask(t, "claude-code"),
		fx.approvedTask(t, "codex"),
		bound,
		lower,
		fx.taskOf(t, "other", "claude-code"),
		fx.task(t, ""),
		unreadable,
		fx.taskOf(t, "ghost", "claude-code"),
	}

	got, err := fx.svc.CurrentSHA256s(ctx, tasks)
	if err != nil {
		t.Fatalf("CurrentSHA256s: %v", err)
	}
	// A task CurrentSHA256 cannot resolve, for its pinned plan or its
	// project, is left out.
	want := map[domain.LadoTaskID]string{}
	for _, task := range tasks {
		if sum, err := fx.svc.CurrentSHA256(ctx, task); err == nil {
			want[task.ID] = sum
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("CurrentSHA256s = %v, want the hashes one by one %v", got, want)
	}
	distinct := map[string]bool{}
	for _, sum := range want {
		distinct[sum] = true
	}
	if len(want) != len(tasks)-2 || len(distinct) != len(want) {
		t.Fatalf("one by one: %d hashes, %d distinct, want %d different ones", len(want), len(distinct), len(tasks)-2)
	}
}

func TestCurrentSHA256sReadsRulesOnce(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	tasks := []domain.LadoTask{fx.approvedTask(t, "claude-code"), fx.approvedTask(t, "codex"), fx.approvedTask(t, "claude-code")}
	store := &countingStore{Store: fx.store}
	projects := &countingProjects{Projects: fx.store, reads: map[string]int{}}
	fx.svc.deps.Store, fx.svc.deps.Projects = store, projects

	sums, err := fx.svc.CurrentSHA256s(ctx, tasks)
	if err != nil || len(sums) != len(tasks) {
		t.Fatalf("CurrentSHA256s = (%v, %v), want a hash for each task", sums, err)
	}
	if store.lists != 1 || !reflect.DeepEqual(projects.reads, map[string]int{"demo": 1}) {
		t.Fatalf("three tasks of demo read the rules %d times and the projects %v, want once each", store.lists, projects.reads)
	}
}

// A cancelled request reads no pinned plan, and the ceiling it did not read
// is not kept for the requests after it.
func TestPlanCeilingReadsNoBlobOnceCancelled(t *testing.T) {
	fx := newServiceFixture(t)
	_, rev := fx.plan(t, fx.task(t, "claude-code"), domain.PermissionModeAcceptEdits)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()

	if got, err := fx.svc.planCeiling(cancelled, rev); !errors.Is(err, context.Canceled) {
		t.Fatalf("planCeiling with a cancelled context = (%q, %v), want context.Canceled", got, err)
	}
	if got, err := fx.svc.planCeiling(context.Background(), rev); err != nil || got != domain.PermissionModeAcceptEdits {
		t.Fatalf("planCeiling after the cancelled read = (%q, %v), want accept-edits", got, err)
	}
}

func TestImpactListsApprovedTasks(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	approved := fx.approvedTask(t, "claude-code")
	// A task whose approval already needs review: its model changed.
	stale := fx.approvedTask(t, "claude-code")
	if _, _, err := fx.store.SetLadoTaskPreferences(ctx, stale.ID, "claude-code", "opus", fx.now); err != nil {
		t.Fatal(err)
	}
	planned, _ := fx.plan(t, fx.task(t, "claude-code"), domain.PermissionModeAuto)
	want := []ImpactTask{{ID: approved.ID, ProjectID: "demo", Title: "Task 1", IssueRef: approved.IssueRef}}
	bind := func(t *testing.T, scope domain.LadoRuleScope, scopeID string, state domain.LadoBindingState, dryRun bool) Impact {
		t.Helper()
		got, err := fx.svc.SetBinding(ctx, BindingInput{RuleID: domain.LadoRuleKoreanCommits, Scope: scope, ScopeID: scopeID, State: state, DryRun: dryRun})
		if err != nil || got.Applied == dryRun {
			t.Fatalf("SetBinding(%s %s %s, dry run %v) = (%+v, %v)", scope, scopeID, state, dryRun, got, err)
		}
		return got.Impact
	}

	if got := bind(t, domain.LadoScopeTask, string(approved.ID), domain.LadoBindingForceOn, true); !reflect.DeepEqual(got.Tasks, want) || len(got.Projects) != 0 {
		t.Fatalf("binding the approved task: impact = %+v, want only the task", got)
	}
	untouched := []struct {
		name         string
		scope        domain.LadoRuleScope
		scopeID      string
		wantProjects []ImpactProject
	}{
		{"another project", domain.LadoScopeProject, "other", []ImpactProject{{ID: "other", Name: "Other"}}},
		{"a task without approval", domain.LadoScopeTask, string(planned.ID), []ImpactProject{}},
		{"a task that needs review already", domain.LadoScopeTask, string(stale.ID), []ImpactProject{}},
	}
	for _, tc := range untouched {
		if got := bind(t, tc.scope, tc.scopeID, domain.LadoBindingForceOn, true); len(got.Tasks) != 0 || !reflect.DeepEqual(got.Projects, tc.wantProjects) {
			t.Fatalf("%s: impact = %+v, want no task and projects %+v", tc.name, got, tc.wantProjects)
		}
	}
	everywhere := []ImpactProject{{ID: "demo", Name: "Demo"}, {ID: "other", Name: "Other"}}
	if got := bind(t, domain.LadoScopeGlobal, "", domain.LadoBindingOn, true); !reflect.DeepEqual(got.Tasks, want) || !reflect.DeepEqual(got.Projects, everywhere) {
		t.Fatalf("Global on: impact = %+v, want the approved task and both projects", got)
	}

	// Applying the change reports the same impact, computed before writing.
	if got := bind(t, domain.LadoScopeTask, string(approved.ID), domain.LadoBindingForceOn, false); !reflect.DeepEqual(got.Tasks, want) {
		t.Fatalf("applied binding: impact = %+v, want the approved task", got)
	}
	view, err := fx.svc.Effective(ctx, EffectiveInput{TaskID: approved.ID})
	if err != nil || view.Approved == nil || view.Approved.Matches || !slices.Equal(view.Approved.Added, []domain.LadoRuleID{domain.LadoRuleKoreanCommits}) {
		t.Fatalf("approved = %+v, %v, want the Korean rule added since", view.Approved, err)
	}
	// Once it needs review, the next change no longer lists it.
	if got := bind(t, domain.LadoScopeGlobal, "", domain.LadoBindingOn, true); len(got.Tasks) != 0 {
		t.Fatalf("after the change: impact = %+v, want no task", got)
	}
	// An archived project is out of reach.
	if _, err := fx.store.ArchiveProject(ctx, "other", fx.now); err != nil {
		t.Fatal(err)
	}
	if got := bind(t, domain.LadoScopeGlobal, "", domain.LadoBindingOn, true); !reflect.DeepEqual(got.Projects, []ImpactProject{{ID: "demo", Name: "Demo"}}) {
		t.Fatalf("with other archived: impact = %+v, want demo only", got)
	}
	_, err = fx.svc.SetBinding(ctx, BindingInput{RuleID: domain.LadoRuleKoreanCommits, Scope: domain.LadoScopeProject, ScopeID: "other", State: domain.LadoBindingForceOn})
	wantAPIError(t, err, apierr.KindNotFound, "LADO_SCOPE_NOT_FOUND")
	_, err = fx.svc.Effective(ctx, EffectiveInput{ProjectID: "other"})
	wantAPIError(t, err, apierr.KindNotFound, "LADO_SCOPE_NOT_FOUND")
}

// A rule change reaches every task whose approval waits for its worker,
// whatever stopped it on the way, and no task whose approval's worker runs or
// ran: that execution keeps its snapshot.
func TestImpactCountsQueuedAndFailedTasks(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	// Leases and executions are judged against the wall clock.
	now := time.Now().UTC()
	tokens := 0
	// approveAndClaim approves a new task of demo and leases its entry, the
	// one open entry no lease holds.
	approveAndClaim := func(t *testing.T) (domain.LadoTask, string) {
		t.Helper()
		task, rev := fx.plan(t, fx.task(t, "claude-code"), domain.PermissionModeAuto)
		task, _ = fx.approve(t, task, rev)
		claimed, err := fx.store.ClaimLadoQueueEntries(ctx, now, now.Add(time.Hour), 1, nil, func() string {
			tokens++
			return fmt.Sprintf("token-%d", tokens)
		})
		if err != nil || len(claimed) != 1 || claimed[0].ID != queueEntryOf(rev) {
			t.Fatalf("ClaimLadoQueueEntries = %+v, %v; want %s", claimed, err, queueEntryOf(rev))
		}
		return task, claimed[0].LeaseToken
	}
	// run links a live session to the leased entry of task.
	run := func(t *testing.T, task domain.LadoTask, token string) domain.SessionID {
		t.Helper()
		session, err := fx.store.CreateSession(ctx, domain.SessionRecord{
			ProjectID: "demo", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		if err := fx.store.LinkLadoExecution(ctx, task.Queue.ID, token, domain.LadoExecution{SessionID: session.ID, StartedAt: now}); err != nil {
			t.Fatalf("LinkLadoExecution: %v", err)
		}
		return session.ID
	}
	mark := func(t *testing.T, what string, ok bool, err error) {
		t.Helper()
		if err != nil || !ok {
			t.Fatalf("%s = %v, %v", what, ok, err)
		}
	}

	dispatching, _ := approveAndClaim(t)
	failed, token := approveAndClaim(t)
	ok, err := fx.store.FailLadoQueueEntry(ctx, failed.Queue.ID, token, "spawn failed", now)
	mark(t, "FailLadoQueueEntry", ok, err)
	blocked, token := approveAndClaim(t)
	ok, err = fx.store.MarkLadoQueueEntryBlocked(ctx, blocked.Queue.ID, token, domain.LadoBlockedBaseRefMismatch)
	mark(t, "MarkLadoQueueEntryBlocked", ok, err)
	edited, token := approveAndClaim(t)
	ok, err = fx.store.MarkLadoQueueEntryReviewRequired(ctx, edited.Queue.ID, token, domain.LadoReviewIssueEdited)
	mark(t, "MarkLadoQueueEntryReviewRequired", ok, err)
	running, token := approveAndClaim(t)
	run(t, running, token)
	completed, token := approveAndClaim(t)
	if err := fx.store.WritePR(ctx, domain.PullRequest{
		URL: "https://github.com/acme/demo/pull/7", SessionID: run(t, completed, token), Number: 7, Merged: true, UpdatedAt: now,
	}, nil, nil); err != nil {
		t.Fatalf("WritePR: %v", err)
	}
	timedOut, token := approveAndClaim(t)
	stopped := run(t, timedOut, token)
	ok, err = fx.store.MarkLadoExecutionTimedOut(ctx, stopped, domain.LadoAuditEvent{
		At: now, Actor: "lado", Action: "execution.timed_out", SubjectKind: "execution", SubjectID: string(stopped),
	})
	mark(t, "MarkLadoExecutionTimedOut", ok, err)
	queued := fx.approvedTask(t, "claude-code")

	wantStates := map[domain.LadoTaskID]domain.LadoTaskState{
		dispatching.ID: domain.LadoTaskDispatching, failed.ID: domain.LadoTaskFailed, blocked.ID: domain.LadoTaskBlocked,
		edited.ID: domain.LadoTaskReviewRequired, running.ID: domain.LadoTaskRunning, completed.ID: domain.LadoTaskCompleted,
		timedOut.ID: domain.LadoTaskFailed, queued.ID: domain.LadoTaskQueued,
	}
	for id, want := range wantStates {
		if got := fx.reload(t, id); got.State() != want {
			t.Fatalf("%s state = %q (%s), want %q", id, got.State(), got.StateReason(), want)
		}
	}

	got, err := fx.svc.SetBinding(ctx, BindingInput{RuleID: domain.LadoRuleKoreanCommits, Scope: domain.LadoScopeGlobal, State: domain.LadoBindingOn, DryRun: true})
	if err != nil {
		t.Fatalf("SetBinding: %v", err)
	}
	var listed []domain.LadoTaskID
	for _, task := range got.Impact.Tasks {
		listed = append(listed, task.ID)
	}
	want := []domain.LadoTaskID{dispatching.ID, failed.ID, blocked.ID, edited.ID, queued.ID}
	if !slices.Equal(listed, want) {
		t.Fatalf("impact tasks = %v, want the tasks waiting for their worker %v", listed, want)
	}
}

func TestEffectiveNamesOneScope(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	task := fx.task(t, "claude-code")
	refused := []struct {
		in   EffectiveInput
		kind apierr.Kind
		code string
	}{
		{EffectiveInput{}, apierr.KindInvalid, "LADO_EFFECTIVE_SCOPE_INVALID"},
		{EffectiveInput{ProjectID: "other", TaskID: task.ID}, apierr.KindInvalid, "LADO_EFFECTIVE_SCOPE_INVALID"},
		{EffectiveInput{ProjectID: "missing"}, apierr.KindNotFound, "LADO_SCOPE_NOT_FOUND"},
		{EffectiveInput{TaskID: "lado-task-missing"}, apierr.KindNotFound, "LADO_SCOPE_NOT_FOUND"},
	}
	for _, tc := range refused {
		_, err := fx.svc.Effective(ctx, tc.in)
		wantAPIError(t, err, tc.kind, tc.code)
	}
	view, err := fx.svc.Effective(ctx, EffectiveInput{ProjectID: "demo", TaskID: task.ID})
	if err != nil || view.Content.TaskID != task.ID || view.Content.ProjectID != "demo" {
		t.Fatalf("Effective with the task's own project = %+v, %v", view.Content, err)
	}
}

// HARNESS §14: setup.change.requires_presence is a built-in protected rule,
// seeded at start and always on, that refuses what the other protected rules
// refuse. Its instruction reaches no worker.
func TestProtectedSetupPresenceRule(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	rule := fx.rule(t, domain.LadoRuleSetupPresence)
	content := rule.Version.Content
	if !rule.Builtin || !rule.Protected || rule.Global != domain.LadoBindingOn || len(rule.Overrides) != 0 || !rule.ArchivedAt.IsZero() {
		t.Fatalf("rule = %+v, want a built-in protected rule that is on at Global", rule)
	}
	if rule.Version.Number != 1 || rule.Version.Actor != "lado" || content.Name != "Local setup changes need the desktop app's confirmation" ||
		content.Category != "" || !slices.Equal(content.Enforcement, []domain.LadoEnforcement{domain.LadoEnforcementWorkflowGate}) ||
		content.Instruction == "" || content.Strength() != domain.LadoStrengthPrevents {
		t.Fatalf("version = %+v, want version 1 by lado: the name, no category, a workflow gate that prevents, an instruction", rule.Version)
	}
	var created []auditRow
	for _, event := range fx.events(t) {
		if event.Action == "rule.created" && event.Subject == string(domain.LadoRuleSetupPresence) {
			created = append(created, event)
		}
	}
	if len(created) != 1 || created[0].Actor != "lado" {
		t.Fatalf("rule.created events = %+v, want lado's one", created)
	}

	task := fx.task(t, "claude-code")
	before := fx.rows(t)
	bypass := domain.PermissionModeBypassPermissions
	for _, attempt := range []struct {
		name string
		run  func() error
		code string
	}{
		{"global off", func() error {
			_, err := fx.svc.SetBinding(ctx, BindingInput{RuleID: rule.ID, Scope: domain.LadoScopeGlobal, State: domain.LadoBindingOff})
			return err
		}, "LADO_RULE_PROTECTED"},
		{"project force_off", func() error {
			_, err := fx.svc.SetBinding(ctx, BindingInput{RuleID: rule.ID, Scope: domain.LadoScopeProject, ScopeID: "demo", State: domain.LadoBindingForceOff})
			return err
		}, "LADO_RULE_PROTECTED"},
		{"task force_off as a dry run", func() error {
			_, err := fx.svc.SetBinding(ctx, BindingInput{RuleID: rule.ID, Scope: domain.LadoScopeTask, ScopeID: string(task.ID), State: domain.LadoBindingForceOff, DryRun: true})
			return err
		}, "LADO_RULE_PROTECTED"},
		{"edit", func() error {
			_, err := fx.svc.Update(ctx, rule.ID, UpdateInput{BaseVersion: 1, Instruction: ptr("Nothing needs confirmation.")})
			return err
		}, "LADO_RULE_PROTECTED"},
		{"archive", func() error {
			_, err := fx.svc.Update(ctx, rule.ID, UpdateInput{BaseVersion: 1, Archived: ptr(true)})
			return err
		}, "LADO_RULE_PROTECTED"},
		{"a ceiling mode", func() error {
			_, err := fx.svc.Update(ctx, rule.ID, UpdateInput{BaseVersion: 1, CeilingMode: &bypass, Presence: fx.presence("setup-rule-AAAAAAAAAAAAAAAA", false, nil)})
			return err
		}, "LADO_RULE_PROTECTED"},
		{"delete", func() error { return fx.svc.Delete(ctx, rule.ID) }, "LADO_RULE_BUILTIN"},
	} {
		wantAPIError(t, attempt.run(), apierr.KindForbidden, attempt.code)
	}
	if after := fx.rows(t); after != before {
		t.Fatalf("rows after refused changes = %+v, want %+v", after, before)
	}
	view, err := fx.svc.Effective(ctx, EffectiveInput{TaskID: task.ID})
	if err != nil {
		t.Fatal(err)
	}
	if e := entry(t, view.Resolution, rule.ID); !e.On || e.Source != (Source{Scope: domain.LadoScopeGlobal, State: domain.LadoBindingOn}) {
		t.Fatalf("entry = %+v, want on from Global", e)
	}
	if !slices.Contains(view.Content.WorkflowGates, rule.ID) || strings.Contains(view.Prompt, content.Instruction) {
		t.Fatalf("gates %v, prompt %q: want the rule among the workflow gates and out of the worker's text", view.Content.WorkflowGates, view.Prompt)
	}
}

// The execution, integration and resolve stage settings join a task's
// snapshot, so changing them after an approval asks for a new one; the plan
// and critic settings, read at each plan worker's spawn, do not. With both
// scopes empty the agent runs as before, with no effort.
func TestStageSettingsJoinTheSnapshot(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	task := fx.approvedTask(t, "claude-code")
	approved := task.Plan.Snapshot.SHA256
	set := func(t *testing.T, scope domain.ProjectID, agents domain.LadoStageAgents) {
		t.Helper()
		event := domain.LadoAuditEvent{At: fx.now, Actor: "human", Action: "stage_agents.changed", SubjectKind: "stage_agents",
			SubjectID: string(scope), Payload: json.RawMessage(`{}`)}
		if err := fx.store.SetLadoStageAgents(ctx, scope, agents, event); err != nil {
			t.Fatalf("SetLadoStageAgents(%q): %v", scope, err)
		}
	}
	current := func(t *testing.T) string {
		t.Helper()
		sum, err := fx.svc.CurrentSHA256(ctx, task)
		if err != nil {
			t.Fatal(err)
		}
		sums, err := fx.svc.CurrentSHA256s(ctx, []domain.LadoTask{task})
		if err != nil || sums[task.ID] != sum {
			t.Fatalf("CurrentSHA256s = (%v, %v), want %s as CurrentSHA256 gives", sums, err, sum)
		}
		return sum
	}
	effective := func(t *testing.T) EffectiveView {
		t.Helper()
		view, err := fx.svc.Effective(ctx, EffectiveInput{TaskID: task.ID})
		if err != nil || view.Approved == nil {
			t.Fatalf("Effective = (%+v, %v), want the approval compared", view, err)
		}
		return view
	}
	claude := domain.HarnessClaudeCode
	stage := func(model, effort string, source domain.LadoStageSource) domain.LadoStageResolved {
		return domain.LadoStageResolved{Harness: claude, Model: model, Effort: effort, Source: source}
	}

	view := effective(t)
	inherited := stage("", "", domain.LadoStageFromExecutionStage)
	reviewer := stage("", "", domain.LadoStageFromReviewer)
	if want := (AgentChoice{Harness: claude, Source: AgentFromTask, Stages: AgentStages{PartReview: inherited, Integration: inherited,
		BoundaryReview: reviewer, Resolve: inherited}}); view.Agent != want {
		t.Fatalf("agent without settings = %+v, want %+v", view.Agent, want)
	}
	if want := (SnapshotAgent{Harness: claude, PermissionMode: domain.PermissionModeAuto}); view.Approved.Content.Agent != want ||
		view.Approved.Content.Compiler != Compiler || !view.Approved.Matches || view.Approved.AgentChanged {
		t.Fatalf("approved without settings = %+v, want agent %+v under %s, matching", view.Approved, want, Compiler)
	}

	// Plan and critic settings stay out of the snapshot.
	set(t, "demo", domain.LadoStageAgents{
		domain.LadoStagePlan:   {Harness: claude, Model: "fable", Effort: "high"},
		domain.LadoStageCritic: {Harness: claude, Model: "haiku"},
	})
	set(t, domain.LadoStageGlobalScope, domain.LadoStageAgents{domain.LadoStagePlan: {Harness: claude, Model: "opus"}})
	if got := current(t); got != approved {
		t.Fatalf("plan and critic settings changed the hash to %s, want the approved %s", got, approved)
	}

	// A global execution setting reaches every stage after it.
	set(t, domain.LadoStageGlobalScope, domain.LadoStageAgents{domain.LadoStageExecution: {Harness: claude, Model: "opus", Effort: "high"}})
	globalSum := current(t)
	if globalSum == approved {
		t.Fatal("a global execution setting left the approved hash")
	}
	view = effective(t)
	opus := stage("opus", "high", domain.LadoStageFromExecutionStage)
	if want := (AgentChoice{Harness: claude, Model: "opus", Effort: "high", Source: AgentFromGlobal, Stages: AgentStages{PartReview: opus, Integration: opus,
		BoundaryReview: reviewer, Resolve: opus}}); view.Agent != want {
		t.Fatalf("agent with a global execution setting = %+v, want %+v", view.Agent, want)
	}
	if view.Approved.Matches || !view.Approved.AgentChanged || len(view.Approved.Changed) != 0 {
		t.Fatalf("approved = %+v, want the agent changed and no rule", view.Approved)
	}
	if want := (SnapshotStages{Integration: SnapshotStageAgent{Model: "opus", Effort: "high"}, Resolve: SnapshotStageAgent{Model: "opus", Effort: "high"},
		PartReview: SnapshotStageAgent{Model: "opus", Effort: "high"}}); view.Content.Stages != want {
		t.Fatalf("stages now = %+v, want %+v", view.Content.Stages, want)
	}

	// The project's settings come first; a setting of another harness is
	// skipped, and a stage's own setting brings only its own effort.
	set(t, "demo", domain.LadoStageAgents{
		domain.LadoStageExecution:   {Harness: claude, Model: "sonnet"},
		domain.LadoStageIntegration: {Harness: domain.HarnessCodex, Model: "gpt-5.1-codex"},
		domain.LadoStageResolve:     {Harness: claude, Model: "haiku"},
	})
	projectSum := current(t)
	if projectSum == globalSum || projectSum == approved {
		t.Fatal("a project execution setting left the hash")
	}
	view = effective(t)
	want := AgentChoice{Harness: claude, Model: "sonnet", Source: AgentFromProject, Stages: AgentStages{
		PartReview:     stage("sonnet", "", domain.LadoStageFromExecutionStage),
		Integration:    stage("sonnet", "", domain.LadoStageFromExecutionStage),
		BoundaryReview: reviewer,
		Resolve:        stage("haiku", "", domain.LadoStageFromProject),
	}}
	if view.Agent != want {
		t.Fatalf("agent with project settings = %+v, want %+v", view.Agent, want)
	}

	// The part and boundary reviews take their own settings; the boundary
	// review keeps the reviewer's harness in the snapshot.
	set(t, "demo", domain.LadoStageAgents{
		domain.LadoStagePartReview:     {Harness: claude, Model: "haiku"},
		domain.LadoStageBoundaryReview: {Harness: claude, Model: "fable", Effort: "max"},
	})
	reviewSum := current(t)
	if reviewSum == approved || reviewSum == projectSum {
		t.Fatal("part and boundary review settings left the hash")
	}
	view = effective(t)
	if view.Agent.Stages.PartReview != stage("haiku", "", domain.LadoStageFromProject) ||
		view.Agent.Stages.BoundaryReview != stage("fable", "max", domain.LadoStageFromProject) {
		t.Fatalf("review stages = %+v", view.Agent.Stages)
	}
	if !view.Approved.AgentChanged {
		t.Fatalf("approved = %+v, want the agent changed by the review stages", view.Approved)
	}
	if want := (SnapshotReviewStageAgent{Harness: claude, Model: "fable", Effort: "max"}); view.Content.BoundaryReviewAgent() != want ||
		view.Content.StageAgent(domain.LadoStagePartReview) != (SnapshotStageAgent{Model: "haiku"}) {
		t.Fatalf("snapshot stages now = %+v", view.Content.Stages)
	}
	set(t, "demo", domain.LadoStageAgents{domain.LadoStageBoundaryReview: {Harness: claude, Model: "fable", Effort: "max"}})
	if view = effective(t); !view.Approved.AgentChanged {
		t.Fatalf("approved = %+v, want the boundary review alone to change the agent", view.Approved)
	}
	set(t, "demo", domain.LadoStageAgents{
		domain.LadoStageExecution:   {Harness: claude, Model: "sonnet"},
		domain.LadoStageIntegration: {Harness: domain.HarnessCodex, Model: "gpt-5.1-codex"},
		domain.LadoStageResolve:     {Harness: claude, Model: "haiku"},
	})

	// The task's own model comes before any setting.
	if _, _, err := fx.store.SetLadoTaskPreferences(ctx, task.ID, "claude-code", "opus-task", fx.now); err != nil {
		t.Fatal(err)
	}
	task = fx.reload(t, task.ID)
	view = effective(t)
	if view.Agent.Model != "opus-task" || view.Agent.Effort != "" || view.Agent.Source != AgentFromTask ||
		view.Agent.Stages.Integration != stage("opus-task", "", domain.LadoStageFromExecutionStage) {
		t.Fatalf("agent with the task's model = %+v, want the task's model first", view.Agent)
	}
	if _, _, err := fx.store.SetLadoTaskPreferences(ctx, task.ID, "claude-code", "", fx.now); err != nil {
		t.Fatal(err)
	}
	task = fx.reload(t, task.ID)

	// Cleared settings give the approved snapshot again.
	set(t, "demo", domain.LadoStageAgents{})
	set(t, domain.LadoStageGlobalScope, domain.LadoStageAgents{})
	if got := current(t); got != approved {
		t.Fatalf("cleared settings give %s, want the approved %s", got, approved)
	}
	if view = effective(t); !view.Approved.Matches || view.Approved.AgentChanged {
		t.Fatalf("approved after clearing = %+v, want a match", view.Approved)
	}
}

// A rule proposal's approval names the rule it creates (issue #125). A retry
// after the rule was made returns it with no new event, before the scope is
// checked, so a project archived in between does not fail the retry.
func TestCreateWithRuleIDIsIdempotent(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	in := CreateInput{
		Name: "Test before commit", Category: "git", Instruction: "Run the tests before every commit.",
		Scope: domain.LadoScopeProject, ScopeID: "demo",
		RuleID: "lado-rule-from-p1", ProposalID: "p1",
	}
	got, err := fx.svc.Create(ctx, in)
	if err != nil || !got.Applied || got.Rule.Rule.ID != "lado-rule-from-p1" {
		t.Fatalf("Create = (%+v, %v), want the applied rule lado-rule-from-p1", got, err)
	}
	if event := fx.lastEvent(t); event.Action != "rule.created" || event.Subject != "lado-rule-from-p1" || event.Payload["proposal"] != "p1" {
		t.Fatalf("audit event = %+v, want rule.created naming proposal p1", event)
	}
	if id, err := fx.svc.LastProposalID(ctx, "lado-rule-from-p1"); err != nil || id != "p1" {
		t.Fatalf("LastProposalID = %q, %v; want p1", id, err)
	}

	if _, err := fx.store.ArchiveProject(ctx, "demo", fx.now); err != nil {
		t.Fatal(err)
	}
	// The scope is no longer valid for a new rule.
	_, err = fx.svc.Create(ctx, CreateInput{Name: "N", Instruction: "I", Scope: domain.LadoScopeProject, ScopeID: "demo"})
	wantAPIError(t, err, apierr.KindNotFound, "LADO_SCOPE_NOT_FOUND")

	before := fx.rows(t)
	for _, dryRun := range []bool{true, false} {
		in.DryRun = dryRun
		again, err := fx.svc.Create(ctx, in)
		if err != nil || again.Applied == dryRun || again.Rule.Rule.ID != "lado-rule-from-p1" ||
			len(again.Impact.Projects) != 0 || len(again.Impact.Tasks) != 0 {
			t.Fatalf("retry (dry run %v) = (%+v, %v), want the existing rule with no impact", dryRun, again, err)
		}
	}
	if after := fx.rows(t); after != before {
		t.Fatalf("rows after the retries = %+v, want %+v", after, before)
	}

	_, err = fx.svc.Create(ctx, CreateInput{Name: "N", Instruction: "I", Scope: domain.LadoScopeGlobal, RuleID: domain.LadoRuleKoreanCommits})
	wantAPIError(t, err, apierr.KindInvalid, "LADO_RULE_ID_INVALID")
}

// A change that comes from a rule proposal names it in the audit payload,
// and LastProposalID reads it back from the rule's latest event; a later
// change without one names none.
func TestUpdateRecordsProposalID(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	rule := fx.userRule(t, true)
	if id, err := fx.svc.LastProposalID(ctx, rule.ID); err != nil || id != "" {
		t.Fatalf("LastProposalID of a developer's rule = %q, %v; want none", id, err)
	}

	if _, err := fx.svc.Update(ctx, rule.ID, UpdateInput{BaseVersion: 1, Instruction: ptr("Second."), ProposalID: "p2"}); err != nil {
		t.Fatal(err)
	}
	if event := fx.lastEvent(t); event.Action != "rule.updated" || event.Payload["proposal"] != "p2" {
		t.Fatalf("audit event = %+v, want rule.updated naming proposal p2", event)
	}
	if _, err := fx.svc.Update(ctx, rule.ID, UpdateInput{BaseVersion: 2, Archived: ptr(true), Reason: "unused", ProposalID: "p3"}); err != nil {
		t.Fatal(err)
	}
	if event := fx.lastEvent(t); event.Action != "rule.archived" || event.Payload["proposal"] != "p3" || event.Payload["reason"] != "unused" {
		t.Fatalf("audit event = %+v, want rule.archived naming proposal p3", event)
	}
	if id, err := fx.svc.LastProposalID(ctx, rule.ID); err != nil || id != "p3" {
		t.Fatalf("LastProposalID = %q, %v; want p3", id, err)
	}

	if _, err := fx.svc.Update(ctx, rule.ID, UpdateInput{BaseVersion: 2, Archived: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if event := fx.lastEvent(t); event.Action != "rule.unarchived" {
		t.Fatalf("audit event = %+v, want rule.unarchived", event)
	} else if _, ok := event.Payload["proposal"]; ok {
		t.Fatalf("audit payload = %v, want no proposal", event.Payload)
	}
	if id, err := fx.svc.LastProposalID(ctx, rule.ID); err != nil || id != "" {
		t.Fatalf("LastProposalID after a developer's change = %q, %v; want none", id, err)
	}
}

// A lado-policy/4 approval compares with a lado-policy/5 snapshot by what
// the workers get: without part or boundary review settings the part
// reviewer runs the agent's pair and the boundary review AO's reviewer
// default, so the agent did not change; a boundary review setting changes it.
func TestAgentChangedAcrossLadoPolicy4(t *testing.T) {
	var v4 SnapshotContent
	if err := json.Unmarshal([]byte(`{"compiler":"lado-policy/4","agent":{"harness":"claude-code","model":"opus","effort":"high","permissionMode":"auto"},`+
		`"stages":{"integration":{"model":"opus","effort":"high"},"resolve":{"model":"opus","effort":"high"}}}`), &v4); err != nil {
		t.Fatal(err)
	}
	opus := SnapshotStageAgent{Model: "opus", Effort: "high"}
	v5 := SnapshotContent{Compiler: Compiler, Agent: v4.Agent,
		Stages: SnapshotStages{Integration: opus, Resolve: opus, PartReview: opus}}
	if agentChanged(v4, v5) {
		t.Error("a lado-policy/5 snapshot without review settings changed the agent of a lado-policy/4 one")
	}
	v5.Stages.PartReview = SnapshotStageAgent{Model: "haiku"}
	if !agentChanged(v4, v5) {
		t.Error("a part review model did not change the agent")
	}
	v5.Stages.PartReview = opus
	v5.Stages.BoundaryReview = SnapshotReviewStageAgent{Harness: domain.HarnessClaudeCode, Model: "fable"}
	if !agentChanged(v4, v5) {
		t.Error("a boundary review model did not change the agent")
	}
}
