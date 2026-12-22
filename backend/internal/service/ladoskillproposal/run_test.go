package ladoskillproposal

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// draftEntry is one proposal of a scripted draft reply.
type draftEntry map[string]any

// createDraft is a valid draft for the queue folder group.
func createDraft() draftEntry {
	return draftEntry{
		"group": "g1", "verdict": "propose", "skill": "queue-lanes", "title": "Write a skill for the queue lanes",
		"feature": "LADO queue", "reason": "Four merged tasks changed the queue and three notes explain it.",
		"outline": []string{"what a lane is", "how parts move"}, "cites": []string{"task:t1", "knowledge:k1"},
	}
}

// updateDraft is a valid draft for the queue-parts update group.
func updateDraft() draftEntry {
	return draftEntry{
		"group": "g1", "verdict": "propose", "skill": "queue-parts", "title": "Fix queue-parts",
		"feature": "queue parts", "reason": "Three notes say the lanes are wrong.",
		"outline": []string{"the number of lanes"}, "cites": []string{"note:1", "note:3"},
	}
}

func draftJSON(entries ...draftEntry) string {
	if entries == nil {
		entries = []draftEntry{}
	}
	data, _ := json.Marshal(map[string]any{"proposals": entries})
	return "```json\n" + string(data) + "\n```"
}

func keepAll(groups ...string) string {
	verdicts := []map[string]string{}
	for _, g := range groups {
		verdicts = append(verdicts, map[string]string{"group": g, "verdict": "keep", "reason": "sound"})
	}
	data, _ := json.Marshal(map[string]any{"verdicts": verdicts})
	return string(data)
}

const holdAll = `{"proposals":[{"group":"g1","verdict":"hold"}]}`

// queueSignals adds four merged tasks of the queue folder and three
// knowledge notes about it: one create group.
func (h *harness) queueSignals() {
	h.addQueueTasks("t", 4)
	h.addQueueKnowledge("k", 3)
}

// updateSignals adds three update notes of queue-parts from two tasks: one
// update group. The tasks have their issues.
func (h *harness) updateSignals() {
	h.addNote(1, domain.LadoSkillNoteUpdate, "queue-parts", "t1")
	h.addNote(2, domain.LadoSkillNoteUpdate, "queue-parts", "t1")
	h.addNote(3, domain.LadoSkillNoteUpdate, "Queue-Parts", "t2")
	h.store.putTask(domain.LadoTask{ID: "t1", ProjectID: testProject, IssueRef: "github:acme/demo#1"})
	h.store.putTask(domain.LadoTask{ID: "t2", ProjectID: testProject, IssueRef: "github:acme/demo#2"})
}

func TestDefaultOffCallsNoAgent(t *testing.T) {
	h := newHarness(t)
	h.queueSignals()
	h.runner.reply = draftThen(draftJSON(createDraft()), keepAll("g1"))
	view, err := h.svc.View(context.Background(), testProject)
	if err != nil {
		t.Fatal(err)
	}
	want := domain.DefaultLadoSkillProposalSettings(testProject)
	if !view.Supported || view.Settings != want || view.Settings.Enabled {
		t.Fatalf("view = %+v", view)
	}
	if view.Proposals == nil || view.Runs == nil {
		t.Fatalf("nil lists: %+v", view)
	}
	for range 3 {
		h.svc.tick(context.Background())
		h.clock.Add(25 * time.Hour)
	}
	if h.runner.calls() != 0 || len(h.store.allRuns()) != 0 {
		t.Fatalf("an off project ran: %d calls, %d runs", h.runner.calls(), len(h.store.allRuns()))
	}
}

