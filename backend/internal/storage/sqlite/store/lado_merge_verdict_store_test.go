package store_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladomergeverdict"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
	sqlitestore "github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/store"
)

// countingConnector opens connections of the AO driver that count every
// statement they prepare: database/sql prepares each query on a connection
// that has no QueryerContext, so the count is the SQL round trips.
type countingConnector struct {
	dsn   string
	base  driver.Driver
	count *atomic.Int64
}

func (c countingConnector) Connect(context.Context) (driver.Conn, error) {
	conn, err := c.base.Open(c.dsn)
	if err != nil {
		return nil, err
	}
	return countingConn{Conn: conn, count: c.count}, nil
}

func (c countingConnector) Driver() driver.Driver { return c.base }

type countingConn struct {
	driver.Conn
	count *atomic.Int64
}

func (c countingConn) Prepare(query string) (driver.Stmt, error) {
	c.count.Add(1)
	return c.Conn.Prepare(query)
}

// openCountingVerdictStore opens a store with LADO mode on in project mer and
// returns it with a store over the same file whose reads are counted.
func openCountingVerdictStore(tb testing.TB) (*sqlite.Store, *sqlitestore.Store, *atomic.Int64) {
	tb.Helper()
	dir := tb.TempDir()
	s := sqlitetest.MustOpenAt(tb, dir)
	ctx := context.Background()
	if err := s.UpsertProject(ctx, domain.ProjectRecord{ID: "mer", Path: "/tmp/mer", RegisteredAt: ladoQueueAt}); err != nil {
		tb.Fatal(err)
	}
	if _, err := s.SetLadoMode(ctx, "mer", true, ladoQueueAt); err != nil {
		tb.Fatal(err)
	}
	dsn := "file:" + filepath.Join(dir, "ao.db") + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"
	probe, err := sql.Open("ao-sqlite", dsn)
	if err != nil {
		tb.Fatal(err)
	}
	base := probe.Driver()
	_ = probe.Close()
	count := &atomic.Int64{}
	writeDB, err := sql.Open("ao-sqlite", dsn)
	if err != nil {
		tb.Fatal(err)
	}
	readDB := sql.OpenDB(countingConnector{dsn: dsn, base: base, count: count})
	tb.Cleanup(func() { _ = readDB.Close(); _ = writeDB.Close() })
	return s, sqlitestore.NewStore(writeDB, readDB), count
}

// seedApprovedLadoSession links a LADO execution in project mer to a new
// session with open PR #number at a passing, approved head, which makes it
// integrating, and returns the session.
func seedApprovedLadoSession(tb testing.TB, s *sqlite.Store, number int) domain.SessionID {
	tb.Helper()
	ctx := context.Background()
	key := "verdict-" + strconv.Itoa(number)
	id := "lado-task-" + key
	task := importedLadoTask(id, domain.IssueID("github:acme/demo#"+strconv.Itoa(number)))
	task.ProjectID = "mer"
	if _, err := s.CreateLadoTask(ctx, task); err != nil {
		tb.Fatal(err)
	}
	if _, err := s.CreateLadoPlanRequest(ctx, domain.LadoPlanRequest{
		ID: domain.LadoPlanRequestID("req-" + key), TaskID: domain.LadoTaskID(id), SessionID: "mer-orchestrator-1",
		IssueSnapshotSHA256: ladoSHA('1'), SourceCommentID: "30", RequestedAt: ladoPlanAt,
	}); err != nil {
		tb.Fatal(err)
	}
	sum := sha256.Sum256([]byte(id))
	rev, _, err := s.PinLadoPlanRevision(ctx, ladoRevision("lado-plan-"+key, id, "req-"+key, 1, hex.EncodeToString(sum[:])))
	if err != nil {
		tb.Fatal(err)
	}
	approvalID := domain.LadoPlanApprovalID("lado-approval-" + key)
	if _, _, err := s.ApproveLadoPlan(ctx,
		domain.LadoPlanApproval{ID: approvalID, RevisionID: rev.ID, TaskID: rev.TaskID, SHA256: rev.SHA256, ApprovedAt: ladoQueueAt},
		ladoProof("nonce-"+string(approvalID), string(rev.ID)), ladoApprovalEvent(string(rev.ID)), ladoPolicySnapshot("lado-snapshot-"+key, `{}`, false),
		&domain.LadoQueueEntry{ID: ladoQueueEntryFor(approvalID)}); err != nil {
		tb.Fatal(err)
	}
	claimed, err := s.ClaimLadoQueueEntries(ctx, ladoVerifyAt, ladoVerifyAt.Add(2*time.Minute), 1, nil, ladoTokens("verdict-"+key))
	if err != nil || len(claimed) != 1 {
		tb.Fatalf("claim %s = %d entries, %v", key, len(claimed), err)
	}
	rec, err := s.CreateSession(ctx, sampleRecord("mer"))
	if err != nil {
		tb.Fatal(err)
	}
	if err := s.LinkLadoExecution(ctx, claimed[0].ID, claimed[0].LeaseToken, domain.LadoExecution{SessionID: rec.ID, StartedAt: ladoVerifyAt}); err != nil {
		tb.Fatal(err)
	}
	head := fmt.Sprintf("%040x", number)
	url := fmt.Sprintf("https://github.com/acme/demo/pull/%d", number)
	at := ladoVerifyAt.Add(time.Hour)
	if err := s.WriteSCMObservation(ctx, domain.PullRequest{
		URL: url, SessionID: rec.ID, Number: number, HeadSHA: head, TargetBranch: "main", Title: "Change", UpdatedAt: at,
	}, nil, nil, nil, nil, ports.ReviewWritePreserve); err != nil {
		tb.Fatal(err)
	}
	record := domain.LadoVerification{ExecutionSessionID: rec.ID, HeadSHA: head, PRURL: url, ComputedAt: at}
	for _, kind := range domain.LadoVerifyKinds() {
		outcome := domain.LadoVerifyPass
		if kind == domain.LadoVerifyEvidence {
			outcome = domain.LadoVerifyInfo
		}
		item, err := domain.NewLadoVerifyItem(kind, outcome, "", nil)
		if err != nil {
			tb.Fatal(err)
		}
		record.Items = append(record.Items, item)
	}
	if _, err := s.UpsertLadoVerification(ctx, record); err != nil {
		tb.Fatal(err)
	}
	recordSHA, err := record.SHA256()
	if err != nil {
		tb.Fatal(err)
	}
	approval := domain.LadoIntegrationApproval{
		ID: "lado-integration-" + key, ExecutionSessionID: rec.ID, PRURL: url, HeadSHA: head, TargetBranch: "main",
		VerificationSHA256: recordSHA, Actor: "human", ApprovedAt: at.Add(time.Minute), StatusState: domain.LadoIntegrationStatusPosted,
	}
	if err := s.ApproveLadoIntegrations(ctx, []domain.LadoIntegrationApproval{approval}, ladoIntegrationProof("nonce-"+approval.ID, approval), ladoIntegrationEvent(approval)); err != nil {
		tb.Fatal(err)
	}
	return rec.ID
}

