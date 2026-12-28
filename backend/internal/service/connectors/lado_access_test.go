package connectors

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// fakeRecorder keeps what was recorded and refuses a nonce used twice.
type fakeRecorder struct {
	used   map[string]bool
	events []domain.LadoAuditEvent
	fail   error
}

func (f *fakeRecorder) record(_ context.Context, proof *domain.LadoPresenceProof, event domain.LadoAuditEvent) error {
	if f.fail != nil {
		return f.fail
	}
	if f.used == nil {
		f.used = map[string]bool{}
	}
	if f.used[proof.Nonce] {
		return domain.ErrLadoPresenceReplayed
	}
	f.used[proof.Nonce] = true
	f.events = append(f.events, event)
	return nil
}

// signer is a presence check that remembers what it was asked for.
type signer struct {
	nonce   string
	action  string
	subject string
	refuse  error
}

func (s *signer) check(action, subject string) (domain.LadoPresenceProof, error) {
	s.action, s.subject = action, subject
	if s.refuse != nil {
		return domain.LadoPresenceProof{}, s.refuse
	}
	return domain.LadoPresenceProof{Nonce: s.nonce, Action: action, SubjectID: subject}, nil
}

func TestTheAccessOfAnOldConnectorIsEverySessionWithNoChannel(t *testing.T) {
	svc, _ := newProxiedService(t)
	created, err := svc.Create(t.Context(), Input{Name: "docs", Transport: TransportHTTP, URL: "https://docs.example.com/mcp"})
	if err != nil {
		t.Fatal(err)
	}
	access, err := svc.LadoAccess(t.Context(), created.Key)
	if err != nil {
		t.Fatal(err)
	}
	if access.Receivers != ReceiversAll || access.Slack || len(access.Channels) != 0 || access.ConnectorID != created.ID ||
		access.SHA256 != accessHash(ReceiversAll, nil) || len(access.SHA256) != 64 {
		t.Fatalf("access = %+v", access)
	}
	if _, err := svc.LadoAccess(t.Context(), "missing"); errorCode(err) != "CONNECTOR_NOT_FOUND" {
		t.Fatalf("missing = %v", err)
	}
}

