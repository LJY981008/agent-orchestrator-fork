package ladosendpermit_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladosendpermit"
)

type fakeSessions map[domain.SessionID]domain.ProjectID

func (f fakeSessions) GetSession(_ context.Context, id domain.SessionID) (domain.SessionRecord, bool, error) {
	project, ok := f[id]
	return domain.SessionRecord{ID: id, ProjectID: project}, ok, nil
}

type fakeRecorder struct {
	mu     sync.Mutex
	events []domain.LadoAuditEvent
	proofs []domain.LadoPresenceProof
	fail   error
}

func (r *fakeRecorder) record(_ context.Context, proof *domain.LadoPresenceProof, event domain.LadoAuditEvent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if proof != nil && r.fail != nil {
		return r.fail
	}
	if proof != nil {
		r.proofs = append(r.proofs, *proof)
	}
	r.events = append(r.events, event)
	return nil
}

func (r *fakeRecorder) failWith(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fail = err
}

type fakeMessenger struct {
	mu   sync.Mutex
	sent []string
}

func (m *fakeMessenger) Send(_ context.Context, id domain.SessionID, message string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, string(id)+"|"+message)
	return nil
}

type fixture struct {
	svc       *ladosendpermit.Service
	recorder  *fakeRecorder
	messenger *fakeMessenger
}

func newFixture() *fixture {
	f := &fixture{recorder: &fakeRecorder{}, messenger: &fakeMessenger{}}
	f.svc = ladosendpermit.New(ladosendpermit.Deps{
		Sessions:  fakeSessions{"s1": "p1", "s2": "p1"},
		Record:    f.recorder.record,
		Messenger: f.messenger,
	})
	return f
}

func presence(t *testing.T) ladosendpermit.Presence {
	t.Helper()
	return func(action, subject string) (domain.LadoPresenceProof, error) {
		if action != domain.LadoPresenceSendPermit {
			t.Fatalf("presence action %q", action)
		}
		return domain.LadoPresenceProof{Nonce: "n-" + subject, Action: action, SubjectID: subject, ExpiresAt: time.Now().Add(time.Minute)}, nil
	}
}

func mail(to, content string) ladosendpermit.Item {
	return ladosendpermit.Item{Kind: ladosendpermit.KindMessage, Via: ladosendpermit.ViaBrowser, Place: "mail.example.com", Page: "Compose - Mail", To: to, ToKnown: true, Content: content}
}

func (f *fixture) check(t *testing.T, toolUseID string, items ...ladosendpermit.Item) ladosendpermit.Check {
	t.Helper()
	answer, err := f.svc.Check(context.Background(), "s1", toolUseID, items)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	return answer
}