// seedPlainPRSession is a session outside LADO with open PR #number.
func seedPlainPRSession(tb testing.TB, s *sqlite.Store, number int) domain.SessionID {
	tb.Helper()
	ctx := context.Background()
	rec, err := s.CreateSession(ctx, sampleRecord("mer"))
	if err != nil {
		tb.Fatal(err)
	}
	if err := s.WriteSCMObservation(ctx, domain.PullRequest{
		URL: fmt.Sprintf("https://github.com/acme/demo/pull/%d", number), SessionID: rec.ID, Number: number,
		HeadSHA: fmt.Sprintf("%040x", number), TargetBranch: "main", Title: "Change", UpdatedAt: ladoVerifyAt,
	}, nil, nil, nil, nil, ports.ReviewWritePreserve); err != nil {
		tb.Fatal(err)
	}
	return rec.ID
}

// noPendingSQL answers like the database change service with nothing left.
type noPendingSQL struct{}

func (noPendingSQL) PendingPreMerge(context.Context, domain.ProjectID, domain.LadoDBChangesDetails) ([]domain.LadoDBChangeFileRef, error) {
	return nil, nil
}

// #267: the verdict read costs the same round trips for 1 session as for 50,
// and none without a session to judge.
func TestLadoMergeVerdictReadsAreBatched(t *testing.T) {
	roundTrips := func(n int) int64 {
		t.Helper()
		s, counted, count := openCountingVerdictStore(t)
		ids := make([]domain.SessionID, 0, n)
		for i := 1; i <= n; i++ {
			ids = append(ids, seedApprovedLadoSession(t, s, i))
		}
		svc := ladomergeverdict.New(counted, noPendingSQL{})
		count.Store(0)
		verdicts, err := svc.Verdicts(context.Background(), ids)
		if err != nil {
			t.Fatalf("Verdicts of %d sessions: %v", n, err)
		}
		for _, id := range ids {
			if got := verdicts[id]; !got.Ready || got.State != domain.LadoTaskIntegrating {
				t.Fatalf("verdict of %s = %+v, want ready while integrating", id, got)
			}
		}
		return count.Load()
	}
	one, fifty := roundTrips(1), roundTrips(50)
	if one == 0 || one != fifty {
		t.Fatalf("round trips: %d for 1 session, %d for 50; want the same, more than 0", one, fifty)
	}

	_, counted, count := openCountingVerdictStore(t)
	count.Store(0)
	if _, err := ladomergeverdict.New(counted, noPendingSQL{}).Verdicts(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if got := count.Load(); got != 0 {
		t.Fatalf("round trips without sessions = %d, want 0", got)
	}
}

// BenchmarkLadoMergeVerdicts reads the verdicts of 200 sessions with open
// PRs, 50 of them LADO executions at approved heads.
func BenchmarkLadoMergeVerdicts(b *testing.B) {
	s, counted, count := openCountingVerdictStore(b)
	ids := make([]domain.SessionID, 0, 200)
	for i := 1; i <= 50; i++ {
		ids = append(ids, seedApprovedLadoSession(b, s, i))
	}
	for i := 51; i <= 200; i++ {
		ids = append(ids, seedPlainPRSession(b, s, i))
	}
	svc := ladomergeverdict.New(counted, noPendingSQL{})
	ctx := context.Background()
	count.Store(0)
	for b.Loop() {
		verdicts, err := svc.Verdicts(ctx, ids)
		if err != nil || len(verdicts) != 50 {
			b.Fatalf("Verdicts = %d, %v; want 50", len(verdicts), err)
		}
	}
	b.ReportMetric(float64(count.Load())/float64(b.N), "roundtrips/op")
}