func TestUnsupportedProject(t *testing.T) {
	h := newHarness(t)
	h.skills.known = false
	view, err := h.svc.View(context.Background(), testProject)
	if err != nil || view.Supported {
		t.Fatalf("view = %+v, %v", view, err)
	}
	if _, err := h.svc.RequestRun(context.Background(), testProject); !errors.Is(err, domain.ErrLadoSkillProposalUnsupported) {
		t.Fatalf("RequestRun = %v", err)
	}
	h.enable(nil)
	h.svc.tick(context.Background())
	if len(h.store.allRuns()) != 0 {
		t.Fatal("an unsupported project ran")
	}
}

func TestSetSettings(t *testing.T) {
	h := newHarness(t)
	s := domain.DefaultLadoSkillProposalSettings(testProject)
	s.Enabled, s.MinTasks = true, 5
	got, err := h.svc.SetSettings(context.Background(), s)
	if err != nil || got.UpdatedAt != testStart || !got.Enabled {
		t.Fatalf("SetSettings = %+v, %v", got, err)
	}
	select {
	case <-h.svc.kick:
	default:
		t.Fatal("turning on did not wake the loop")
	}
	s.MinTasks = 1
	if _, err := h.svc.SetSettings(context.Background(), s); !errors.Is(err, domain.ErrLadoSkillProposalSettings) {
		t.Fatalf("invalid settings = %v", err)
	}
	if h.store.settings[testProject].MinTasks != 5 {
		t.Fatal("invalid settings stored")
	}
}

func TestScheduledRunBelowThresholdCallsNoAgent(t *testing.T) {
	h := newHarness(t)
	h.enable(nil)
	h.addQueueTasks("t", 4)
	h.addQueueKnowledge("k", 2)
	h.runner.reply = draftThen(draftJSON(createDraft()), keepAll("g1"))
	h.svc.tick(context.Background())
	run := h.lastRun(t)
	if run.State != domain.LadoSkillProposalRunNothingToDo || run.Reason != domain.LadoSkillProposalReasonBelowThreshold || run.Calls != 0 {
		t.Fatalf("run = %+v", run)
	}
	if h.runner.calls() != 0 {
		t.Fatalf("calls = %d", h.runner.calls())
	}
}

func TestScheduledRunSkipsTheSameSignals(t *testing.T) {
	h := newHarness(t)
	h.enable(nil)
	h.queueSignals()
	h.runner.reply = draftThen(holdAll, keepAll())
	h.svc.tick(context.Background())
	first := h.lastRun(t)
	if first.State != domain.LadoSkillProposalRunDone || first.Calls != 1 || first.SignalsSHA256 == "" || first.Groups != 1 {
		t.Fatalf("first run = %+v", first)
	}
	// Not due yet: no run.
	h.clock.Add(time.Hour)
	h.svc.tick(context.Background())
	if n := len(h.store.allRuns()); n != 1 {
		t.Fatalf("runs = %d before the interval", n)
	}
	// Due, the same signals: no call.
	h.clock.Add(24 * time.Hour)
	h.svc.tick(context.Background())
	second := h.lastRun(t)
	if second.ID == first.ID || second.Reason != domain.LadoSkillProposalReasonNoNewSignals || second.Calls != 0 {
		t.Fatalf("second run = %+v", second)
	}
	if h.runner.calls() != 1 {
		t.Fatalf("calls = %d", h.runner.calls())
	}
	// A new signal: the agent judges again.
	h.addMerged("t5", time.Hour, queueFolder+"/x.go")
	h.clock.Add(25 * time.Hour)
	h.svc.tick(context.Background())
	if third := h.lastRun(t); third.Calls != 1 || third.SignalsSHA256 == first.SignalsSHA256 {
		t.Fatalf("third run = %+v", third)
	}
	// A run by hand judges the same signals again.
	if run := h.runNow(t); run.Calls != 1 || run.Trigger != domain.LadoSkillProposalRunManual {
		t.Fatalf("manual run = %+v", run)
	}
	if h.runner.calls() != 3 {
		t.Fatalf("calls = %d", h.runner.calls())
	}
}

