// Package ladosendpermit keeps the developer's permits for the final step of
// a message send or a refund (LADO fork, issue #282). The pre-tool-use gate
// asks Check before such a step runs; a permit is used once, is bound to what
// is sent to whom, and is approved only with the desktop app's presence
// proof. Permits live in memory only, so a daemon restart forgets them and
// the gate asks again.
package ladosendpermit

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopresence"
)

// Item kinds, ways and the sources and statuses of a permit.
const (
	KindMessage = "message"
	KindRefund  = "refund"

	ViaBrowser = "browser"
	ViaTool    = "tool"
	ViaCommand = "command"

	SourceBlocked  = "blocked"
	SourceDeclared = "declared"

	StatusPending  = "pending"
	StatusApproved = "approved"
	StatusUsed     = "used"
	StatusDeclined = "declined"

	DecisionAllow    = "allow"
	DecisionAsk      = "ask"
	DecisionDeclined = "declined"
)

// Audit actions. Their payloads hold ids, hashes, kinds and lengths, never
// a recipient or a content.
const (
	AuditRequested = "lado.send.permit_requested"
	AuditApproved  = "lado.send.permit_approved"
	AuditDeclined  = "lado.send.permit_declined"
	AuditUsed      = "lado.send.permit_used"
)

const (
	maxItems             = 20
	maxContentBytes      = 256 << 10
	maxFieldBytes        = 4 << 10
	maxPendingPerSession = 20
	maxPermits           = 1000
	finishedKept         = 24 * time.Hour
	maxCheckAnswers      = 2000
	wakeTimeout          = 30 * time.Second
	auditTimeout         = 10 * time.Second
	codeInvalidItems     = "INVALID_SEND_ITEMS"
	codeNotFound         = "LADO_SEND_PERMIT_NOT_FOUND"
	codeChanged          = "LADO_SEND_PERMIT_CHANGED"
	codeNotOpen          = "LADO_SEND_PERMIT_NOT_OPEN"
	codeBusy             = "LADO_SEND_PERMIT_BUSY"
	codeFull             = "LADO_SEND_PERMITS_FULL"
	codeSessionNotFound  = "LADO_SEND_SESSION_NOT_FOUND"
	codeUnavailable      = "LADO_SEND_PERMIT_UNAVAILABLE"
	codePresenceRequired = "LADO_PRESENCE_REQUIRED"
	presenceRequiredHint = "Allow a send or a refund in the AO desktop app. It asks you to confirm."
	reasonAllowed        = "The developer allowed this; it passes once."
	reasonDeclined       = "The developer declined this. Do not do it again and do not try another way."
	reasonAskHead        = "Waiting for the developer to allow this in the chat or the Ask tab (permit "
)

// Item is one send or refund as the gate saw it, or as a session declared
// it ahead. Page and Summary are shown only and bind nothing.
type Item struct {
	Kind    string
	Via     string
	Place   string
	Page    string
	To      string
	ToKnown bool
	Content string
	Summary string
}

// PermitItem is an item of a permit and whether it was used.
type PermitItem struct {
	Item
	Used bool
}

// Permit is the developer's answer to one or more items of a session.
// SHA256 covers the session and the items' fingerprints; an approval names
// it.
type Permit struct {
	ID        string
	SessionID string
	ProjectID string
	Source    string
	Status    string
	SHA256    string
	Items     []PermitItem
	CreatedAt time.Time
}

// Check is the gate's answer for one tool call.
type Check struct {
	Decision string
	PermitID string
	Reason   string
}

// Sessions reads AO's session records.
type Sessions interface {
	GetSession(ctx context.Context, id domain.SessionID) (domain.SessionRecord, bool, error)
}

// Recorder saves a presence proof, when there is one, and an audit event in
// one transaction. A used nonce returns domain.ErrLadoPresenceReplayed.
type Recorder func(ctx context.Context, proof *domain.LadoPresenceProof, event domain.LadoAuditEvent) error

// Messenger wakes a session with LADO's message.
type Messenger interface {
	Send(ctx context.Context, id domain.SessionID, message string) error
}

// Presence checks the request's presence proof for an action and subject.
type Presence func(action, subject string) (domain.LadoPresenceProof, error)

