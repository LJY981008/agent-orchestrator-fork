package connectors

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

const draftThread = "1712345678.123456"

// makeDraft asks the relay to send a reply and returns the draft it made.
func makeDraft(t *testing.T, relay *slackRelayFixture, text string) SlackDraft {
	t.Helper()
	before := relay.fake.hits.Load()
	_, answer := proxyPost(t, relay.url, relay.token, slackCallBody(5, "slack_send_message",
		map[string]any{"channel_id": "C0ALLOWED", "message": text, "thread_ts": draftThread}))
	if relay.fake.hits.Load() != before {
		t.Fatalf("a send call reached Slack: %s", answer)
	}
	var result struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		Structured struct {
			DraftID string `json:"draftId"`
			State   string `json:"state"`
		} `json:"structuredContent"`
	}
	message := rpcAnswer(t, answer)
	if err := json.Unmarshal(message["result"], &result); err != nil || result.Structured.DraftID == "" {
		t.Fatalf("answer %s", answer)
	}
	if result.Structured.State != string(DraftPending) || !strings.Contains(result.Content[0].Text, "NOT been sent") {
		t.Fatalf("answer %s", answer)
	}
	draft, err := relay.svc.SlackDraft(result.Structured.DraftID)
	if err != nil {
		t.Fatal(err)
	}
	return draft
}

func noRecord(context.Context, SlackDraft) error { return nil }

func approveAndWait(t *testing.T, svc *Service, draft SlackDraft) SlackDraft {
	t.Helper()
	if _, err := svc.ApproveSlackDraft(t.Context(), draft.ID, draft.SHA256, noRecord); err != nil {
		t.Fatal(err)
	}
	svc.drafts.sends.Wait()
	out, err := svc.SlackDraft(draft.ID)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func errorCode(err error) string {
	var api *apierr.Error
	if errors.As(err, &api) {
		return api.Code
	}
	return ""
}

func TestASendBecomesADraftAndGoesOutOnceWithItsArgumentsAfterApproval(t *testing.T) {
	relay := newSlackRelay(t)
	draft := makeDraft(t, relay, "Hi, the fix is in review.\nWe expect to merge today.")
	if draft.State != DraftPending || draft.Channel != (SlackChannel{ID: "C0ALLOWED", Name: "partner"}) || draft.Thread != draftThread ||
		draft.Identity.TeamName != "Acme" || draft.Identity.UserName != "dev" || draft.Text != "Hi, the fix is in review.\nWe expect to merge today." ||
		draft.ProjectID != "demo" || draft.SessionID != "s1" || len(draft.SHA256) != 64 {
		t.Fatalf("draft = %+v", draft)
	}
	if listed := relay.svc.SlackDrafts("s1"); len(listed) != 1 || listed[0].ID != draft.ID {
		t.Fatalf("drafts = %+v", listed)
	}

	_, err := relay.svc.ApproveSlackDraft(t.Context(), draft.ID, strings.Repeat("0", 64), noRecord)
	if errorCode(err) != "SLACK_DRAFT_CHANGED" {
		t.Fatalf("approving another hash: %v", err)
	}
	_, err = relay.svc.ApproveSlackDraft(t.Context(), draft.ID, draft.SHA256, func(context.Context, SlackDraft) error {
		return errors.New("the proof was used")
	})
	if err == nil {
		t.Fatal("an approval whose proof was not saved went on")
	}
	if again, _ := relay.svc.SlackDraft(draft.ID); again.State != DraftPending || len(relay.fake.toolCalls()) != 0 {
		t.Fatalf("after a failed record: %s, %d calls", again.State, len(relay.fake.toolCalls()))
	}

	var recorded SlackDraft
	if _, err := relay.svc.ApproveSlackDraft(t.Context(), draft.ID, draft.SHA256, func(_ context.Context, d SlackDraft) error {
		recorded = d
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	relay.svc.drafts.sends.Wait()
	sent, _ := relay.svc.SlackDraft(draft.ID)
	if sent.State != DraftSent || recorded.ID != draft.ID || recorded.SHA256 != draft.SHA256 {
		t.Fatalf("after approval: %+v, recorded %+v", sent, recorded)
	}
	calls := relay.fake.toolCalls()
	if len(calls) != 1 {
		t.Fatalf("tools/call reached Slack %d times", len(calls))
	}
	var body struct {
		Params struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		} `json:"params"`
	}
	if err := json.Unmarshal([]byte(calls[0].body), &body); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"channel_id": "C0ALLOWED", "message": draft.Text, "thread_ts": draftThread}
	if body.Params.Name != "slack_send_message" || len(body.Params.Arguments) != len(want) {
		t.Fatalf("sent %s", calls[0].body)
	}
	for key, value := range want {
		if body.Params.Arguments[key] != value {
			t.Fatalf("sent %s", calls[0].body)
		}
	}
	if _, err := relay.svc.ApproveSlackDraft(t.Context(), draft.ID, draft.SHA256, noRecord); errorCode(err) != "SLACK_DRAFT_NOT_PENDING" {
		t.Fatalf("a second approval: %v", err)
	}
	relay.svc.drafts.sends.Wait()
	if len(relay.fake.toolCalls()) != 1 {
		t.Fatal("a second approval sent again")
	}
}

func TestTwoApprovalsAtOnceSendOnce(t *testing.T) {
	relay := newSlackRelay(t)
	draft := makeDraft(t, relay, "Once only")
	var wg sync.WaitGroup
	results := make([]error, 8)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, results[i] = relay.svc.ApproveSlackDraft(context.Background(), draft.ID, draft.SHA256, noRecord)
		}()
	}
	wg.Wait()
	relay.svc.drafts.sends.Wait()
	accepted := 0
	for _, err := range results {
		if err == nil {
			accepted++
		}
	}
	if accepted != 1 || relay.fake.calls.Load() != 1 {
		t.Fatalf("%d approvals accepted, %d calls", accepted, relay.fake.calls.Load())
	}
}