func TestRunProposesAndNotifiesOnce(t *testing.T) {
	h := newHarness(t)
	h.queueSignals()
	h.runner.reply = draftThen(draftJSON(createDraft()), keepAll("g1"))
	run := h.runNow(t)
	if run.State != domain.LadoSkillProposalRunDone || run.Calls != 2 || run.Proposed != 1 || run.FinishedAt.IsZero() {
		t.Fatalf("run = %+v", run)
	}
	proposals := h.store.allProposals()
	if len(proposals) != 1 {
		t.Fatalf("proposals = %+v", proposals)
	}
	p := proposals[0]
	if p.State != domain.LadoSkillProposalPending || p.Kind != domain.LadoSkillProposalCreate || p.Skill != "queue-lanes" ||
		p.TargetKey != "create:"+queueFolder || p.RunID != run.ID || p.CreatedAt != testStart || p.ProjectID != testProject {
		t.Fatalf("proposal = %+v", p)
	}
	if len(p.Signals) != 7 || len(p.Evidence) != 2 || p.Evidence[0].Key() != "task:t1" || len(p.Folders) != 1 {
		t.Fatalf("signals = %+v, evidence = %+v", p.Signals, p.Evidence)
	}
	draft, critique := h.runner.prompt(0), h.runner.prompt(1)
	for _, want := range []string{`"g1"`, "task:t1", "knowledge:k3", "queue-parts", "Korean"} {
		if !strings.Contains(draft, want) {
			t.Errorf("draft prompt lacks %q", want)
		}
	}
	if !strings.Contains(critique, "queue-lanes") || strings.Contains(critique, "knowledge:k3") {
		t.Errorf("critique prompt shows other than the cited signals:\n%s", critique)
	}
	if h.store.noticeCount() != 1 || h.store.notices[0].Key != noticeKeyPrefix+string(run.ID) || h.store.notices[0].ProjectID != testProject {
		t.Fatalf("notices = %+v", h.store.notices)
	}
	// The pending proposal holds its target: the next run calls nothing.
	again := h.runNow(t)
	if again.Reason != domain.LadoSkillProposalReasonAllHeld || again.Calls != 0 || h.runner.calls() != 2 || h.store.noticeCount() != 1 {
		t.Fatalf("second run = %+v, calls %d", again, h.runner.calls())
	}
	if h.tasks.createCount() != 0 {
		t.Fatal("a run filed an issue")
	}
}

func TestRunCaps(t *testing.T) {
	h := newHarness(t)
	h.skills.names = append(h.skills.names, "ops-guide")
	h.enable(func(s *domain.LadoSkillProposalSettings) { s.MaxProposals = 1 })
	id := int64(0)
	for _, skill := range []string{"queue-parts", "Review-Loop", "ops-guide"} {
		for _, task := range []string{"t1", "t2", "t3"} {
			id++
			h.addNote(id, domain.LadoSkillNoteUpdate, skill, task)
		}
	}
	entry := func(group, skill string, note int) draftEntry {
		return draftEntry{
			"group": group, "verdict": "propose", "skill": skill, "title": "Fix " + skill, "feature": skill,
			"reason": "notes", "outline": []string{"x"}, "cites": []string{"note:" + strconv.Itoa(note)},
		}
	}
	h.runner.reply = draftThen(draftJSON(entry("g1", "Review-Loop", 4), entry("g2", "ops-guide", 7), entry("g3", "queue-parts", 1)), keepAll("g1", "g2", "g3"))
	// Groups of the same strength go by target: update:Review-Loop,
	// update:ops-guide, update:queue-parts.
	run := h.runNow(t)
	if run.Calls != 2 || run.Proposed != 1 || run.Groups != 3 {
		t.Fatalf("run = %+v", run)
	}
	if n := len(h.store.allProposals()); n != 1 {
		t.Fatalf("proposals = %d", n)
	}
	// Twice maxProposals groups go to the agent.
	draft := h.runner.prompt(0)
	if !strings.Contains(draft, `"g2"`) || strings.Contains(draft, `"g3"`) {
		t.Fatalf("draft prompt groups:\n%s", draft)
	}
	if !strings.Contains(draft, "Propose at most 1 groups") {
		t.Fatal("the prompt lacks maxProposals")
	}
}