// Deps are the service's collaborators. Messenger and Log may be nil.
type Deps struct {
	Sessions  Sessions
	Record    Recorder
	Messenger Messenger
	Log       *slog.Logger
	Now       func() time.Time
}

type permit struct {
	Permit
	prints     []string
	finishedAt time.Time
	deciding   bool
}

// Service holds the permits of the daemon's run.
type Service struct {
	deps Deps
	now  func() time.Time
	log  *slog.Logger

	mu        sync.Mutex
	byID      map[string]*permit
	order     []string
	answers   map[string]Check
	answerKey []string
	work      sync.WaitGroup
}

// New builds the service.
func New(deps Deps) *Service {
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	log := deps.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{deps: deps, now: now, log: log, byID: map[string]*permit{}, answers: map[string]Check{}}
}

// Wait returns once the wake messages and audit events in flight are done.
func (s *Service) Wait() { s.work.Wait() }

// Check answers whether the items of one tool call may run. Every item needs
// a permit; when all have one they are used together, otherwise none is.
// Without a permit it makes a pending one, or returns the pending one with
// the same items, and answers ask; an item the developer declined in this
// session answers declined without a new card. The same toolUseID gets the
// same answer again.
func (s *Service) Check(ctx context.Context, sessionID, toolUseID string, items []Item) (Check, error) {
	if err := checkItems(items, false); err != nil {
		return Check{}, err
	}
	projectID, err := s.project(ctx, sessionID)
	if err != nil {
		return Check{}, err
	}
	prints := fingerprints(items)
	sha := requestHash(sessionID, prints)
	key := sessionID + "\x00" + toolUseID

	s.mu.Lock()
	if toolUseID != "" {
		if answer, ok := s.answers[key]; ok {
			s.mu.Unlock()
			return answer, nil
		}
	}
	s.pruneLocked()
	var answer Check
	var used []*permit
	var created *permit
	if matched := s.matchLocked(sessionID, items, prints); matched != nil {
		for _, m := range matched {
			m.permit.Items[m.index].Used = true
			if !slices.ContainsFunc(m.permit.Items, func(item PermitItem) bool { return !item.Used }) {
				m.permit.Status, m.permit.finishedAt = StatusUsed, s.now()
			}
			if !slices.Contains(used, m.permit) {
				used = append(used, m.permit)
			}
		}
		answer = Check{Decision: DecisionAllow, PermitID: matched[0].permit.ID, Reason: reasonAllowed}
	} else if declined := s.declinedLocked(sessionID, prints); declined != nil {
		answer = Check{Decision: DecisionDeclined, PermitID: declined.ID, Reason: reasonDeclined}
	} else if pending := s.pendingLocked(sessionID, sha); pending != nil {
		answer = askAnswer(pending.ID)
	} else {
		created, err = s.addLocked(sessionID, projectID, SourceBlocked, items, prints, sha)
		if err != nil {
			s.mu.Unlock()
			return Check{}, err
		}
		answer = askAnswer(created.ID)
	}
	if toolUseID != "" {
		s.rememberLocked(key, answer)
	}
	var usedSnapshots []Permit
	for _, p := range used {
		usedSnapshots = append(usedSnapshots, snapshot(p))
	}
	var createdSnapshot Permit
	if created != nil {
		createdSnapshot = snapshot(created)
	}
	s.mu.Unlock()

	for i := range usedSnapshots {
		s.auditLater(ctx, AuditUsed, &usedSnapshots[i])
	}
	if created != nil {
		s.auditLater(ctx, AuditRequested, &createdSnapshot)
	}
	return answer, nil
}

// Declare makes a pending permit for items a session asks for ahead, such as
// several messages the developer is to allow at once. A pending declaration
// with the same items is returned instead of a new one.
func (s *Service) Declare(ctx context.Context, sessionID string, items []Item) (Permit, error) {
	if err := checkItems(items, true); err != nil {
		return Permit{}, err
	}
	projectID, err := s.project(ctx, sessionID)
	if err != nil {
		return Permit{}, err
	}
	prints := fingerprints(items)
	sha := requestHash(sessionID, prints)
	s.mu.Lock()
	s.pruneLocked()
	if pending := s.pendingLocked(sessionID, sha); pending != nil && pending.Source == SourceDeclared {
		out := snapshot(pending)
		s.mu.Unlock()
		return out, nil
	}
	created, err := s.addLocked(sessionID, projectID, SourceDeclared, items, prints, sha)
	if err != nil {
		s.mu.Unlock()
		return Permit{}, err
	}
	out := snapshot(created)
	s.mu.Unlock()
	s.auditLater(ctx, AuditRequested, &out)
	return out, nil
}