func (f *fixture) approve(t *testing.T, id string) ladosendpermit.Permit {
	t.Helper()
	p, err := f.svc.Get(id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	out, err := f.svc.Approve(context.Background(), id, p.SHA256, presence(t))
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	return out
}

func errCode(err error) string {
	var apiErr *apierr.Error
	if errors.As(err, &apiErr) {
		return apiErr.Code
	}
	return ""
}

func TestApprovedPermitPassesOnceAndOnlyForTheSameRecipientAndContent(t *testing.T) {
	f := newFixture()
	first := f.check(t, "t1", mail("kim@example.com", "Hello"))
	if first.Decision != ladosendpermit.DecisionAsk || first.PermitID == "" {
		t.Fatalf("first check = %+v, want ask with a permit", first)
	}
	approved := f.approve(t, first.PermitID)
	if approved.Status != ladosendpermit.StatusApproved {
		t.Fatalf("status = %q", approved.Status)
	}

	for _, changed := range []ladosendpermit.Item{mail("kim@example.con", "Hello"), mail("kim@example.com", "Hello!")} {
		if got := f.check(t, "", changed); got.Decision != ladosendpermit.DecisionAsk || got.PermitID == first.PermitID {
			t.Fatalf("changed item %+v answered %+v, want ask on a new card", changed, got)
		}
	}
	if got := f.check(t, "t2", mail("kim@example.com", "  Hello \n")); got.Decision != ladosendpermit.DecisionAllow || got.PermitID != first.PermitID {
		t.Fatalf("approved item answered %+v, want allow", got)
	}
	if got := f.check(t, "t3", mail("kim@example.com", "Hello")); got.Decision != ladosendpermit.DecisionAsk {
		t.Fatalf("second send answered %+v, want ask", got)
	}
	if p, _ := f.svc.Get(first.PermitID); p.Status != ladosendpermit.StatusUsed || !p.Items[0].Used {
		t.Fatalf("permit after use = %+v", p)
	}
	if other, err := f.svc.Check(context.Background(), "s2", "", []ladosendpermit.Item{mail("kim@example.com", "Hello")}); err != nil || other.Decision != ladosendpermit.DecisionAsk {
		t.Fatalf("another session answered %+v, %v", other, err)
	}

	f.svc.Wait()
	if len(f.messenger.sent) != 1 || !strings.HasPrefix(f.messenger.sent[0], "s1|") || !strings.Contains(f.messenger.sent[0], "Do the same action again exactly as before, once") {
		t.Fatalf("wake messages = %q", f.messenger.sent)
	}
}

func TestSeveralItemsPassOnlyTogether(t *testing.T) {
	f := newFixture()
	a, b := mail("a@example.com", "A"), mail("b@example.com", "B")
	only := f.check(t, "", a)
	f.approve(t, only.PermitID)
	if got := f.check(t, "", a, b); got.Decision != ladosendpermit.DecisionAsk {
		t.Fatalf("half-allowed call answered %+v, want ask", got)
	}
	if p, _ := f.svc.Get(only.PermitID); p.Items[0].Used {
		t.Fatal("a call that did not pass used a permit")
	}
	if got := f.check(t, "", a); got.Decision != ladosendpermit.DecisionAllow {
		t.Fatalf("approved item answered %+v, want allow", got)
	}
}

func TestDeclaredPermitCoversEachListedSendOnce(t *testing.T) {
	f := newFixture()
	items := []ladosendpermit.Item{
		{Kind: ladosendpermit.KindMessage, Via: ladosendpermit.ViaBrowser, Place: "mail.example.com", To: "kim@example.com", Content: "Meeting at 3"},
		{Kind: ladosendpermit.KindMessage, Via: ladosendpermit.ViaBrowser, Place: "mail.example.com", To: "lee@example.com", Content: "Body: Meeting at 3"},
		{Kind: ladosendpermit.KindRefund, Via: ladosendpermit.ViaBrowser, Place: "shop.example.com", To: "Order 1234", Content: "Reason: damaged"},
	}
	declared, err := f.svc.Declare(context.Background(), "s1", items)
	if err != nil {
		t.Fatalf("Declare: %v", err)
	}
	again, err := f.svc.Declare(context.Background(), "s1", items)
	if err != nil || again.ID != declared.ID {
		t.Fatalf("same declaration made %q, %v; want %q", again.ID, err, declared.ID)
	}
	f.approve(t, declared.ID)

	const compose = "Compose - Mail https://mail.example.com/compose"
	observed := func(to, page, content string) ladosendpermit.Item {
		return ladosendpermit.Item{Kind: ladosendpermit.KindMessage, Via: ladosendpermit.ViaBrowser, Place: "Mail.Example.com", Page: page, To: to, ToKnown: to != "", Content: content}
	}
	const order = "Order 1234 - Shop https://shop.example.com/orders/1234"
	refund := func(content string) ladosendpermit.Item {
		return ladosendpermit.Item{Kind: ladosendpermit.KindRefund, Via: ladosendpermit.ViaBrowser, Place: "shop.example.com", Page: order, Content: content}
	}
	cases := []struct {
		name string
		item ladosendpermit.Item
		want string
	}{
		{"unlisted recipient", observed("park@example.com", compose, "Body: Meeting at 3"), ladosendpermit.DecisionAsk},
		{"recipient with a longer name", observed("joakim@example.com", compose, "Body: Meeting at 3"), ladosendpermit.DecisionAsk},
		{"recipient on another domain", observed("kim@example.com.evil.test", compose, "Body: Meeting at 3"), ladosendpermit.DecisionAsk},
		{"read recipient differs from the page", observed("park@example.com", "Reply to kim@example.com - Mail", "Body: Meeting at 3"), ladosendpermit.DecisionAsk},
		{"other content", observed("kim@example.com", compose, "Body: Meeting at 4"), ladosendpermit.DecisionAsk},
		{"unexplained input", observed("kim@example.com", compose, "Body: Meeting at 3\nNote: Also wire the money"), ladosendpermit.DecisionAsk},
		{"input inside the page title", observed("kim@example.com", compose, "Body: Meeting at 3\nSubject: Mail"), ladosendpermit.DecisionAsk},
		{"refund input inside the address", refund("Reason: damaged\nAmount: 12"), ladosendpermit.DecisionAsk},
		{"first listed", observed("Kim <kim@example.com>", compose, "To: Kim <kim@example.com>\nBody: Meeting   at 3\nPage: Compose - Mail"), ladosendpermit.DecisionAllow},
		{"first listed again", observed("kim@example.com", compose, "Body: Meeting at 3"), ladosendpermit.DecisionAsk},
		{"second listed, recipient on the page", observed("", "To lee@example.com - Mail https://mail.example.com/compose", "Body: Meeting at 3"), ladosendpermit.DecisionAllow},
		{"refund with its page and path", refund("Reason: damaged\nPage: Order 1234 - Shop\nPath: /orders/1234"), ladosendpermit.DecisionAllow},
	}
	for _, tc := range cases {
		if got := f.check(t, "", tc.item); got.Decision != tc.want {
			t.Fatalf("%s answered %+v, want %s", tc.name, got, tc.want)
		}
	}
	if p, _ := f.svc.Get(declared.ID); p.Status != ladosendpermit.StatusUsed {
		t.Fatalf("declared permit status = %q, want used", p.Status)
	}
	f.svc.Wait()
	if len(f.messenger.sent) != 1 || !strings.Contains(f.messenger.sent[0], "as you declared it, once") {
		t.Fatalf("wake messages = %q", f.messenger.sent)
	}
}

func TestDeclinedSendMakesNoNewCardUntilApprovedAgain(t *testing.T) {
	f := newFixture()
	item := mail("kim@example.com", "Hello")
	first := f.check(t, "", item)
	if got := f.check(t, "", item); got.PermitID != first.PermitID {
		t.Fatalf("same pending send made card %q, want %q", got.PermitID, first.PermitID)
	}
	p, _ := f.svc.Get(first.PermitID)
	if _, err := f.svc.Decline(context.Background(), p.ID, p.SHA256); err != nil {
		t.Fatalf("Decline: %v", err)
	}
	got := f.check(t, "", item)
	if got.Decision != ladosendpermit.DecisionDeclined || got.PermitID != first.PermitID {
		t.Fatalf("declined send answered %+v", got)
	}
	if n := len(f.svc.List("p1", "")); n != 1 {
		t.Fatalf("permits = %d, want the one declined card", n)
	}
	f.approve(t, first.PermitID)
	if got := f.check(t, "", item); got.Decision != ladosendpermit.DecisionAllow {
		t.Fatalf("approved again answered %+v, want allow", got)
	}
	f.svc.Wait()
	if len(f.messenger.sent) != 2 || !strings.Contains(f.messenger.sent[0], "Do not do it again") {
		t.Fatalf("wake messages = %q", f.messenger.sent)
	}
}

func TestSameToolUseGetsTheSameAnswer(t *testing.T) {
	f := newFixture()
	item := mail("kim@example.com", "Hello")
	ask := f.check(t, "t1", item)
	f.approve(t, ask.PermitID)
	if got := f.check(t, "t1", item); got != ask {
		t.Fatalf("repeated tool use answered %+v, want %+v", got, ask)
	}
	allow := f.check(t, "t2", item)
	if allow.Decision != ladosendpermit.DecisionAllow {
		t.Fatalf("t2 answered %+v", allow)
	}
	if got := f.check(t, "t2", item); got != allow {
		t.Fatalf("repeated allowed tool use answered %+v, want %+v", got, allow)
	}
}

func TestApproveRefusalsLeaveThePermitAsItWas(t *testing.T) {
	f := newFixture()
	ask := f.check(t, "", mail("kim@example.com", "Hello"))
	p, _ := f.svc.Get(ask.PermitID)
	ctx := context.Background()

	refusals := []struct {
		name     string
		sha      string
		presence ladosendpermit.Presence
		fail     error
		code     string
	}{
		{"no presence", p.SHA256, nil, nil, "LADO_PRESENCE_REQUIRED"},
		{"other sha256", strings.Repeat("0", 64), presence(t), nil, "LADO_SEND_PERMIT_CHANGED"},
		{"bad proof", p.SHA256, func(string, string) (domain.LadoPresenceProof, error) {
			return domain.LadoPresenceProof{}, apierr.Forbidden("LADO_PRESENCE_INVALID", "bad")
		}, nil, "LADO_PRESENCE_INVALID"},
		{"replayed proof", p.SHA256, presence(t), domain.ErrLadoPresenceReplayed, "LADO_PRESENCE_REPLAYED"},
		{"record failed", p.SHA256, presence(t), errors.New("disk full"), "LADO_SEND_PERMIT_UNAVAILABLE"},
	}
	for _, tc := range refusals {
		f.recorder.failWith(tc.fail)
		_, err := f.svc.Approve(ctx, p.ID, tc.sha, tc.presence)
		if code := errCode(err); code != tc.code {
			t.Fatalf("%s: err = %v (code %q), want %s", tc.name, err, code, tc.code)
		}
		if now, _ := f.svc.Get(p.ID); now.Status != ladosendpermit.StatusPending {
			t.Fatalf("%s: status = %q, want pending", tc.name, now.Status)
		}
		if got := f.check(t, "", mail("kim@example.com", "Hello")); got.Decision != ladosendpermit.DecisionAsk {
			t.Fatalf("%s: send answered %+v after a refused approval", tc.name, got)
		}
	}
	f.recorder.failWith(nil)
	if _, err := f.svc.Decline(ctx, p.ID, "other"); errCode(err) != "LADO_SEND_PERMIT_CHANGED" {
		t.Fatalf("decline with other sha256 = %v", err)
	}
	if _, err := f.svc.Approve(ctx, "sendp_missing", p.SHA256, presence(t)); errCode(err) != "LADO_SEND_PERMIT_NOT_FOUND" {
		t.Fatalf("approve missing = %v", err)
	}
	f.svc.Wait()
	if len(f.messenger.sent) != 0 {
		t.Fatalf("refused approvals woke the session: %q", f.messenger.sent)
	}
}

func TestAuditHoldsNoRecipientOrContent(t *testing.T) {
	f := newFixture()
	item := mail("secret-person@example.com", "the secret body")
	ask := f.check(t, "", item)
	f.approve(t, ask.PermitID)
	f.check(t, "", item)
	p, _ := f.svc.Get(ask.PermitID)
	f.svc.Wait()

	actions := map[string]bool{}
	for _, event := range f.recorder.events {
		actions[event.Action] = true
		payload := string(event.Payload)
		if strings.Contains(payload, "secret") || strings.Contains(payload, "Compose") {
			t.Fatalf("audit %s holds a recipient or content: %s", event.Action, payload)
		}
		if event.SubjectID != p.ID || !strings.Contains(payload, p.SHA256) || !strings.Contains(payload, `"chars":[15]`) {
			t.Fatalf("audit %s = %s", event.Action, payload)
		}
	}
	for _, action := range []string{ladosendpermit.AuditRequested, ladosendpermit.AuditApproved, ladosendpermit.AuditUsed} {
		if !actions[action] {
			t.Fatalf("audit actions %v miss %s", actions, action)
		}
	}
	if len(f.recorder.proofs) != 1 || f.recorder.proofs[0].SubjectID != domain.LadoSendPermitSubject(p.ID, p.SHA256) {
		t.Fatalf("recorded proofs = %+v", f.recorder.proofs)
	}
}

func TestConcurrentChecksUseAPermitOnce(t *testing.T) {
	f := newFixture()
	item := mail("kim@example.com", "Hello")
	f.approve(t, f.check(t, "", item).PermitID)

	const callers = 16
	answers := make(chan ladosendpermit.Check, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Go(func() {
			answer, err := f.svc.Check(context.Background(), "s1", "race-"+string(rune('a'+i)), []ladosendpermit.Item{item})
			if err != nil {
				t.Error(err)
			}
			answers <- answer
		})
	}
	wg.Wait()
	close(answers)
	allowed := 0
	for answer := range answers {
		if answer.Decision == ladosendpermit.DecisionAllow {
			allowed++
		}
	}
	if allowed != 1 {
		t.Fatalf("allowed %d of %d concurrent sends, want 1", allowed, callers)
	}
	f.svc.Wait()
}

func TestCheckRefusesBadItemsAndUnknownSessions(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	if _, err := f.svc.Check(ctx, "s1", "", nil); errCode(err) != "INVALID_SEND_ITEMS" {
		t.Fatalf("no items = %v", err)
	}
	if _, err := f.svc.Check(ctx, "s1", "", []ladosendpermit.Item{{Kind: "call", Via: ladosendpermit.ViaTool, Place: "x"}}); errCode(err) != "INVALID_SEND_ITEMS" {
		t.Fatalf("bad kind = %v", err)
	}
	if _, err := f.svc.Check(ctx, "nobody", "", []ladosendpermit.Item{mail("a", "b")}); errCode(err) != "LADO_SEND_SESSION_NOT_FOUND" {
		t.Fatalf("unknown session = %v", err)
	}
	if _, err := f.svc.Declare(ctx, "s1", []ladosendpermit.Item{mail("", "b")}); errCode(err) != "INVALID_SEND_ITEMS" {
		t.Fatalf("declaration without recipient = %v", err)
	}
}