func TestRunInputLimit(t *testing.T) {
	h := newHarness(t)
	h.enable(func(s *domain.LadoSkillProposalSettings) { s.MaxInputKiB = domain.LadoSkillProposalMaxInputKiBMin })
	for i := 1; i <= 120; i++ {
		h.addMerged("t"+strconv.Itoa(i), time.Duration(i)*time.Minute, queueFolder+"/x.go", "frontend/src/u"+strconv.Itoa(i)+"/y.ts")
		h.store.prs[i-1].Title = strings.Repeat("long title ", 30)
	}
	h.addQueueKnowledge("k", 3)
	for i := 1; i <= 120; i++ {
		h.addMerged("u"+strconv.Itoa(i), time.Duration(i)*time.Minute, "frontend/src/other"+strconv.Itoa(i)+"/y.ts")
	}
	h.runner.reply = draftThen(holdAll, keepAll())
	run := h.runNow(t)
	if run.State != domain.LadoSkillProposalRunDone || run.Calls != 1 {
		t.Fatalf("run = %+v", run)
	}
	// The groups part of the prompt keeps within the limit.
	draft := h.runner.prompt(0)
	if i := strings.Index(draft, "GROUPS"); i < 0 || len(draft[i:]) > domain.LadoSkillProposalMaxInputKiBMin*1024+200 {
		t.Fatalf("groups block is %d bytes", len(draft[i:]))
	}
}

func TestDailyLimit(t *testing.T) {
	h := newHarness(t)
	h.enable(func(s *domain.LadoSkillProposalSettings) {
		s.MaxRunsPerDay = 1
		s.IntervalHours = domain.LadoSkillProposalIntervalHoursMin
	})
	h.runner.reply = draftThen(holdAll, keepAll())
	// A run that called no agent does not count.
	if run := h.runNow(t); run.Calls != 0 {
		t.Fatalf("run = %+v", run)
	}
	h.queueSignals()
	if run := h.runNow(t); run.Calls != 1 {
		t.Fatalf("run = %+v", run)
	}
	if _, err := h.svc.RequestRun(context.Background(), testProject); !errors.Is(err, domain.ErrLadoSkillProposalDailyLimit) {
		t.Fatalf("third run = %v", err)
	}
	h.addMerged("t9", time.Hour, queueFolder+"/x.go")
	h.clock.Add(7 * time.Hour)
	runs := len(h.store.allRuns())
	h.svc.tick(context.Background())
	if len(h.store.allRuns()) != runs || h.runner.calls() != 1 {
		t.Fatalf("a scheduled run passed the daily limit")
	}
	h.clock.Add(18 * time.Hour)
	h.svc.tick(context.Background())
	if h.runner.calls() != 2 {
		t.Fatalf("calls = %d after a day", h.runner.calls())
	}
}

func TestRunKeepsTheNewestExecutions(t *testing.T) {
	h := newHarness(t)
	for i := 1; i <= domain.LadoSkillProposalExecutionMax+1; i++ {
		h.addMerged("e"+strconv.Itoa(i), time.Duration(i)*time.Minute, queueFolder+"/x.go")
	}
	run := h.runNow(t)
	if !run.Truncated {
		t.Fatalf("run = %+v", run)
	}
	if h.store.execLimit != domain.LadoSkillProposalExecutionMax+1 {
		t.Fatalf("limit = %d", h.store.execLimit)
	}
	oldest := domain.LadoPlanRevisionID("rev-e" + strconv.Itoa(domain.LadoSkillProposalExecutionMax+1))
	if h.plans.read[oldest] != 0 || h.plans.read["rev-e500"] != 1 {
		t.Fatalf("plans read: oldest %d, 500th %d", h.plans.read[oldest], h.plans.read["rev-e500"])
	}
	// Exactly 500 is not truncated.
	h2 := newHarness(t)
	for i := 1; i <= domain.LadoSkillProposalExecutionMax; i++ {
		h2.addMerged("e"+strconv.Itoa(i), time.Duration(i)*time.Minute, queueFolder+"/x.go")
	}
	if run := h2.runNow(t); run.Truncated {
		t.Fatalf("run = %+v", run)
	}
}