// List returns the permits of a project, a session or both, oldest first.
func (s *Service) List(projectID, sessionID string) []Permit {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked()
	var out []Permit
	for _, id := range s.order {
		p := s.byID[id]
		if (projectID == "" || p.ProjectID == projectID) && (sessionID == "" || p.SessionID == sessionID) {
			out = append(out, snapshot(p))
		}
	}
	return out
}

// Get returns one permit.
func (s *Service) Get(id string) (Permit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked()
	p := s.byID[id]
	if p == nil {
		return Permit{}, errNotFound()
	}
	return snapshot(p), nil
}

// Approve allows a pending or declined permit with the developer's presence
// proof for send.permit on "<id>:<sha256>". sha must be the permit's; the
// proof and the audit event are recorded before the permit opens, and when
// either fails the permit is left as it was. The session is then told to do
// the same action again.
func (s *Service) Approve(ctx context.Context, id, sha string, presence Presence) (Permit, error) {
	s.mu.Lock()
	s.pruneLocked()
	p := s.byID[id]
	if err := s.openLocked(p, sha, StatusPending, StatusDeclined); err != nil {
		var out Permit
		if p != nil {
			out = snapshot(p)
		}
		s.mu.Unlock()
		return out, err
	}
	p.deciding = true
	current := snapshot(p)
	s.mu.Unlock()

	err := s.approveRecord(ctx, &current, presence)

	s.mu.Lock()
	p.deciding = false
	if err == nil {
		p.Status, p.finishedAt = StatusApproved, time.Time{}
	}
	out := snapshot(p)
	s.mu.Unlock()
	if err != nil {
		return out, err
	}
	s.wakeLater(ctx, out.SessionID, approvedMessage(&out))
	return out, nil
}

func (s *Service) approveRecord(ctx context.Context, p *Permit, presence Presence) error {
	if presence == nil {
		return apierr.Forbidden(codePresenceRequired, presenceRequiredHint)
	}
	proof, err := presence(domain.LadoPresenceSendPermit, domain.LadoSendPermitSubject(p.ID, p.SHA256))
	if err != nil {
		return err
	}
	if s.deps.Record == nil {
		return apierr.Unavailable(codeUnavailable, "The approval cannot be recorded now")
	}
	err = s.deps.Record(ctx, &proof, auditEvent(s.now(), humanActor(&proof), AuditApproved, p, map[string]any{"proof": proof.Nonce, "dev": proof.Dev}))
	switch {
	case errors.Is(err, domain.ErrLadoPresenceReplayed):
		return ladopresence.Replayed()
	case err != nil:
		return apierr.Unavailable(codeUnavailable, "The approval could not be recorded; nothing changed")
	}
	return nil
}

// Decline declines a pending permit, or an approved one not used up yet.
// It needs no proof, since it lets nothing out. The session is told not to
// do it again.
func (s *Service) Decline(ctx context.Context, id, sha string) (Permit, error) {
	s.mu.Lock()
	s.pruneLocked()
	p := s.byID[id]
	if err := s.openLocked(p, sha, StatusPending, StatusApproved); err != nil {
		var out Permit
		if p != nil {
			out = snapshot(p)
		}
		s.mu.Unlock()
		return out, err
	}
	p.Status, p.finishedAt = StatusDeclined, s.now()
	out := snapshot(p)
	s.mu.Unlock()
	s.auditLater(ctx, AuditDeclined, &out)
	s.wakeLater(ctx, out.SessionID, declinedMessage(&out))
	return out, nil
}

func (s *Service) openLocked(p *permit, sha string, statuses ...string) error {
	switch {
	case p == nil:
		return errNotFound()
	case p.deciding:
		return apierr.Conflict(codeBusy, "The permit is being approved now", nil)
	case !slices.Contains(statuses, p.Status):
		return apierr.Conflict(codeNotOpen, "The permit is "+p.Status+" and cannot take this answer", nil)
	case sha != p.SHA256:
		return apierr.Conflict(codeChanged, "The answered content is not this permit's", nil)
	}
	return nil
}

