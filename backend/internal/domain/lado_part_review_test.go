package domain

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLadoPartReviewerClientRequestIDRoundTrip(t *testing.T) {
	id := LadoPartReviewID("lado-part-review-0f4c7b1e-8a2d-4e55-9c3b-2b1d6a7f9e01")
	s := LadoPartReviewerClientRequestID(id)
	if s != "lado:part-review/"+string(id) {
		t.Fatalf("client request id = %q", s)
	}
	got, ok := ParseLadoPartReviewerClientRequestID(s)
	if !ok || got != id {
		t.Fatalf("parse = %q, %v; want %q", got, ok, id)
	}
	if !IsLadoPartReviewerClientRequestID(s) {
		t.Fatal("IsLadoPartReviewerClientRequestID = false")
	}
	if !IsLadoReadOnlyClientRequestID(s) {
		t.Fatal("a part reviewer is a read-only LADO session")
	}
}

func TestParseLadoPartReviewerClientRequestIDRefusesOtherForms(t *testing.T) {
	for _, s := range []string{
		"",
		"lado:part-review/",
		"lado:part-review/a/b",
		"lado:part-review/-x",
		"lado:part-review/a b",
		"lado:part-review/" + strings.Repeat("a", 129),
		"lado:part-reviews/x",
		"lado:plan/req/critique/1",
		"lado:entry/1",
		"lado:garden/p/run/1",
		"part-review/x",
	} {
		if _, ok := ParseLadoPartReviewerClientRequestID(s); ok {
			t.Errorf("ParseLadoPartReviewerClientRequestID(%q) accepted it", s)
		}
	}
	// The other read-only sessions are not part reviewers.
	if IsLadoPartReviewerClientRequestID(LadoPlanWorkerClientRequestID("req", LadoPlanRoleCritic, 1)) {
		t.Error("a plan worker is no part reviewer")
	}
}

func TestParseLadoRunClientRequestIDSkipsPartReviewers(t *testing.T) {
	for _, s := range []string{
		LadoPartReviewerClientRequestID("lado-part-review-1"),
		// A numeric id would read as entry "part-review", attempt 7.
		"lado:part-review/7",
		// Under the prefix, valid or not, it is no execution.
		"lado:part-review/x/1",
	} {
		if r, ok := ParseLadoRunClientRequestID(s); ok {
			t.Errorf("ParseLadoRunClientRequestID(%q) = %+v, want none", s, r)
		}
	}
	// The executions' ids still read.
	if _, ok := ParseLadoRunClientRequestID(LadoRunClientRequestID(LadoRunRequest{Entry: "e1", Role: LadoRolePart, Part: "core", Attempt: 1})); !ok {
		t.Error("a part worker's id no longer reads")
	}
	if _, ok := ParseLadoRunClientRequestID(LadoClientRequestID("e1", 2)); !ok {
		t.Error("a single worker's id no longer reads")
	}
}

func TestLadoPartReviewerHashHasItsOwnLabel(t *testing.T) {
	id := LadoPartReviewerClientRequestID("lado-part-review-1")
	h := LadoPartReviewerHash(id)
	if len(h) != 64 {
		t.Fatalf("hash = %q, want 64 hex digits", h)
	}
	if h == LadoPlanWorkerHash(id) || h == LadoGardenerHash(id) {
		t.Fatal("a part reviewer's hash equals another read-only session's")
	}
	if h != LadoPartReviewerHash(id) {
		t.Fatal("the hash is not stable")
	}
}

func TestLadoPartReviewStateSettledAndApproved(t *testing.T) {
	settled := map[LadoPartReviewState]bool{
		LadoPartReviewApproved: true, LadoPartReviewHandedOff: true, LadoPartReviewFailed: true,
	}
	if len(LadoPartReviewStates) != 7 {
		t.Fatalf("states = %d, want 7", len(LadoPartReviewStates))
	}
	for _, s := range LadoPartReviewStates {
		if !s.Valid() {
			t.Errorf("%s is not valid", s)
		}
		if s.Settled() != settled[s] {
			t.Errorf("%s.Settled() = %v", s, s.Settled())
		}
		if s.Approved() != (s == LadoPartReviewApproved) {
			t.Errorf("%s.Approved() = %v", s, s.Approved())
		}
	}
	if LadoPartReviewState("done").Valid() {
		t.Error("an unknown state is valid")
	}
	if !LadoPartReviewVerdictApproved.Valid() || !LadoPartReviewVerdictChangesRequested.Valid() ||
		LadoPartReviewVerdict("handed_off").Valid() {
		t.Error("only approved and changes_requested are verdicts")
	}
}

func TestLadoReviewDetailsWithoutPartsKeepsItsJSON(t *testing.T) {
	d := LadoReviewDetails{Rounds: 1, RunID: "run-1", Verdict: "approved", Harness: "claude-code", Note: ""}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"rounds":1,"runId":"run-1","verdict":"approved","harness":"claude-code","note":""}`
	if string(raw) != want {
		t.Fatalf("details = %s\nwant      %s", raw, want)
	}
	item, err := NewLadoVerifyItem(LadoVerifyReview, LadoVerifyPass, "", d)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(item.Details), "parts") || strings.Contains(string(item.Details), "boundary") {
		t.Fatalf("item details = %s, want no parts or boundary key", item.Details)
	}

	d.Parts = []LadoPartReviewSummary{{Part: "core", Round: 2, State: string(LadoPartReviewHandedOff), Model: "m"}}
	d.Boundary = true
	raw, err = json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	const withParts = `{"rounds":1,"runId":"run-1","verdict":"approved","harness":"claude-code","note":"",` +
		`"parts":[{"part":"core","round":2,"state":"handed_off","model":"m"}],"boundary":true}`
	if string(raw) != withParts {
		t.Fatalf("details = %s\nwant      %s", raw, withParts)
	}
}
