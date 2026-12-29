package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

type fakeLadoMergeVerdicts struct {
	verdicts map[domain.SessionID]domain.LadoMergeVerdict
	err      error
	asked    [][]domain.SessionID
}

func (f *fakeLadoMergeVerdicts) Verdicts(_ context.Context, ids []domain.SessionID) (map[domain.SessionID]domain.LadoMergeVerdict, error) {
	f.asked = append(f.asked, ids)
	return f.verdicts, f.err
}

var ladoMergeAt = time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)

func mergeablePRFacts(id domain.SessionID, merged bool) []domain.PRFacts {
	return []domain.PRFacts{{
		URL:          "https://github.com/acme/api/pull/" + string(id),
		Number:       7,
		Merged:       merged,
		CI:           domain.CIPassing,
		Review:       domain.ReviewApproved,
		Mergeability: domain.MergeMergeable,
		SourceBranch: "orchestrator/" + string(id) + "/root",
		TargetBranch: "main",
		HeadSHA:      "head-" + string(id),
		UpdatedAt:    ladoMergeAt,
	}}
}

func ladoMergeFixture(verdicts *fakeLadoMergeVerdicts) (*Service, *fakeStore) {
	st := newFakeStore()
	add := func(id domain.SessionID, requestID string, merged, terminated bool) {
		st.sessions[id] = domain.SessionRecord{
			ID: id, ProjectID: "mer", Kind: domain.KindWorker, ClientRequestID: requestID,
			IsTerminated: terminated, CreatedAt: ladoMergeAt, UpdatedAt: ladoMergeAt,
		}
		st.prFacts[id] = mergeablePRFacts(id, merged)
	}
	add("mer-1", "lado:entry-1/1", false, false)
	add("mer-2", "", false, false)
	add("mer-3", "lado:entry-3/1", true, false)
	add("mer-4", "lado:entry-4/1", false, true)
	add("mer-5", "lado:entry-5/1", false, false)
	svc := NewWithDeps(Deps{Store: st})
	svc.clock = func() time.Time { return ladoMergeAt.Add(time.Minute) }
	if verdicts != nil {
		svc.SetLadoMergeVerdicts(verdicts)
	}
	return svc, st
}

func listedByID(t *testing.T, svc *Service) map[domain.SessionID]domain.Session {
	t.Helper()
	got, err := svc.List(context.Background(), ListFilter{ProjectID: "mer"})
	if err != nil {
		t.Fatal(err)
	}
	byID := map[domain.SessionID]domain.Session{}
	for _, sess := range got {
		byID[sess.ID] = sess
	}
	return byID
}

type sessionFace struct {
	status  domain.SessionStatus
	column  domain.KanbanColumn
	display domain.DisplayStatus
	scm     domain.SessionStatus
}

func faceOf(sess domain.Session) sessionFace {
	return sessionFace{status: sess.Status, column: sess.KanbanColumn, display: sess.DisplayStatus, scm: sess.SCMStatus}
}

// A LADO execution that is not ready lowers what the PR facts alone would show,
// and only that session (#267).
func TestListLowersMergeableLadoSessionsThatAreNotReady(t *testing.T) {
	plain, _ := ladoMergeFixture(nil)
	before := listedByID(t, plain)
	if got := faceOf(before["mer-1"]); got.status != domain.StatusMergeable || got.column != domain.KanbanReady || got.display != "Mergeable" {
		t.Fatalf("without verdicts mer-1 = %+v, want a mergeable card", got)
	}

	hold := domain.LadoMergeVerdict{State: domain.LadoTaskValidating, Reason: domain.LadoCodeBaseOverlap}
	verdicts := &fakeLadoMergeVerdicts{verdicts: map[domain.SessionID]domain.LadoMergeVerdict{
		"mer-1": hold,
		"mer-5": {Ready: true, State: domain.LadoTaskIntegrationPending},
	}}
	svc, _ := ladoMergeFixture(verdicts)
	after := listedByID(t, svc)

	held := after["mer-1"]
	if got, want := faceOf(held), (sessionFace{status: domain.StatusPROpen, column: domain.KanbanValidating, display: domain.DisplayMergeOnHold, scm: domain.StatusPROpen}); got != want {
		t.Fatalf("held mer-1 = %+v, want %+v", got, want)
	}
	if held.LadoMerge == nil || *held.LadoMerge != hold {
		t.Fatalf("held ladoMerge = %+v, want %+v", held.LadoMerge, hold)
	}
	ready := after["mer-5"]
	if faceOf(ready) != faceOf(before["mer-5"]) || ready.LadoMerge == nil || !ready.LadoMerge.Ready {
		t.Fatalf("ready mer-5 = %+v ladoMerge %+v, want unchanged %+v with a ready verdict", faceOf(ready), ready.LadoMerge, faceOf(before["mer-5"]))
	}
	for _, id := range []domain.SessionID{"mer-2", "mer-3", "mer-4"} {
		if faceOf(after[id]) != faceOf(before[id]) || after[id].LadoMerge != nil {
			t.Fatalf("%s = %+v ladoMerge %+v, want unchanged %+v without ladoMerge", id, faceOf(after[id]), after[id].LadoMerge, faceOf(before[id]))
		}
	}
	if len(verdicts.asked) != 1 || len(verdicts.asked[0]) != 3 {
		t.Fatalf("verdict reads = %v, want one read of the three live sessions with an open PR", verdicts.asked)
	}

	one, err := svc.Get(context.Background(), "mer-1")
	if err != nil {
		t.Fatal(err)
	}
	if faceOf(one) != faceOf(held) || one.LadoMerge == nil || *one.LadoMerge != hold {
		t.Fatalf("Get mer-1 = %+v ladoMerge %+v, want the listed card", faceOf(one), one.LadoMerge)
	}
}

// When the LADO state cannot be read, only LADO workers stop looking mergeable.
func TestListFailsClosedOnlyForLadoWorkersWhenVerdictsCannotBeRead(t *testing.T) {
	plain, _ := ladoMergeFixture(nil)
	before := listedByID(t, plain)
	svc, _ := ladoMergeFixture(&fakeLadoMergeVerdicts{err: errors.New("database is locked")})
	after := listedByID(t, svc)

	for _, id := range []domain.SessionID{"mer-1", "mer-5"} {
		sess := after[id]
		if sess.Status == domain.StatusMergeable || sess.KanbanColumn == domain.KanbanReady || sess.DisplayStatus == "Mergeable" {
			t.Fatalf("%s = %+v, want not mergeable", id, faceOf(sess))
		}
		if sess.LadoMerge == nil || sess.LadoMerge.Ready || sess.LadoMerge.Reason != domain.LadoMergeStateUnreadable {
			t.Fatalf("%s ladoMerge = %+v, want merge_state_unreadable", id, sess.LadoMerge)
		}
	}
	for _, id := range []domain.SessionID{"mer-2", "mer-3", "mer-4"} {
		if faceOf(after[id]) != faceOf(before[id]) || after[id].LadoMerge != nil {
			t.Fatalf("%s = %+v ladoMerge %+v, want unchanged %+v", id, faceOf(after[id]), after[id].LadoMerge, faceOf(before[id]))
		}
	}
}