func (s *Service) project(ctx context.Context, sessionID string) (string, error) {
	if strings.TrimSpace(sessionID) == "" {
		return "", apierr.Invalid("INVALID_SESSION_ID", "sessionId is required", nil)
	}
	if s.deps.Sessions == nil {
		return "", apierr.Unavailable(codeUnavailable, "Sessions cannot be read now")
	}
	rec, ok, err := s.deps.Sessions.GetSession(ctx, domain.SessionID(sessionID))
	if err != nil {
		return "", apierr.Unavailable(codeUnavailable, "The session could not be read")
	}
	if !ok {
		return "", apierr.NotFound(codeSessionNotFound, "Unknown session")
	}
	return string(rec.ProjectID), nil
}

type match struct {
	permit *permit
	index  int
}

// matchLocked finds an unused approved permit item of the session for every
// item, each permit item for one item at most, the oldest permit first and
// a blocked permit's exact fingerprint before a declaration. It returns nil
// unless all items are covered.
func (s *Service) matchLocked(sessionID string, items []Item, prints []string) []match {
	taken := map[*permit]map[int]bool{}
	out := make([]match, 0, len(items))
	for i := range items {
		found, ok := s.findLocked(sessionID, &items[i], prints[i], taken)
		if !ok {
			return nil
		}
		if taken[found.permit] == nil {
			taken[found.permit] = map[int]bool{}
		}
		taken[found.permit][found.index] = true
		out = append(out, found)
	}
	return out
}

func (s *Service) findLocked(sessionID string, item *Item, fp string, taken map[*permit]map[int]bool) (match, bool) {
	for _, source := range []string{SourceBlocked, SourceDeclared} {
		for _, id := range s.order {
			p := s.byID[id]
			if p.SessionID != sessionID || p.Status != StatusApproved || p.deciding || p.Source != source {
				continue
			}
			for j := range p.Items {
				if p.Items[j].Used || taken[p][j] {
					continue
				}
				if (source == SourceBlocked && p.prints[j] == fp) || (source == SourceDeclared && declaredCovers(&p.Items[j].Item, item)) {
					return match{permit: p, index: j}, true
				}
			}
		}
	}
	return match{}, false
}

func (s *Service) declinedLocked(sessionID string, prints []string) *permit {
	for _, id := range s.order {
		p := s.byID[id]
		if p.SessionID != sessionID || p.Status != StatusDeclined {
			continue
		}
		for _, fp := range prints {
			if slices.Contains(p.prints, fp) {
				return p
			}
		}
	}
	return nil
}

func (s *Service) pendingLocked(sessionID, sha string) *permit {
	for _, id := range s.order {
		if p := s.byID[id]; p.SessionID == sessionID && p.Status == StatusPending && p.SHA256 == sha {
			return p
		}
	}
	return nil
}

func (s *Service) addLocked(sessionID, projectID, source string, items []Item, prints []string, sha string) (*permit, error) {
	pending := 0
	for _, p := range s.byID {
		if p.SessionID == sessionID && p.Status == StatusPending {
			pending++
		}
	}
	if pending >= maxPendingPerSession {
		return nil, apierr.TooManyRequests(codeFull, "This session already has 20 sends waiting for the developer")
	}
	if len(s.byID) >= maxPermits {
		return nil, apierr.TooManyRequests(codeFull, "Too many permits are kept now")
	}
	p := &permit{
		Permit: Permit{
			ID: newID(), SessionID: sessionID, ProjectID: projectID, Source: source,
			Status: StatusPending, SHA256: sha, CreatedAt: s.now(),
		},
		prints: prints,
	}
	for i := range items {
		p.Items = append(p.Items, PermitItem{Item: items[i]})
	}
	s.byID[p.ID] = p
	s.order = append(s.order, p.ID)
	return p, nil
}

func (s *Service) rememberLocked(key string, answer Check) {
	if len(s.answerKey) >= maxCheckAnswers {
		delete(s.answers, s.answerKey[0])
		s.answerKey = s.answerKey[1:]
	}
	s.answers[key] = answer
	s.answerKey = append(s.answerKey, key)
}