func TestRunRefusesBadDrafts(t *testing.T) {
	secretText := "use ghp_" + "Lado0123456789abcdefghijklmnopqrstuv"
	with := func(base func() draftEntry, key string, value any) draftEntry {
		e := base()
		e[key] = value
		return e
	}
	long := strings.Repeat("x", domain.LadoSkillProposalTitleMax+1)
	cases := []struct {
		name   string
		update bool
		entry  draftEntry
		// takenName is the skill of another pending create proposal.
		takenName string
	}{
		{name: "create of an existing skill", entry: with(createDraft, "skill", "queue-parts")},
		{name: "create of a name another pending proposal holds", entry: createDraft(), takenName: "queue-lanes"},
		{name: "create of a name not in kebab case", entry: with(createDraft, "skill", "Queue Lanes")},
		{name: "cite outside the group", entry: with(createDraft, "cites", []string{"task:t1", "task:zzz"})},
		{name: "create with one cite", entry: with(createDraft, "cites", []string{"task:t1"})},
		{name: "secret in the reason", entry: with(createDraft, "reason", secretText)},
		{name: "secret in the outline", entry: with(createDraft, "outline", []string{secretText})},
		{name: "title too long", entry: with(createDraft, "title", long)},
		{name: "no outline", entry: with(createDraft, "outline", []string{})},
		{name: "too long an outline", entry: with(createDraft, "outline", strings.Split(strings.Repeat("a,", 13)[:25], ","))},
		{name: "hold", entry: with(createDraft, "verdict", "hold")},
		{name: "group it was not sent", entry: with(createDraft, "group", "g9")},
		{name: "update of another skill", update: true, entry: with(updateDraft, "skill", "review-loop")},
		{name: "update citing no note", update: true, entry: with(updateDraft, "cites", []string{})},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			if tc.update {
				h.updateSignals()
			} else {
				h.queueSignals()
			}
			if tc.takenName != "" {
				h.store.insertProposal(domain.LadoSkillProposal{
					ID: "other", ProjectID: testProject, Kind: domain.LadoSkillProposalCreate, State: domain.LadoSkillProposalPending,
					TargetKey: "create:frontend/src/elsewhere", Skill: tc.takenName, Folders: []string{"frontend/src/elsewhere"},
				})
			}
			h.runner.reply = draftThen(draftJSON(tc.entry), keepAll("g1"))
			run := h.runNow(t)
			if run.State != domain.LadoSkillProposalRunDone || run.Proposed != 0 || run.Calls != 1 {
				t.Fatalf("run = %+v", run)
			}
			if n := len(h.store.allProposals()); n != 1 && tc.takenName != "" || n != 0 && tc.takenName == "" {
				t.Fatalf("proposals = %d", n)
			}
		})
	}
	// The valid drafts the cases change pass.
	for name, setup := range map[string]func(*harness) draftEntry{
		"create": func(h *harness) draftEntry { h.queueSignals(); return createDraft() },
		"update": func(h *harness) draftEntry { h.updateSignals(); return with(updateDraft, "skill", "QUEUE-PARTS") },
	} {
		t.Run("valid "+name, func(t *testing.T) {
			h := newHarness(t)
			entry := setup(h)
			h.runner.reply = draftThen(draftJSON(entry), keepAll("g1"))
			if run := h.runNow(t); run.Proposed != 1 {
				t.Fatalf("run = %+v", run)
			}
			if p := h.store.allProposals()[0]; name == "update" && p.Skill != "queue-parts" {
				t.Fatalf("skill = %q", p.Skill)
			}
		})
	}
}

