package ladoask

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// AnswerTextMaxRunes is the longest needs_input answer.
const AnswerTextMaxRunes = 4000

// Audit subject of the Ask list's records.
const (
	auditActor       = "developer"
	auditSubjectKind = "lado_ask"
)

// AnswerInput is the developer's answer to one open question.
type AnswerInput struct {
	ProjectID domain.ProjectID
	SessionID domain.SessionID
	Key       string
	// Text answers a needs_input question, 1 to AnswerTextMaxRunes
	// characters.
	Text string
	// DecisionID answers a chat approval: one of the decisions its activity
	// offers.
	DecisionID string
	// Action (accept, decline or cancel) and Content answer a chat input
	// request; Content goes only with accept.
	Action  string
	Content map[string]any
}

// Answer delivers the developer's answer to an open question and records it.
// It returns the project's Ask list afterwards, or an *apierr.Error with a
// domain.LadoAsk* code: LadoAskNotOpen when the question is not open,
// LadoAskWorkerGone when its worker ended (nothing is sent), LadoAskInvalid
// when the answer does not fit the question and LadoAskDeliveryFailed when it
// did not reach the worker (nothing is recorded, the question stays open).
func (s *Service) Answer(ctx context.Context, in AnswerInput) (View, error) {
	unlock, err := s.locks.lock(ctx, in.SessionID, in.Key)
	if err != nil {
		return View{}, err
	}
	defer unlock()
	ask, err := s.openAsk(ctx, in.ProjectID, in.SessionID, in.Key)
	if err != nil {
		return View{}, err
	}
	if ask.Kind == domain.LadoAskReportQuestion {
		// The answer goes to the orchestrator; the worker is not woken.
		if err := s.answerReportQuestion(ctx, ask, in); err != nil {
			return View{}, err
		}
		return s.List(ctx, in.ProjectID)
	}
	if ask.Gone {
		return View{}, apierr.Conflict(domain.LadoAskWorkerGone,
			"The worker of this question ended, so no answer can reach it. Move the question to resolved and continue in a new task or plan request.",
			map[string]any{"taskId": string(ask.TaskID), "issue": ask.Issue})
	}
	answer, deliver, err := s.prepare(ctx, ask, in)
	if err != nil {
		return View{}, err
	}
	if err := deliver(); err != nil {
		s.deps.Log.Warn("LADO ask: the answer did not reach the worker", "session", ask.SessionID, "key", ask.Key, "err", err)
		failed := apierr.New(apierr.KindUnavailable, domain.LadoAskDeliveryFailed,
			"The answer did not reach the worker: "+err.Error(),
			map[string]any{"sessionId": string(ask.SessionID), "key": ask.Key})
		failed.Cause = err
		return View{}, failed
	}
	if err := s.record(ctx, ask, domain.LadoAskAnswered, answer, in); err != nil {
		return View{}, err
	}
	return s.List(ctx, in.ProjectID)
}

// Resolve moves an open question to resolved without sending anything: it
// was answered some way LADO keeps no record of, such as the terminal
// composer, or its worker ended. A report question can be resolved whether
// or not its worker lives; no notice is queued. A live chat request is refused with
// LadoAskInvalid, because only an answer releases it; a Gone one is taken.
// It returns the project's Ask list afterwards.
func (s *Service) Resolve(ctx context.Context, project domain.ProjectID, session domain.SessionID, key string) (View, error) {
	unlock, err := s.locks.lock(ctx, session, key)
	if err != nil {
		return View{}, err
	}
	defer unlock()
	ask, err := s.openAsk(ctx, project, session, key)
	if err != nil {
		return View{}, err
	}
	if ask.Kind != domain.LadoAskNeedsInput && ask.Kind != domain.LadoAskReportQuestion && !ask.Gone {
		return View{}, apierr.Invalid(domain.LadoAskInvalid,
			"A pending chat request is closed by answering it, not by moving it to resolved.", nil)
	}
	if err := s.record(ctx, ask, domain.LadoAskResolved, "", AnswerInput{}); err != nil {
		return View{}, err
	}
	return s.List(ctx, project)
}