func TestTheDraftStatusToolAnswersOnlyTheSessionsOwnDrafts(t *testing.T) {
	relay := newSlackRelay(t)
	draft := makeDraft(t, relay, "Status please")
	status := func(url, token string) string {
		t.Helper()
		before := relay.fake.hits.Load()
		_, answer := proxyPost(t, url, token, slackCallBody(8, slackStatusTool, map[string]any{slackStatusArg: draft.ID}))
		if relay.fake.hits.Load() != before {
			t.Fatalf("the status tool reached Slack: %s", answer)
		}
		return strings.Join(contentTexts(t, rpcAnswer(t, answer)), " ")
	}
	if text := status(relay.url, relay.token); !strings.Contains(text, draft.ID+": pending") || !strings.Contains(text, "not been sent") {
		t.Fatalf("own draft: %q", text)
	}
	otherURL, otherToken := sessionEntry(t, relay.svc, "s2", relay.connector.Key)
	if text := status(otherURL, otherToken); !strings.Contains(text, "There is no draft") || strings.Contains(text, "pending") {
		t.Fatalf("another session's draft: %q", text)
	}
	if got := relay.svc.SlackDrafts("s2"); len(got) != 0 {
		t.Fatalf("s2 drafts = %+v", got)
	}
	_, answer := proxyPost(t, relay.url, relay.token, slackCallBody(9, slackStatusTool, map[string]any{slackStatusArg: draft.ID, "wait": 5}))
	if message := rpcAnswer(t, answer); message["error"] == nil {
		t.Fatalf("an unknown argument: %s", answer)
	}
}