func TestRunStoresOnlyWhatTheCritiqueKeeps(t *testing.T) {
	h := newHarness(t)
	h.queueSignals()
	h.runner.reply = draftThen(draftJSON(createDraft()), `{"verdicts":[{"group":"g1","verdict":"drop","reason":"too broad"},{"group":"g1","verdict":"keep"}]}`)
	run := h.runNow(t)
	if run.State != domain.LadoSkillProposalRunDone || run.Calls != 2 || run.Proposed != 0 || len(h.store.allProposals()) != 0 {
		t.Fatalf("run = %+v", run)
	}
	if h.store.noticeCount() != 0 {
		t.Fatal("a notice without a proposal")
	}
}

func TestRunFailures(t *testing.T) {
	t.Run("agent unsupported", func(t *testing.T) {
		h := newHarness(t)
		h.queueSignals()
		h.agent.harness = domain.HarnessAider
		run := h.runNow(t)
		if run.State != domain.LadoSkillProposalRunFailed || run.Reason != domain.LadoSkillProposalReasonAgentUnsupported || run.Calls != 0 {
			t.Fatalf("run = %+v", run)
		}
	})
	t.Run("unreadable reply", func(t *testing.T) {
		h := newHarness(t)
		h.enable(nil)
		h.queueSignals()
		h.runner.reply = draftThen("I think so.", keepAll())
		run := h.runNow(t)
		if run.State != domain.LadoSkillProposalRunFailed || run.Calls != 1 || !strings.Contains(run.Reason, "JSON") {
			t.Fatalf("run = %+v", run)
		}
		// A failed run is not a judgment: the schedule judges the signals.
		h.clock.Add(25 * time.Hour)
		h.runner.reply = draftThen(holdAll, keepAll())
		h.svc.tick(context.Background())
		if last := h.lastRun(t); last.State != domain.LadoSkillProposalRunDone || last.Calls != 1 {
			t.Fatalf("scheduled run = %+v", last)
		}
	})
	t.Run("agent error", func(t *testing.T) {
		h := newHarness(t)
		h.queueSignals()
		h.runner.reply = func(int, string) (string, error) { return "", errors.New("model is down") }
		run := h.runNow(t)
		if run.State != domain.LadoSkillProposalRunFailed || !strings.Contains(run.Reason, "model is down") {
			t.Fatalf("run = %+v", run)
		}
	})
}

func TestRejectedProposalComesBackOnlyWithNewSignals(t *testing.T) {
	h := newHarness(t)
	h.queueSignals()
	h.runner.reply = draftThen(draftJSON(createDraft()), keepAll("g1"))
	h.runNow(t)
	p := h.store.allProposals()[0]
	if _, err := h.svc.Reject(context.Background(), testProject, p.ID, "  not now "); err != nil {
		t.Fatal(err)
	}
	if got := h.store.proposal(t, p.ID); got.RejectReason != "not now" || got.DecidedBy != actorDeveloper {
		t.Fatalf("rejected = %+v", got)
	}
	// The same signals: below the thresholds.
	if run := h.runNow(t); run.Reason != domain.LadoSkillProposalReasonBelowThreshold || run.Calls != 0 {
		t.Fatalf("run = %+v", run)
	}
	// New signals alone reach them.
	for i := 1; i <= 4; i++ {
		h.addMerged("n"+strconv.Itoa(i), time.Duration(i)*time.Minute, queueFolder+"/y.go")
	}
	for i := 1; i <= 8; i++ {
		h.addMerged("u"+strconv.Itoa(i), time.Duration(i)*time.Minute, "frontend/src/u"+strconv.Itoa(i)+"/z.ts")
	}
	h.addQueueKnowledge("m", 3)
	next := createDraft()
	next["skill"], next["cites"] = "queue-lanes-two", []string{"task:n1", "knowledge:m1"}
	h.runner.reply = draftThen(draftJSON(next), keepAll("g1"))
	run := h.runNow(t)
	if run.Proposed != 1 {
		t.Fatalf("run = %+v", run)
	}
	draft := h.runner.prompt(h.runner.calls() - 2)
	if strings.Contains(draft, `"task:t1"`) || strings.Contains(draft, `"knowledge:k1"`) || !strings.Contains(draft, `"task:n1"`) {
		t.Fatalf("the used signals went to the agent again:\n%s", draft)
	}
}