func TestAnAccessChangeNeedsAProofAndIsRecordedBeforeItIsSaved(t *testing.T) {
	relay := newSlackRelay(t)
	svc, id := relay.svc, relay.connector.ID
	recorder := &fakeRecorder{}
	svc.SetLadoRecorder(recorder.record)
	before, err := svc.LadoAccess(t.Context(), id)
	if err != nil || !before.Slack || before.Identity == nil || before.Identity.TeamID != "T1" {
		t.Fatalf("before = %+v, %v", before, err)
	}
	wide := AccessInput{
		Receivers:  ReceiversOrchestrator,
		Channels:   map[string][]SlackChannel{"demo": {{ID: "C0ALLOWED", Name: "#partner"}, {ID: "G0PRIVATE"}}, "empty": {}},
		BaseSHA256: before.SHA256,
	}
	unchanged := func(label string) {
		t.Helper()
		now, err := svc.LadoAccess(t.Context(), id)
		if err != nil || now.SHA256 != before.SHA256 {
			t.Fatalf("%s changed the access: %+v, %v", label, now, err)
		}
	}

	if _, err := svc.SetLadoAccess(t.Context(), id, wide, nil); errorCode(err) != "LADO_PRESENCE_REQUIRED" {
		t.Fatalf("no proof = %v", err)
	}
	unchanged("no proof")
	refused := &signer{refuse: errors.New("bad proof")}
	if _, err := svc.SetLadoAccess(t.Context(), id, wide, refused.check); err == nil || err.Error() != "bad proof" {
		t.Fatalf("refused proof = %v", err)
	}
	unchanged("a refused proof")
	stale := wide
	stale.BaseSHA256 = strings.Repeat("0", 64)
	if _, err := svc.SetLadoAccess(t.Context(), id, stale, (&signer{nonce: "n0"}).check); errorCode(err) != "LADO_CONNECTOR_ACCESS_CHANGED" {
		t.Fatalf("stale base = %v", err)
	}
	unchanged("a stale base")
	recorder.fail = errors.New("disk full")
	if _, err := svc.SetLadoAccess(t.Context(), id, wide, (&signer{nonce: "n1"}).check); errorCode(err) != "LADO_CONNECTOR_SAVE_FAILED" {
		t.Fatalf("record failure = %v", err)
	}
	unchanged("a failed record")
	recorder.fail = nil

	sign := &signer{nonce: "n2"}
	after, err := svc.SetLadoAccess(t.Context(), id, wide, sign.check)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]SlackChannel{"demo": {{ID: "C0ALLOWED", Name: "partner"}, {ID: "G0PRIVATE"}}}
	if after.Receivers != ReceiversOrchestrator || len(after.Channels) != 1 || len(after.Channels["demo"]) != 2 ||
		after.Channels["demo"][0] != want["demo"][0] || after.Channels["demo"][1] != want["demo"][1] {
		t.Fatalf("after = %+v", after)
	}
	if sign.action != domain.LadoPresenceConnectorAccess || sign.subject != domain.LadoConnectorAccessSubject(id, after.SHA256) {
		t.Fatalf("signed %s %s", sign.action, sign.subject)
	}
	if len(recorder.events) != 1 || recorder.events[0].Action != AuditAccessChanged || recorder.events[0].SubjectID != id ||
		recorder.events[0].Actor != "human" || strings.Contains(string(recorder.events[0].Payload), "partner") {
		t.Fatalf("events = %+v", recorder.events)
	}
	if got, _ := svc.Get(t.Context(), id); got.Lado.Receivers != ReceiversOrchestrator {
		t.Fatalf("saved receivers %q", got.Lado.Receivers)
	}

	// The same proof again is refused, narrowing too, and nothing changes.
	narrow := AccessInput{Receivers: ReceiversOrchestrator, BaseSHA256: after.SHA256}
	if _, err := svc.SetLadoAccess(t.Context(), id, narrow, sign.check); errorCode(err) != "LADO_PRESENCE_REPLAYED" {
		t.Fatalf("reused proof = %v", err)
	}
	if now, _ := svc.LadoAccess(t.Context(), id); now.SHA256 != after.SHA256 {
		t.Fatalf("a reused proof changed the access to %+v", now)
	}
	if _, err := svc.SetLadoAccess(t.Context(), id, narrow, nil); errorCode(err) != "LADO_PRESENCE_REQUIRED" {
		t.Fatalf("narrowing with no proof = %v", err)
	}
	// Saving the setting it already has needs nothing.
	same := AccessInput{Receivers: after.Receivers, Channels: after.Channels, BaseSHA256: after.SHA256}
	if _, err := svc.SetLadoAccess(t.Context(), id, same, nil); err != nil {
		t.Fatalf("no change = %v", err)
	}
	cleared, err := svc.SetLadoAccess(t.Context(), id, narrow, (&signer{nonce: "n3"}).check)
	if err != nil || len(cleared.Channels) != 0 {
		t.Fatalf("cleared = %+v, %v", cleared, err)
	}
	if rec, _ := svc.snapshot(id); rec.Lado == nil || rec.Lado.Channels != nil || rec.Lado.Identity == nil {
		t.Fatalf("record = %+v", rec.Lado)
	}
}

func TestAnAccessChangeTakesOnlySlackChannelIDs(t *testing.T) {
	relay := newSlackRelay(t)
	svc, id := relay.svc, relay.connector.ID
	svc.SetLadoRecorder((&fakeRecorder{}).record)
	base, _ := svc.LadoAccess(t.Context(), id)
	long := strings.Repeat("x", maxSlackChannelNameLen+1)
	for name, channels := range map[string]map[string][]SlackChannel{
		"a DM":             {"demo": {{ID: "D0123"}}},
		"a name":           {"demo": {{ID: "#general"}}},
		"lower case":       {"demo": {{ID: "c0123"}}},
		"no ID":            {"demo": {{ID: ""}}},
		"twice":            {"demo": {{ID: "C0123"}, {ID: "C0123"}}},
		"a long name":      {"demo": {{ID: "C0123", Name: long}}},
		"a control name":   {"demo": {{ID: "C0123", Name: "a\u0007b"}}},
		"an empty project": {"": {{ID: "C0123"}}},
	} {
		in := AccessInput{Receivers: ReceiversOrchestrator, Channels: channels, BaseSHA256: base.SHA256}
		if _, err := svc.SetLadoAccess(t.Context(), id, in, (&signer{nonce: name}).check); errorCode(err) != "INVALID_CONNECTOR_CHANNELS" {
			t.Fatalf("%s = %v", name, err)
		}
	}
	if _, err := svc.SetLadoAccess(t.Context(), id, AccessInput{Receivers: "workers", BaseSHA256: base.SHA256}, (&signer{nonce: "r"}).check); errorCode(err) != "INVALID_CONNECTOR_RECEIVERS" {
		t.Fatalf("bad receivers = %v", err)
	}

	docs, err := svc.Create(t.Context(), Input{Name: "docs", Transport: TransportHTTP, URL: "https://docs.example.com/mcp"})
	if err != nil {
		t.Fatal(err)
	}
	docsBase, _ := svc.LadoAccess(t.Context(), docs.ID)
	in := AccessInput{Receivers: ReceiversAll, Channels: map[string][]SlackChannel{"demo": {{ID: "C0123"}}}, BaseSHA256: docsBase.SHA256}
	if _, err := svc.SetLadoAccess(t.Context(), docs.ID, in, (&signer{nonce: "d"}).check); errorCode(err) != "INVALID_CONNECTOR_CHANNELS" {
		t.Fatalf("channels off Slack = %v", err)
	}
	// Receivers apply to any connector, Notion's too.
	if got, err := svc.SetLadoAccess(t.Context(), docs.ID, AccessInput{Receivers: ReceiversOrchestrator, BaseSHA256: docsBase.SHA256}, (&signer{nonce: "e"}).check); err != nil || got.Receivers != ReceiversOrchestrator {
		t.Fatalf("receivers off Slack = %+v, %v", got, err)
	}
}