func TestAnApprovalChecksEverythingAgainAndSendsNothingWhenSomethingChanged(t *testing.T) {
	cases := map[string]func(t *testing.T, relay *slackRelayFixture){
		"expired": func(_ *testing.T, relay *slackRelayFixture) {
			relay.svc.now = func() time.Time { return time.Now().Add(slackDraftLife + time.Minute) }
		},
		"channel removed": func(t *testing.T, relay *slackRelayFixture) {
			setSlackAccess(t, relay.svc, relay.connector.ID, []SlackChannel{{ID: "C0OTHER"}}, &SlackIdentity{TeamID: "T1", UserID: "U1"})
		},
		"connector off": func(t *testing.T, relay *slackRelayFixture) {
			if _, err := relay.svc.SetEnabled(t.Context(), relay.connector.ID, false); err != nil {
				t.Fatal(err)
			}
		},
		"another workspace": func(t *testing.T, relay *slackRelayFixture) {
			setSlackAccess(t, relay.svc, relay.connector.ID, []SlackChannel{{ID: "C0ALLOWED"}}, &SlackIdentity{TeamID: "T2", UserID: "U1"})
		},
		"another user": func(t *testing.T, relay *slackRelayFixture) {
			setSlackAccess(t, relay.svc, relay.connector.ID, []SlackChannel{{ID: "C0ALLOWED"}}, &SlackIdentity{TeamID: "T1", UserID: "U2"})
		},
		"identity gone": func(t *testing.T, relay *slackRelayFixture) {
			setSlackAccess(t, relay.svc, relay.connector.ID, []SlackChannel{{ID: "C0ALLOWED"}}, nil)
		},
		"orchestrators only now": func(t *testing.T, relay *slackRelayFixture) {
			relay.svc.SetLadoSessionKind(sessionKinds(map[string]bool{"s1": false}))
			rec, _ := relay.svc.snapshot(relay.connector.ID)
			relay.svc.changeLado(&rec, func(lado *ladoRecord) { lado.Receivers = ReceiversOrchestrator })
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			relay := newSlackRelay(t)
			draft := makeDraft(t, relay, "Checked again")
			change(t, relay)
			recorded := false
			_, err := relay.svc.ApproveSlackDraft(t.Context(), draft.ID, draft.SHA256, func(context.Context, SlackDraft) error {
				recorded = true
				return nil
			})
			relay.svc.drafts.sends.Wait()
			if err == nil || recorded || relay.fake.hits.Load() != 0 {
				t.Fatalf("err %v, recorded %v, hits %d", err, recorded, relay.fake.hits.Load())
			}
		})
	}
}

func TestASendWithNoAnswerIsUnknownAndNotSentAgain(t *testing.T) {
	saved := slackSendTimeout
	t.Cleanup(func() { slackSendTimeout = saved })
	slackSendTimeout = 500 * time.Millisecond
	for mode, want := range map[string]DraftState{"drop": DraftUnknown, "hang": DraftUnknown, "error": DraftFailed} {
		t.Run(mode, func(t *testing.T) {
			relay := newSlackRelay(t)
			relay.fake.sendMode.Store(mode)
			draft := makeDraft(t, relay, "Maybe sent")
			done := approveAndWait(t, relay.svc, draft)
			if done.State != want || done.Detail == "" || done.FinishedAt.IsZero() {
				t.Fatalf("after %s: %+v", mode, done)
			}
			if mode == "error" && !strings.Contains(done.Detail, "channel_not_found") {
				t.Fatalf("detail = %q", done.Detail)
			}
			if got := relay.fake.calls.Load(); got != 1 {
				t.Fatalf("tools/call was processed %d times", got)
			}
		})
	}
}

