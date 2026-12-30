package ladomergeverdict_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladodbchange"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladomergeverdict"
)

const (
	head    = "1111111111111111111111111111111111111111"
	project = domain.ProjectID("demo")
	session = domain.SessionID("demo-1")
	sqlFile = "db/migrations/001_add.sql"
)

type fakeStore struct {
	executions []domain.LadoProjectExecution
	records    []domain.LadoVerification
	headReads  int
}

func (f *fakeStore) LadoExecutionsForSessions(context.Context, []domain.SessionID) ([]domain.LadoProjectExecution, error) {
	return f.executions, nil
}

func (f *fakeStore) LadoVerificationsForHeads(context.Context, []domain.SessionID, []string) ([]domain.LadoVerification, error) {
	f.headReads++
	return f.records, nil
}

type dbStore struct {
	ladodbchange.Store
	enabled    bool
	applied    map[string]domain.LadoDBChangeApplication
	appliedErr error
	asked      int
}

func (d *dbStore) LadoDBChangeSetting(_ context.Context, p domain.ProjectID, repo string) (domain.LadoDBChangeSettings, bool, error) {
	return domain.LadoDBChangeSettings{ProjectID: p, Repo: repo, Enabled: d.enabled, Paths: []string{"db/migrations"}}, true, nil
}

func (d *dbStore) LadoDBChangeAppliedPaths(context.Context, domain.ProjectID, string, []string) (map[string]domain.LadoDBChangeApplication, error) {
	d.asked++
	return d.applied, d.appliedErr
}

func integrating(status domain.LadoIntegrationStatusState) domain.LadoProjectExecution {
	return domain.LadoProjectExecution{ProjectID: project, Execution: domain.LadoExecution{
		SessionID:    session,
		PR:           domain.LadoExecutionPR{URL: "https://github.com/acme/demo/pull/1", Number: 1, HeadSHA: head, TargetBranch: "main", Mergeability: domain.MergeMergeable},
		Verification: domain.LadoExecutionVerification{HeadSHA: head, Outcome: domain.LadoVerifyPass},
		Integration:  domain.LadoExecutionIntegration{HeadApproved: true, StatusState: status},
	}}
}

func record(t *testing.T, files ...domain.LadoDBChangeFileRef) domain.LadoVerification {
	t.Helper()
	details, err := json.Marshal(domain.LadoDBChangesDetails{Files: files})
	if err != nil {
		t.Fatal(err)
	}
	return domain.LadoVerification{ExecutionSessionID: session, HeadSHA: head, Items: []domain.LadoVerifyItem{
		{Kind: domain.LadoVerifyDBChanges, Outcome: domain.LadoVerifyPass, Details: details},
	}}
}

func preMerge() domain.LadoDBChangeFileRef {
	return domain.LadoDBChangeFileRef{Path: sqlFile, BlobSHA: head, Phase: domain.LadoDBChangePreMerge}
}

func verdictOf(t *testing.T, store *fakeStore, db *dbStore) domain.LadoMergeVerdict {
	t.Helper()
	svc := ladomergeverdict.New(store, ladodbchange.New(ladodbchange.Deps{Store: db}))
	verdicts, err := svc.Verdicts(context.Background(), []domain.SessionID{session})
	if err != nil {
		t.Fatalf("Verdicts: %v", err)
	}
	verdict, ok := verdicts[session]
	if !ok {
		t.Fatalf("no verdict for %s: %+v", session, verdicts)
	}
	return verdict
}

func TestVerdictsHoldsApprovedHeadWithPreMergeSQLLeft(t *testing.T) {
	ready := domain.LadoMergeVerdict{Ready: true, State: domain.LadoTaskIntegrating}
	for _, tc := range []struct {
		name   string
		record domain.LadoVerification
		db     dbStore
		want   domain.LadoMergeVerdict
	}{
		{"SQL left without a run row", record(t, preMerge()), dbStore{enabled: true},
			domain.LadoMergeVerdict{State: domain.LadoTaskIntegrating, Reason: domain.LadoMergeDBChangePending}},
		{"SQL applied", record(t, preMerge()), dbStore{enabled: true, applied: map[string]domain.LadoDBChangeApplication{sqlFile: {Path: sqlFile}}}, ready},
		{"settings off", record(t, preMerge()), dbStore{}, ready},
		{"after deploy SQL only", record(t, domain.LadoDBChangeFileRef{Path: sqlFile, BlobSHA: head, Phase: domain.LadoDBChangeAfterDeploy}), dbStore{enabled: true}, ready},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{executions: []domain.LadoProjectExecution{integrating(domain.LadoIntegrationStatusPosted)}, records: []domain.LadoVerification{tc.record}}
			if got := verdictOf(t, store, &tc.db); got != tc.want {
				t.Fatalf("verdict = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestVerdictsReadyWithoutSQLWhileStatusPending(t *testing.T) {
	store := &fakeStore{executions: []domain.LadoProjectExecution{integrating(domain.LadoIntegrationStatusPending)}}
	db := &dbStore{enabled: true}
	want := domain.LadoMergeVerdict{Ready: true, State: domain.LadoTaskIntegrating}
	if got := verdictOf(t, store, db); got != want {
		t.Fatalf("verdict = %+v, want %+v", got, want)
	}
	if db.asked != 0 {
		t.Fatalf("applied paths read %d times for a head without SQL", db.asked)
	}
}

func TestVerdictsAsksPendingPreMergeAndFailsClosed(t *testing.T) {
	store := &fakeStore{executions: []domain.LadoProjectExecution{integrating(domain.LadoIntegrationStatusPosted)}, records: []domain.LadoVerification{record(t, preMerge())}}
	db := &dbStore{enabled: true, appliedErr: errors.New("database is locked")}
	got := verdictOf(t, store, db)
	if db.asked != 1 {
		t.Fatalf("PendingPreMerge read the applied paths %d times, want 1", db.asked)
	}
	want := domain.LadoMergeVerdict{Ready: false, State: domain.LadoTaskValidating, Reason: domain.LadoMergeStateUnreadable}
	if got != want {
		t.Fatalf("verdict = %+v, want %+v", got, want)
	}
}

func TestVerdictsSkipsExecutionsWithoutOpenPR(t *testing.T) {
	merged := integrating(domain.LadoIntegrationStatusPosted)
	merged.Execution.PR.Merged = true
	store := &fakeStore{executions: []domain.LadoProjectExecution{merged}}
	verdicts, err := ladomergeverdict.New(store, nil).Verdicts(context.Background(), []domain.SessionID{session})
	if err != nil {
		t.Fatal(err)
	}
	if len(verdicts) != 0 || store.headReads != 0 {
		t.Fatalf("verdicts = %+v, head reads = %d; want none", verdicts, store.headReads)
	}
}