func TestAnAccessChangeWithNoRecorderIsRefused(t *testing.T) {
	relay := newSlackRelay(t)
	base, _ := relay.svc.LadoAccess(t.Context(), relay.connector.ID)
	in := AccessInput{Receivers: ReceiversOrchestrator, BaseSHA256: base.SHA256}
	if _, err := relay.svc.SetLadoAccess(t.Context(), relay.connector.ID, in, (&signer{nonce: "n"}).check); errorCode(err) != "LADO_CONNECTOR_SAVE_FAILED" {
		t.Fatalf("no recorder = %v", err)
	}
	if now, _ := relay.svc.LadoAccess(t.Context(), relay.connector.ID); now.SHA256 != base.SHA256 {
		t.Fatal("the access changed with no recorder")
	}
}

func TestAHumanApprovalSendsOnlyWithAFreshProofOverTheDraft(t *testing.T) {
	relay := newSlackRelay(t)
	svc := relay.svc
	recorder := &fakeRecorder{}
	svc.SetLadoRecorder(recorder.record)
	draft := makeDraft(t, relay, "Merged, thanks.")
	pending := func(label string) {
		t.Helper()
		svc.drafts.sends.Wait()
		now, err := svc.SlackDraft(draft.ID)
		if err != nil || now.State != DraftPending || len(relay.fake.toolCalls()) != 0 {
			t.Fatalf("%s: draft %+v, %d calls, %v", label, now, len(relay.fake.toolCalls()), err)
		}
	}

	if _, err := svc.ApproveSlackDraftAsHuman(t.Context(), draft.ID, draft.SHA256, nil); errorCode(err) != "LADO_PRESENCE_REQUIRED" {
		t.Fatalf("no proof = %v", err)
	}
	pending("no proof")
	if _, err := svc.ApproveSlackDraftAsHuman(t.Context(), draft.ID, draft.SHA256, (&signer{refuse: errors.New("bad proof")}).check); err == nil {
		t.Fatal("a refused proof was accepted")
	}
	pending("a refused proof")
	if _, err := svc.ApproveSlackDraftAsHuman(t.Context(), draft.ID, strings.Repeat("a", 64), (&signer{nonce: "x"}).check); errorCode(err) != "SLACK_DRAFT_CHANGED" {
		t.Fatalf("another sha256 = %v", err)
	}
	pending("another sha256")
	recorder.used = map[string]bool{"used": true}
	if _, err := svc.ApproveSlackDraftAsHuman(t.Context(), draft.ID, draft.SHA256, (&signer{nonce: "used"}).check); errorCode(err) != "LADO_PRESENCE_REPLAYED" {
		t.Fatalf("reused proof = %v", err)
	}
	pending("a reused proof")

	sign := &signer{nonce: "fresh"}
	if _, err := svc.ApproveSlackDraftAsHuman(t.Context(), draft.ID, draft.SHA256, sign.check); err != nil {
		t.Fatal(err)
	}
	svc.drafts.sends.Wait()
	if sign.action != domain.LadoPresenceSlackSend || sign.subject != draft.ID+":"+draft.SHA256 {
		t.Fatalf("signed %s %s", sign.action, sign.subject)
	}
	if now, _ := svc.SlackDraft(draft.ID); now.State != DraftSent || len(relay.fake.toolCalls()) != 1 {
		t.Fatalf("draft %+v after %d calls", now, len(relay.fake.toolCalls()))
	}
	if len(recorder.events) != 1 {
		t.Fatalf("events = %+v", recorder.events)
	}
	event := recorder.events[0]
	var payload map[string]any
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if event.Action != AuditDraftApproved || event.SubjectID != relay.connector.ID || strings.Contains(string(event.Payload), "Merged") ||
		payload["sha256"] != draft.SHA256 || payload["channel"] != "C0ALLOWED" || payload["chars"] != float64(len("Merged, thanks.")) {
		t.Fatalf("event = %+v %s", event, event.Payload)
	}
}