func TestARefusedSignInIsRenewedOnceAndTheMessageIsProcessedOnce(t *testing.T) {
	fake := newFakeSlack(t, slackScopes)
	slack := newSlackMCP()
	slack.sendMode.Store("refuse-once")
	fake.handler = slack
	svc, _ := slackService(t, fake)
	ctx := t.Context()
	created, err := svc.Create(ctx, Input{Name: "slack", Transport: TransportHTTP, URL: fake.URL + "/mcp", Auth: AuthOAuth, App: &AppInput{ClientID: "app-1"}})
	if err != nil {
		t.Fatal(err)
	}
	page, err := svc.StartSignIn(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CompleteSignIn(ctx, mustParse(t, page).Query().Get("state"), "code-1", "", ""); err != nil {
		t.Fatal(err)
	}
	setSlackAccess(t, svc, created.ID, []SlackChannel{{ID: "C0ALLOWED"}}, &SlackIdentity{TeamID: "T1", UserID: "U1"})
	rec, _ := svc.snapshot(created.ID)
	checked, problem := checkSlackArgs(slackTools[2], map[string]json.RawMessage{
		"channel_id": json.RawMessage(`"C0ALLOWED"`), "message": json.RawMessage(`"after a renewal"`),
	}, rec.ladoChannelsFor("demo"))
	if problem != "" {
		t.Fatal(problem)
	}
	result, problem := svc.slackDraft("s1", "demo", &rec, slackTools[2], checked)
	if problem != "" {
		t.Fatal(problem)
	}
	id := result.(map[string]any)["structuredContent"].(map[string]string)["draftId"]
	draft, _ := svc.SlackDraft(id)
	done := approveAndWait(t, svc, draft)
	if done.State != DraftSent || slack.calls.Load() != 1 || len(slack.toolCalls()) != 2 || fake.tokens.Load() != 2 {
		t.Fatalf("state %s, processed %d, requests %d, tokens %d", done.State, slack.calls.Load(), len(slack.toolCalls()), fake.tokens.Load())
	}
}

func TestNoDraftIsMadeThatCannotBeShownAsIs(t *testing.T) {
	relay := newSlackRelay(t)
	send := func(text string) string {
		t.Helper()
		_, answer := proxyPost(t, relay.url, relay.token, slackCallBody(5, "slack_send_message", map[string]any{"channel_id": "C0ALLOWED", "message": text}))
		return answer
	}
	for name, text := range map[string]string{
		"empty": " \n ", "a direction mark": "ok\u202egnp.exe", "an isolate": "a\u2067b", "a control": "a\x1bb",
		"a line separator": "a\u2028b", "a byte order mark": "\ufeffhi", "too long": strings.Repeat("a", maxSlackDraftRunes+1),
	} {
		if answer := send(text); !strings.Contains(answer, `"error"`) {
			t.Fatalf("%s made a draft: %s", name, answer)
		}
	}
	setSlackAccess(t, relay.svc, relay.connector.ID, []SlackChannel{{ID: "C0ALLOWED"}}, nil)
	if answer := send("who am I"); !strings.Contains(answer, "not confirmed") {
		t.Fatalf("a draft without an identity: %s", answer)
	}
	setSlackAccess(t, relay.svc, relay.connector.ID, []SlackChannel{{ID: "C0ALLOWED"}}, &SlackIdentity{TeamID: "T1", UserID: "U1"})
	for range maxPendingDrafts {
		makeDraft(t, relay, "queued")
	}
	if answer := send("one more"); !strings.Contains(answer, "already has 5 drafts") {
		t.Fatalf("a sixth pending draft: %s", answer)
	}
	if len(relay.svc.SlackDrafts("s1")) != maxPendingDrafts || relay.fake.hits.Load() != 0 {
		t.Fatal("refused sends left drafts or reached Slack")
	}
}

func TestADeclinedOrExpiredDraftIsNeverSent(t *testing.T) {
	relay := newSlackRelay(t)
	declined := makeDraft(t, relay, "No thanks")
	if out, err := relay.svc.DeclineSlackDraft(declined.ID); err != nil || out.State != DraftDeclined {
		t.Fatalf("decline: %+v, %v", out, err)
	}
	if _, err := relay.svc.ApproveSlackDraft(t.Context(), declined.ID, declined.SHA256, noRecord); errorCode(err) != "SLACK_DRAFT_NOT_PENDING" {
		t.Fatalf("approving a declined draft: %v", err)
	}
	if _, err := relay.svc.ApproveSlackDraft(t.Context(), "draft_missing", declined.SHA256, noRecord); errorCode(err) != "SLACK_DRAFT_NOT_FOUND" {
		t.Fatalf("approving a missing draft: %v", err)
	}
	later := makeDraft(t, relay, "Too late")
	relay.svc.now = func() time.Time { return time.Now().Add(slackDraftLife + time.Second) }
	if out, _ := relay.svc.SlackDraft(later.ID); out.State != DraftExpired {
		t.Fatalf("state = %s", out.State)
	}
	relay.svc.now = func() time.Time { return time.Now().Add(slackDraftKept + slackDraftLife + time.Hour) }
	if _, err := relay.svc.SlackDraft(later.ID); errorCode(err) != "SLACK_DRAFT_NOT_FOUND" {
		t.Fatalf("an old draft is kept: %v", err)
	}
	relay.svc.drafts.sends.Wait()
	if relay.fake.hits.Load() != 0 {
		t.Fatalf("hits = %d", relay.fake.hits.Load())
	}
}