func TestViewOrder(t *testing.T) {
	h := newHarness(t)
	add := func(id string, state domain.LadoSkillProposalState, created, decided time.Duration) {
		p := domain.LadoSkillProposal{ID: domain.LadoSkillProposalID(id), ProjectID: testProject, State: state, TargetKey: id,
			CreatedAt: testStart.Add(created)}
		if decided != 0 {
			p.DecidedAt = testStart.Add(decided)
		}
		h.store.insertProposal(p)
	}
	add("rejected-old", domain.LadoSkillProposalRejected, 0, time.Hour)
	add("pending-old", domain.LadoSkillProposalPending, 0, 0)
	add("approved-new", domain.LadoSkillProposalApproved, 0, 2*time.Hour)
	add("pending-new", domain.LadoSkillProposalPending, time.Minute, 0)
	view, err := h.svc.View(context.Background(), testProject)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, p := range view.Proposals {
		ids = append(ids, string(p.ID))
	}
	if strings.Join(ids, ",") != "pending-new,pending-old,approved-new,rejected-old" {
		t.Fatalf("order = %v", ids)
	}
	for i := range domain.LadoSkillProposalViewProposals + 5 {
		add("many-"+strconv.Itoa(i), domain.LadoSkillProposalStale, 0, time.Minute)
	}
	if view, _ := h.svc.View(context.Background(), testProject); len(view.Proposals) != domain.LadoSkillProposalViewProposals {
		t.Fatalf("proposals = %d", len(view.Proposals))
	}
}

// An approval whose filing did not finish, or whose task is open, holds its
// target: a run leaves that group out until the task closes.
func TestApprovedProposalHoldsItsTarget(t *testing.T) {
	for _, filing := range []domain.LadoSkillProposalFilingState{domain.LadoSkillProposalFiled, domain.LadoSkillProposalInterrupted} {
		t.Run(string(filing), func(t *testing.T) {
			h := newHarness(t)
			h.updateSignals()
			h.store.putTask(domain.LadoTask{ID: "held", ProjectID: testProject, IssueRef: "github:acme/demo#9"})
			h.store.insertProposal(domain.LadoSkillProposal{
				ID: "approved", ProjectID: testProject, Kind: domain.LadoSkillProposalUpdate,
				State: domain.LadoSkillProposalApproved, FilingState: filing, TaskID: "held",
				TargetKey: domain.LadoSkillProposalTargetUpdate + "queue-parts", Skill: "queue-parts",
				CreatedAt: testStart.Add(-time.Hour), PlanRequestedAt: testStart,
			})
			h.runner.reply = draftThen(draftJSON(updateDraft()), keepAll("g1"))
			if run := h.runNow(t); run.Calls != 0 || run.State != domain.LadoSkillProposalRunNothingToDo || run.Reason != domain.LadoSkillProposalReasonAllHeld {
				t.Fatalf("run = %+v, want the held group left out without a call", run)
			}
			if filing != domain.LadoSkillProposalFiled {
				return
			}
			task, _, _ := h.store.LadoTask(context.Background(), "held")
			task.CancelledAt = testStart
			h.store.putTask(task)
			h.clock.Add(time.Minute)
			if run := h.runNow(t); run.Calls != 2 || run.Proposed != 1 {
				t.Fatalf("run after the task closed = %+v, want one proposal", run)
			}
		})
	}
}