// pruneLocked forgets used and declined permits a day after they finished.
// Pending and approved permits stay until the daemon stops.
func (s *Service) pruneLocked() {
	now := s.now()
	kept := s.order[:0]
	for _, id := range s.order {
		p := s.byID[id]
		if (p.Status == StatusUsed || p.Status == StatusDeclined) && !p.deciding && now.Sub(p.finishedAt) > finishedKept {
			delete(s.byID, id)
			continue
		}
		kept = append(kept, id)
	}
	s.order = kept
}

func (s *Service) auditLater(ctx context.Context, action string, p *Permit) {
	if s.deps.Record == nil {
		return
	}
	event := auditEvent(s.now(), "lado", action, p, nil)
	if action == AuditDeclined {
		event.Actor = "human"
	}
	s.work.Add(1)
	go func() {
		defer s.work.Done()
		auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), auditTimeout)
		defer cancel()
		if err := s.deps.Record(auditCtx, nil, event); err != nil {
			s.log.Warn("lado send permit: audit event not recorded", "action", action, "permit", p.ID, "err", err)
		}
	}()
}

func (s *Service) wakeLater(ctx context.Context, sessionID, message string) {
	if s.deps.Messenger == nil {
		return
	}
	s.work.Add(1)
	go func() {
		defer s.work.Done()
		wakeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), wakeTimeout)
		defer cancel()
		if err := s.deps.Messenger.Send(wakeCtx, domain.SessionID(sessionID), message); err != nil {
			s.log.Warn("lado send permit: session not told", "session", sessionID, "err", err)
		}
	}()
}

func auditEvent(at time.Time, actor, action string, p *Permit, extra map[string]any) domain.LadoAuditEvent {
	kinds := make([]string, 0, len(p.Items))
	chars := make([]int, 0, len(p.Items))
	for i := range p.Items {
		kinds = append(kinds, p.Items[i].Kind)
		chars = append(chars, utf8.RuneCountInString(p.Items[i].Content))
	}
	payload := map[string]any{
		"permitId": p.ID, "sessionId": p.SessionID, "source": p.Source,
		"sha256": p.SHA256, "kinds": kinds, "chars": chars,
	}
	for key, value := range extra {
		payload[key] = value
	}
	encoded, _ := json.Marshal(payload)
	return domain.LadoAuditEvent{
		At: at.UTC(), Actor: actor, Action: action,
		SubjectKind: "send_permit", SubjectID: p.ID, Payload: encoded,
	}
}

func humanActor(proof *domain.LadoPresenceProof) string {
	if proof.Dev {
		return "human:dev-presence"
	}
	return "human"
}

func askAnswer(id string) Check {
	return Check{
		Decision: DecisionAsk, PermitID: id,
		Reason: reasonAskHead + id + "). Do not try another way; wait for the developer's next message.",
	}
}

func approvedMessage(p *Permit) string {
	if p.Source == SourceDeclared {
		return "LADO: the developer allowed the sends and refunds you asked for in permit " + p.ID +
			". Do each of them as you declared it, once. Anything else is still blocked."
	}
	return "LADO: the developer allowed the " + describe(p) + " that was blocked (permit " + p.ID +
		"). Do the same action again exactly as before, once; any change to the recipient or the content is blocked again."
}

func declinedMessage(p *Permit) string {
	return "LADO: the developer declined the " + describe(p) + " of permit " + p.ID +
		". Do not do it again and do not try another way."
}

func describe(p *Permit) string {
	if len(p.Items) != 1 {
		return "sends and refunds"
	}
	if p.Items[0].Kind == KindRefund {
		return "refund"
	}
	return "message send"
}

func snapshot(p *permit) Permit {
	out := p.Permit
	out.Items = slices.Clone(p.Items)
	return out
}

func checkItems(items []Item, declared bool) error {
	bad := func(message string) error { return apierr.Invalid(codeInvalidItems, message, nil) }
	if len(items) == 0 || len(items) > maxItems {
		return bad("items must hold 1 to 20 sends or refunds")
	}
	for i := range items {
		item := &items[i]
		switch {
		case item.Kind != KindMessage && item.Kind != KindRefund:
			return bad("kind must be message or refund")
		case item.Via != ViaBrowser && item.Via != ViaTool && item.Via != ViaCommand:
			return bad("via must be browser, tool or command")
		case clean(item.Place) == "":
			return bad("place is required")
		case len(item.Content) > maxContentBytes:
			return bad("content is too long")
		case len(item.Place) > maxFieldBytes || len(item.Page) > maxFieldBytes || len(item.To) > maxFieldBytes || len(item.Summary) > maxFieldBytes:
			return bad("place, page, to and summary must be short")
		case declared && clean(item.To) == "":
			return bad("a declared item needs to, the recipient it goes to")
		}
	}
	return nil
}