// openAsk finds an open question, Gone or not, of a session.
func (s *Service) openAsk(ctx context.Context, project domain.ProjectID, session domain.SessionID, key string) (domain.LadoAsk, error) {
	if project == "" || session == "" || key == "" {
		return domain.LadoAsk{}, apierr.Invalid(domain.LadoAskInvalid, "projectId, sessionId and key are required.", nil)
	}
	v, err := s.List(ctx, project)
	if err != nil {
		return domain.LadoAsk{}, err
	}
	for _, asks := range [][]domain.LadoAsk{v.Open, v.Gone, v.NonBlocking} {
		for _, a := range asks {
			if a.SessionID == session && a.Key == key {
				return a, nil
			}
		}
	}
	return domain.LadoAsk{}, notOpen(session, key)
}

func notOpen(session domain.SessionID, key string) error {
	return apierr.NotFound(domain.LadoAskNotOpen,
		fmt.Sprintf("No open question %s of session %s.", key, session))
}

// prepare checks the answer against the question's kind and returns the
// answer as recorded and the delivery.
func (s *Service) prepare(ctx context.Context, ask domain.LadoAsk, in AnswerInput) (string, func() error, error) {
	switch ask.Kind {
	case domain.LadoAskNeedsInput:
		text := strings.TrimSpace(in.Text)
		if text == "" || utf8.RuneCountInString(text) > AnswerTextMaxRunes {
			return "", nil, apierr.Invalid(domain.LadoAskInvalid,
				fmt.Sprintf("The answer must be 1 to %d characters.", AnswerTextMaxRunes), nil)
		}
		message := domain.LadoAskAnswerTextIn(s.language(ctx), ask.Question, text)
		return text, func() error {
			if s.deps.Messenger == nil {
				return errors.New("no messenger")
			}
			return s.deps.Messenger.SendWithOptions(ctx, ask.SessionID, message, nil,
				ports.MessageDeliveryOptions{AuthoredByUser: true})
		}, nil
	case domain.LadoAskChatApproval:
		label, ok := offeredDecision(ask.Activity, in.DecisionID)
		if !ok {
			return "", nil, apierr.Invalid(domain.LadoAskInvalid, "decisionId must be one of the decisions the request offers.", nil)
		}
		recorded := in.DecisionID
		if label != "" && label != in.DecisionID {
			recorded = label + " (" + in.DecisionID + ")"
		}
		return recorded, func() error {
			if s.deps.Chat == nil {
				return errors.New("no chat service")
			}
			return s.deps.Chat.Resolve(ctx, ask.SessionID, ask.RequestID, ports.ChatDecision{ID: in.DecisionID})
		}, nil
	case domain.LadoAskChatInput:
		action := ports.ChatInputAction(in.Action)
		if !action.Valid() {
			return "", nil, apierr.Invalid(domain.LadoAskInvalid, "action must be accept, decline or cancel.", nil)
		}
		if action != ports.ChatInputActionAccept && len(in.Content) > 0 {
			return "", nil, apierr.Invalid(domain.LadoAskInvalid, "content is only allowed with accept.", nil)
		}
		recorded := string(action)
		if len(in.Content) > 0 {
			encoded, err := json.Marshal(in.Content)
			if err != nil {
				return "", nil, apierr.Invalid(domain.LadoAskInvalid, "content must be a JSON object.", nil)
			}
			recorded += " " + string(encoded)
		}
		return recorded, func() error {
			if s.deps.Chat == nil {
				return errors.New("no chat service")
			}
			return s.deps.Chat.ResolveInput(ctx, ask.SessionID, ask.RequestID,
				ports.ChatInputResponse{Action: action, Content: in.Content})
		}, nil
	}
	return "", nil, apierr.Invalid(domain.LadoAskInvalid, fmt.Sprintf("Unknown question kind %q.", ask.Kind), nil)
}

// offeredDecision reports whether a chat approval offers decision id, with
// its label.
func offeredDecision(activity *domain.ConversationActivity, id string) (string, bool) {
	if activity == nil || id == "" {
		return "", false
	}
	var detail struct {
		Decisions []struct {
			ID    string `json:"id"`
			Label string `json:"label"`
		} `json:"decisions"`
	}
	if err := json.Unmarshal(activity.Detail, &detail); err != nil {
		return "", false
	}
	for _, d := range detail.Decisions {
		if d.ID == id {
			return d.Label, true
		}
	}
	return "", false
}

// record stores the record of a question with its audit event.
func (s *Service) record(ctx context.Context, ask domain.LadoAsk, outcome domain.LadoAskOutcome, answer string, in AnswerInput) error {
	rec, event, err := s.newRecord(ask, outcome, answer, in)
	if err != nil {
		return err
	}
	if err := s.deps.Store.AddLadoAskAnswer(ctx, rec, event); err != nil {
		if outcome == domain.LadoAskAnswered {
			s.deps.Log.Error("LADO ask: the answer reached the worker but was not recorded", "session", ask.SessionID, "key", ask.Key, "err", err)
		}
		return errors.Errorf("record the LADO ask %s of session %s: %w", ask.Key, ask.SessionID, err)
	}
	return nil
}

// newRecord builds the record of a question and its audit event.
func (s *Service) newRecord(ask domain.LadoAsk, outcome domain.LadoAskOutcome, answer string, in AnswerInput) (domain.LadoAskAnswer, domain.LadoAuditEvent, error) {
	now := s.now()
	rec := domain.LadoAskAnswer{
		ID:        domain.LadoAskAnswerIDPrefix + s.deps.NewID(),
		ProjectID: ask.ProjectID,
		SessionID: ask.SessionID,
		AskKey:    ask.Key,
		Kind:      ask.Kind,
		Outcome:   outcome,
		TaskID:    ask.TaskID,
		Issue:     ask.Issue,
		Question:  ask.Question,
		Answer:    answer,
		CreatedAt: now,
	}
	payload := map[string]any{
		"answerId": rec.ID, "projectId": string(rec.ProjectID), "sessionId": string(rec.SessionID),
		"key": rec.AskKey, "kind": string(rec.Kind), "taskId": string(rec.TaskID), "issue": rec.Issue,
		"gone": ask.Gone,
	}
	if in.DecisionID != "" {
		payload["decisionId"] = in.DecisionID
	}
	if in.Action != "" {
		payload["action"] = in.Action
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return domain.LadoAskAnswer{}, domain.LadoAuditEvent{}, errors.Errorf("encode the LADO ask audit event: %w", err)
	}
	event := domain.LadoAuditEvent{
		At: now, Actor: auditActor, Action: domain.LadoAskAuditAction(outcome),
		SubjectKind: auditSubjectKind, SubjectID: string(ask.SessionID) + "/" + ask.Key, Payload: encoded,
	}
	return rec, event, nil
}

// keyLocks serializes the answers to one question (session and key).
type keyLocks struct {
	mu   sync.Mutex
	held map[string]*keyLock
}

type keyLock struct {
	ch    chan struct{}
	users int
}

// lock takes the lock of a question, or fails when ctx ends first.
func (l *keyLocks) lock(ctx context.Context, session domain.SessionID, key string) (func(), error) {
	name := string(session) + "\x00" + key
	l.mu.Lock()
	k, ok := l.held[name]
	if !ok {
		k = &keyLock{ch: make(chan struct{}, 1)}
		l.held[name] = k
	}
	k.users++
	l.mu.Unlock()
	release := func() {
		l.mu.Lock()
		k.users--
		if k.users == 0 {
			delete(l.held, name)
		}
		l.mu.Unlock()
	}
	select {
	case k.ch <- struct{}{}:
	case <-ctx.Done():
		release()
		return nil, errors.Errorf("wait for the LADO ask lock: %w", ctx.Err())
	}
	return func() {
		<-k.ch
		release()
	}, nil
}