// fingerprint is the sha256 of what binds an item: kind, via, place, to,
// toKnown and content, with whitespace collapsed.
func fingerprint(item *Item) string {
	raw, _ := json.Marshal([]any{clean(item.Kind), clean(item.Via), clean(item.Place), clean(item.To), item.ToKnown, clean(item.Content)})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func fingerprints(items []Item) []string {
	out := make([]string, len(items))
	for i := range items {
		out[i] = fingerprint(&items[i])
	}
	return out
}

// requestHash is the sha256 an approval signs: the session and the items'
// fingerprints in order.
func requestHash(sessionID string, prints []string) string {
	raw, _ := json.Marshal(struct {
		SessionID string   `json:"sessionId"`
		Items     []string `json:"items"`
	}{sessionID, prints})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// declaredCovers says whether a declared item covers an observed one: the
// same kind and place, the declared recipient as a whole token of the observed
// recipient field (of the page only when that field was not read), every
// declared line equal to an observed line or its value, and every other
// observed line being the recipient field or exactly the page, its title or
// its address.
func declaredCovers(declared, observed *Item) bool {
	if declared.Kind != observed.Kind || !strings.EqualFold(clean(declared.Place), clean(observed.Place)) {
		return false
	}
	to := strings.ToLower(clean(declared.To))
	if to == "" {
		return false
	}
	if !hasToken(observed.To, to) && (observed.ToKnown || !hasToken(observed.Page, to)) {
		return false
	}
	got := lines(observed.Content)
	used := make([]bool, len(got))
	for _, want := range lines(declared.Content) {
		found := false
		for i, line := range got {
			if !used[i] && (line == want || lineValue(line) == want) {
				used[i], found = true, true
				break
			}
		}
		if !found {
			return false
		}
	}
	parts := pageParts(observed.Page)
	recipient := strings.ToLower(clean(observed.To))
	for i, line := range got {
		if used[i] {
			continue
		}
		value := strings.ToLower(lineValue(line))
		if observed.ToKnown && value == recipient {
			continue
		}
		if slices.Contains(parts, strings.ToLower(line)) || slices.Contains(parts, value) {
			continue
		}
		return false
	}
	return true
}

func hasToken(text, token string) bool {
	text = strings.ToLower(clean(text))
	for at := 0; ; {
		i := strings.Index(text[at:], token)
		if i < 0 {
			return false
		}
		start, end := at+i, at+i+len(token)
		if (start == 0 || tokenEdge(text[start-1])) && (end == len(text) || tokenEdge(text[end])) {
			return true
		}
		at = start + 1
	}
}

func tokenEdge(c byte) bool {
	return strings.IndexByte(" <>,;\"'", c) >= 0
}

func pageParts(page string) []string {
	var parts []string
	add := func(part string) {
		if part = strings.ToLower(clean(part)); part != "" && !slices.Contains(parts, part) {
			parts = append(parts, part)
		}
	}
	add(page)
	for _, line := range lines(page) {
		add(line)
		var title []string
		for _, field := range strings.Fields(line) {
			if !strings.Contains(field, "/") {
				title = append(title, field)
				continue
			}
			add(field)
			if u, err := url.Parse(field); err == nil && u.Host != "" {
				add(u.Path)
			}
		}
		add(strings.TrimRight(strings.Join(title, " "), " -|"))
	}
	return parts
}

func lines(content string) []string {
	var out []string
	for line := range strings.SplitSeq(content, "\n") {
		if line = clean(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

func lineValue(line string) string {
	if _, value, ok := strings.Cut(line, ": "); ok {
		return clean(value)
	}
	return line
}

func clean(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func newID() string {
	raw := make([]byte, 12)
	_, _ = rand.Read(raw)
	return "sendp_" + hex.EncodeToString(raw)
}

func errNotFound() error {
	return apierr.NotFound(codeNotFound, "Unknown send permit")
}
