package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

const (
	messagesTurnIndex   = "idx_conversation_messages_turn_lineage"
	activitiesTurnIndex = "idx_conversation_activities_turn_lineage"
)

// turnQueryPlan says what the plan of one query that looks at messages or
// activities by turn must be.
type turnQueryPlan struct {
	// searches maps a table, as its plan names it (its alias when it has one),
	// to the turn index that table must be searched with.
	searches map[string]string
	// exempt, when set, is why the plan is not checked at all.
	exempt string
}

var (
	// lineageSearch is the EXISTS that decides whether a turn of an inherited
	// branch is visible. It runs once per turn, so a scan here is what made
	// reading a long conversation slower than the reconnect limit (#109).
	lineageSearch = turnQueryPlan{searches: map[string]string{
		"lineage_message":  messagesTurnIndex,
		"lineage_activity": activitiesTurnIndex,
	}}
	// noScan allows any index: a conversation, kind or sequence index is as good
	// as the turn index there, or better.
	noScan = turnQueryPlan{}
)

// turnQueryPlans has one entry for every query in turnQueryFiles that names
// conversation_messages or conversation_activities together with turn_id. A new
// query must be added here: searching a turn index, without a scan, or exempt
// with a reason.
var turnQueryPlans = map[string]turnQueryPlan{
	"SelectConversationTurns":                lineageSearch,
	"SelectLatestConversationTurn":           lineageSearch,
	"SelectConversationTurnsPage":            lineageSearch,
	"ListVisibleRunningTurnsForConversation": lineageSearch,
	"ListFailedLatestTurns":                  lineageSearch,
	"SelectLatestSettledConversationTurn":    lineageSearch,
	"SelectLatestAutoResumeConversationTurn": lineageSearch,
	"SelectConversationQueueHoldTurn": {searches: map[string]string{
		"lineage_message": messagesTurnIndex,
	}},

	"AttachLegacyCompactionsToRollbackAnchor": {searches: map[string]string{
		"conversation_messages":   messagesTurnIndex,
		"conversation_activities": activitiesTurnIndex,
	}},
	"FailOrphanedConversationActivities": {searches: map[string]string{
		"conversation_activities": activitiesTurnIndex,
	}},
	"SettleStreamingConversationMessagesForTurn": {searches: map[string]string{
		"conversation_messages": messagesTurnIndex,
	}},
	"SettleRunningConversationActivitiesForTurn": {searches: map[string]string{
		"conversation_activities": activitiesTurnIndex,
	}},
	// Compactions without a turn are settled too, so it reads the conversation's
	// rows once, by the conversation index.
	"SettleStrandedConversationActivities": noScan,
	"ListSubagentOutcomes": {searches: map[string]string{
		"asked": messagesTurnIndex,
		"said":  messagesTurnIndex,
	}},
	"RetireRolledBackMessageProviderItems":  noScan,
	"RetireRolledBackActivityProviderItems": noScan,
	"HasDispatchedConversationTurn":         lineageSearch,
	"SelectConversationSteerRetryInputs": {searches: map[string]string{
		"conversation_activities": activitiesTurnIndex,
	}},
	"SelectAssistantMessageTextsForTurn": {searches: map[string]string{
		"conversation_messages": messagesTurnIndex,
	}},
	"SelectConversationEarliestTurnPrompt": {searches: map[string]string{
		"conversation_messages": messagesTurnIndex,
	}},
	"SelectQueuedConversationBatch": {searches: map[string]string{
		"conversation_messages": messagesTurnIndex,
	}},
	"SelectConversationProviderInputContent": {searches: map[string]string{
		"conversation_messages": messagesTurnIndex,
	}},
	"HoldConversationQueueForTurn": {searches: map[string]string{
		"conversation_messages": messagesTurnIndex,
	}},
	"SelectSupersededArmedEventTurn": {searches: map[string]string{
		"m": messagesTurnIndex,
	}},

	// Leaving out what a rollback discarded.
	"SelectConversationMessages":       noScan,
	"SelectConversationMessagesPage":   noScan,
	"SelectConversationActivities":     noScan,
	"SelectConversationActivitiesPage": noScan,

	// Settling requests and activities.
	"FailRolledBackConversationApprovals":       noScan,
	"RecomputeConversationCompactedAt":          noScan,
	"FailPendingConversationRequestsForSession": noScan,
	"FailPendingReviewRequests":                 noScan,
	"FailOrphanedReviewActivities":              noScan,
	"FinalizeConversationPlanActivity":          noScan,

	// Finding the message or the branch of a turn.
	"SelectConversationEditAnchor":                       noScan,
	"SelectConversationNativeForkAvailableAfterSequence": noScan,
	"SelectFirstHumanTurnOnBranch":                       noScan,
	"SelectQueuedConversationMessage":                    noScan,
	"UpdateQueuedConversationMessageText":                noScan,
	"SelectNextQueuedConversationTurn":                   noScan,
	"SelectReservedConversationTurnForPromotion":         noScan,
	"SelectConversationUserMessageByTurn":                noScan,
	"SelectRetryableConversationPrompt":                  noScan,
	"SelectCompletedEditReplacement":                     noScan,
	"LatestVisibleUserTurnSettled":                       noScan,
	"FailUnsubmittedReviewBatchForChatTurn":              noScan,
	"SelectReviewNoticeChatDelivery":                     noScan,
	"SelectConversationPromptOrigins":                    noScan,
	"AppendConversationMessageDelta":                     noScan,
	"ListConversationBatchedTurnsInRange":                noScan,
	"SelectSpanningPlanCopiesOnActivePath":               noScan,
	"FailDetachedSubagentActivities":                     noScan,

	// Moving one conversation into another.
	"MoveConversationTurns":      noScan,
	"MoveConversationMessages":   noScan,
	"MoveConversationActivities": noScan,

	// Moving a turn that was never dispatched to another branch.
	"MoveUndispatchedTurnMessagesToBranch":   noScan,
	"MoveUndispatchedTurnActivitiesToBranch": noScan,

	"SetQueuedComposerSwitch": {searches: map[string]string{
		"m": messagesTurnIndex,
	}},
	"SelectTurnLeadUserMessage": {searches: map[string]string{
		"m": messagesTurnIndex,
	}},
	"TurnAsksUser": {searches: map[string]string{
		"conversation_activities": activitiesTurnIndex,
	}},
	"SelectTurnFirstUserSteerSequence": {searches: map[string]string{
		"conversation_activities": activitiesTurnIndex,
	}},
	"SelectPromotedTurnSteer": noScan,
	"SelectTurnAssistantTextsAfter": {searches: map[string]string{
		"conversation_messages": messagesTurnIndex,
	}},
	"SelectTurnUserSteers": {searches: map[string]string{
		"conversation_activities": activitiesTurnIndex,
	}},
	"SelectTurnLastUserSteerSequence": {searches: map[string]string{
		"conversation_activities": activitiesTurnIndex,
	}},
	"SelectTurnReplyTimes": {searches: map[string]string{
		"conversation_messages": messagesTurnIndex,
	}},
	"SelectTurnLastAssistantText": {searches: map[string]string{
		"conversation_messages": messagesTurnIndex,
	}},
	"SelectFinalAssistantTextsForTurn": {searches: map[string]string{
		"message":  messagesTurnIndex,
		"activity": activitiesTurnIndex,
	}},
	"SelectTurnToolTimes": {searches: map[string]string{
		"conversation_activities": activitiesTurnIndex,
	}},
	"ReleaseHeldConversationSteers": {searches: map[string]string{
		"conversation_activities": activitiesTurnIndex,
	}},
	"ListTurnsWithHeldSteers": {searches: map[string]string{
		"steer": activitiesTurnIndex,
	}},

	"InsertConversationMessage":  {exempt: "inserts one row and looks nothing up"},
	"InsertConversationActivity": {exempt: "inserts one row and looks nothing up"},
}

var turnQueryFiles = []string{"conversations.sql", "review.sql"}

var (
	turnQueryNameLine = regexp.MustCompile(`(?m)^-- name: (\w+) :\w+[ \t\r]*$`)
	sqlComment        = regexp.MustCompile(`(?m)--.*$`)
	sqlcEmbed         = regexp.MustCompile(`sqlc\.embed\((\w+)\)`)
	sqlcArgument      = regexp.MustCompile(`sqlc\.n?arg\((\w+)\)`)
	// sqlcSlice stands for a list of values; one bound value plans the same
	// search.
	sqlcSlice      = regexp.MustCompile(`sqlc\.slice\('?(\w+)'?\)`)
	namedParameter = regexp.MustCompile(`@(\w+)`)
	turnColumn     = regexp.MustCompile(`\bturn_id\b`)
	// timelineTable also captures the word after the table, which is the alias
	// when there is one. A keyword captured there names no table in any plan.
	timelineTable = regexp.MustCompile(`\b(conversation_(?:messages|activities))\b(?:\s+(?:AS\s+)?(\w+))?`)
	planNode      = regexp.MustCompile(`^(SCAN|SEARCH) (\w+)(.*)$`)
)

// readTurnQueries returns, by name, every query of turnQueryFiles that names a
// timeline table together with turn_id, without its comments. It reads the
// sources sqlc compiles, so the checks below follow the queries as they change.
func readTurnQueries(t *testing.T) map[string]string {
	t.Helper()
	queries := map[string]string{}
	for _, file := range turnQueryFiles {
		raw, err := os.ReadFile(filepath.Join("..", "queries", file))
		if err != nil {
			t.Fatalf("read queries: %v", err)
		}
		source := string(raw)
		names := turnQueryNameLine.FindAllStringSubmatchIndex(source, -1)
		if len(names) == 0 {
			t.Fatalf("%s holds no named query", file)
		}
		for i, name := range names {
			end := len(source)
			if i+1 < len(names) {
				end = names[i+1][0]
			}
			query := strings.TrimSpace(sqlComment.ReplaceAllString(source[name[1]:end], ""))
			if timelineTable.MatchString(query) && turnColumn.MatchString(query) {
				queries[source[name[2]:name[3]]] = query
			}
		}
	}
	return queries
}

// explainQuery returns the plan of a query as sqlc sources write it.
func explainQuery(t *testing.T, db *sql.DB, name, query string) []string {
	t.Helper()
	query = sqlcEmbed.ReplaceAllString(query, "$1.*")
	query = sqlcArgument.ReplaceAllString(query, "@$1")
	query = sqlcSlice.ReplaceAllString(query, "@$1")
	if strings.Contains(query, "sqlc.") {
		t.Fatalf("%s uses a sqlc function this test does not translate:\n%s", name, query)
	}
	var args []any
	bound := map[string]bool{}
	for _, parameter := range namedParameter.FindAllStringSubmatch(query, -1) {
		if !bound[parameter[1]] {
			bound[parameter[1]] = true
			args = append(args, sql.Named(parameter[1], nil))
		}
	}
	for range strings.Count(query, "?") {
		args = append(args, nil)
	}
	rows, err := db.Query("EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatalf("explain %s: %v", name, err)
	}
	defer func() { _ = rows.Close() }()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatalf("read plan of %s: %v", name, err)
		}
		plan = append(plan, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read plan of %s: %v", name, err)
	}
	if len(plan) == 0 {
		t.Fatalf("%s has no plan", name)
	}
	return plan
}

// turnPlanProblems lists how a plan breaks what the query must do. Scans of
// other tables, such as the small active_path, are fine.
func turnPlanProblems(query string, plan []string, want turnQueryPlan) []string {
	timelineNames := map[string]bool{}
	for _, table := range timelineTable.FindAllStringSubmatch(query, -1) {
		timelineNames[table[1]] = true
		timelineNames[table[2]] = true
	}
	var problems []string
	searched := map[string]bool{}
	for _, detail := range plan {
		node := planNode.FindStringSubmatch(detail)
		if node == nil || !timelineNames[node[2]] {
			continue
		}
		kind, table, access := node[1], node[2], node[3]
		// An automatic index is a scan too: it reads the whole table to build one.
		if kind == "SCAN" || strings.Contains(access, "AUTOMATIC") {
			problems = append(problems, "reads the whole table: "+detail)
			continue
		}
		if index := want.searches[table]; index != "" && strings.Contains(access, " INDEX "+index+" (turn_id=?") {
			searched[table] = true
		}
	}
	for table, index := range want.searches {
		if !searched[table] {
			problems = append(problems, fmt.Sprintf("does not search %s with %s", table, index))
		}
	}
	slices.Sort(problems)
	return problems
}

// openRawDatabase opens the store's file directly, for schema and bulk changes
// the store does not offer.
func openRawDatabase(t *testing.T, dataDir string) *sql.DB {
	t.Helper()
	file := url.URL{Path: filepath.Join(dataDir, "ao.db")}
	db, err := sql.Open("sqlite", "file:"+file.EscapedPath()+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)")
	if err != nil {
		t.Fatalf("open raw database: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func openQueryPlanDatabase(t *testing.T) *sql.DB {
	t.Helper()
	dataDir := t.TempDir()
	sqlitetest.MustOpenAt(t, dataDir)
	return openRawDatabase(t, dataDir)
}

func TestConversationTurnQueriesAreAllClassified(t *testing.T) {
	queries := readTurnQueries(t)
	for name := range queries {
		if _, ok := turnQueryPlans[name]; !ok {
			t.Errorf("query %s reads messages or activities together with turn_id but is not in turnQueryPlans: say which turn index it must search, that it must not scan, or why it is exempt", name)
		}
	}
	for name, want := range turnQueryPlans {
		if _, ok := queries[name]; !ok {
			t.Errorf("turnQueryPlans lists %s, which no query file has any more", name)
		}
		if want.exempt != "" && want.searches != nil {
			t.Errorf("%s is both checked and exempt", name)
		}
	}
}

func TestConversationTurnQueryPlans(t *testing.T) {
	db := openQueryPlanDatabase(t)
	for name, query := range readTurnQueries(t) {
		want, ok := turnQueryPlans[name]
		if !ok || want.exempt != "" {
			continue
		}
		plan := explainQuery(t, db, name, query)
		if problems := turnPlanProblems(query, plan, want); len(problems) > 0 {
			t.Errorf("%s:\n  %s\nplan:\n  %s", name, strings.Join(problems, "\n  "), strings.Join(plan, "\n  "))
		}
	}
}

// TestConversationTurnQueryPlansNeedTheIndexes proves the check above notices a
// missing index: without it, every query that must search that index fails.
// It also proves the index is the only one that answers a lineage lookup by
// turn: without it the planner range-searches the conversation's history once
// per turn, which is what made long conversations miss the reconnect limit.
// So no other index led by turn_id, such as the fork's former
// idx_conversation_*_turn_sequence, may be left beside it.
func TestConversationTurnQueryPlansNeedTheIndexes(t *testing.T) {
	queries := readTurnQueries(t)
	for _, index := range []string{messagesTurnIndex, activitiesTurnIndex} {
		t.Run(index, func(t *testing.T) {
			db := openQueryPlanDatabase(t)
			if _, err := db.Exec("DROP INDEX " + index); err != nil {
				t.Fatalf("drop index: %v", err)
			}
			for name, want := range turnQueryPlans {
				for table, needed := range want.searches {
					if needed != index {
						continue
					}
					plan := explainQuery(t, db, name, queries[name])
					problems := turnPlanProblems(queries[name], plan, want)
					if !slices.Contains(problems, fmt.Sprintf("does not search %s with %s", table, index)) {
						t.Errorf("%s without %s: problems = %q, want the missing search of %s", name, index, problems, table)
					}
					if _, lineage := lineageSearch.searches[table]; lineage &&
						slices.ContainsFunc(plan, func(detail string) bool {
							return strings.HasPrefix(detail, "SEARCH "+table+" ") && strings.Contains(detail, "(turn_id=")
						}) {
						t.Errorf("%s without %s still searches %s by turn_id, so another turn index is left:\n  %s",
							name, index, table, strings.Join(plan, "\n  "))
					}
				}
			}
		})
	}
}

// The long conversation: every branch forks from the middle of the one before
// it, so half the turns of each inherited branch lie after the fork. Those are
// the expensive ones, because nothing ends the lineage lookup early.
const (
	longConversationBranches     = 16
	longConversationBranchTurns  = 70
	longConversationForkTurns    = longConversationBranchTurns / 2
	longConversationTurnMessages = 2
	longConversationTurnItems    = 30
	longConversationTurns        = longConversationBranches * longConversationBranchTurns
	longConversationActivities   = longConversationTurns * (longConversationTurnItems - longConversationTurnMessages)
	longConversationVisibleTurns = (longConversationBranches-1)*longConversationForkTurns + longConversationBranchTurns
)

// seedLongConversation fills the conversation with raw SQL. Each turn takes
// longConversationTurnItems sequences: its messages first, then its activities.
func seedLongConversation(t *testing.T, db *sql.DB, conversation domain.ConversationRecord, session domain.SessionRecord) {
	t.Helper()
	// One change_log row per seeded row is not what this test is about.
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'trigger' AND name LIKE '%_cdc_%'
		AND tbl_name IN ('conversation_messages', 'conversation_activities')`)
	if err != nil {
		t.Fatalf("list CDC triggers: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var triggers []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("read CDC trigger: %v", err)
		}
		triggers = append(triggers, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("list CDC triggers: %v", err)
	}
	for _, name := range triggers {
		if _, err := db.Exec("DROP TRIGGER " + name); err != nil {
			t.Fatalf("drop CDC trigger %s: %v", name, err)
		}
	}

	args := []any{
		sql.Named("conversation", conversation.ID), sql.Named("root", conversation.ActiveBranchID),
		sql.Named("session", string(session.ID)), sql.Named("now", testNow),
		sql.Named("branches", longConversationBranches), sql.Named("branch_turns", longConversationBranchTurns),
		sql.Named("fork_turns", longConversationForkTurns), sql.Named("turns", longConversationTurns),
		sql.Named("turn_messages", longConversationTurnMessages), sql.Named("turn_items", longConversationTurnItems),
	}
	const branchID = `CASE WHEN %[1]s = 0 THEN @root ELSE 'branch-' || (%[1]s) END`
	turnBranch := fmt.Sprintf(branchID, "n / @branch_turns")
	const turns = `WITH RECURSIVE turn(n) AS (SELECT 0 UNION ALL SELECT n + 1 FROM turn WHERE n + 1 < @turns)`
	const items = turns + `, item(i) AS (SELECT 0 UNION ALL SELECT i + 1 FROM item WHERE i + 1 < @turn_items)`
	for _, step := range []struct{ name, query string }{
		{"branches", `WITH RECURSIVE branch(b) AS (SELECT 1 UNION ALL SELECT b + 1 FROM branch WHERE b + 1 < @branches)
			INSERT INTO conversation_branches (id, conversation_id, session_id, parent_branch_id, fork_after_sequence, created_at)
			SELECT 'branch-' || b, @conversation, @session, ` + fmt.Sprintf(branchID, "b - 1") + `,
				((b - 1) * @branch_turns + @fork_turns) * @turn_items, @now FROM branch ORDER BY b`},
		{"turns", turns + `
			INSERT INTO conversation_turns (id, conversation_id, handled_by_session_id, provider_turn_id, state, requested_at, completed_at, branch_id)
			SELECT 'turn-' || n, @conversation, @session, 'provider-turn-' || n, 'completed', @now, @now, ` + turnBranch + ` FROM turn ORDER BY n`},
		{"messages", items + `
			INSERT INTO conversation_messages (id, conversation_id, turn_id, sequence, role, origin, text, created_at, updated_at, branch_id)
			SELECT 'message-' || n || '-' || i, @conversation, 'turn-' || n, n * @turn_items + i + 1,
				CASE i WHEN 0 THEN 'user' ELSE 'assistant' END, CASE i WHEN 0 THEN 'human' ELSE 'provider' END,
				'text', @now, @now, ` + turnBranch + ` FROM turn CROSS JOIN item WHERE i < @turn_messages ORDER BY n, i`},
		{"activities", items + `
			INSERT INTO conversation_activities (id, conversation_id, turn_id, sequence, kind, status, summary, created_at, updated_at, branch_id)
			SELECT 'activity-' || n || '-' || i, @conversation, 'turn-' || n, n * @turn_items + i + 1,
				'command', 'completed', 'ls', @now, @now, ` + turnBranch + ` FROM turn CROSS JOIN item WHERE i >= @turn_messages ORDER BY n, i`},
		{"conversation", `UPDATE conversations SET active_branch_id = 'branch-' || (@branches - 1), latest_sequence = @turns * @turn_items
			WHERE id = @conversation`},
	} {
		// The driver refuses a name the statement does not have.
		var used []any
		for _, arg := range args {
			if named, ok := arg.(sql.NamedArg); ok && regexp.MustCompile("@"+named.Name+`\b`).MatchString(step.query) {
				used = append(used, named)
			}
		}
		if _, err := db.Exec(step.query, used...); err != nil {
			t.Fatalf("seed %s: %v", step.name, err)
		}
	}
}

// TestLoadConversationSnapshotOfLongBranchedConversation reads a whole long
// conversation the way a live chat reconnect does, inside a budget far below
// that path's 30 second limit. The plan tests above are the real guard; this
// one shows the read as a whole stays cheap.
func TestLoadConversationSnapshotOfLongBranchedConversation(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	s := sqlitetest.MustOpenAt(t, dataDir)
	session, conversation := seedLongConversationOwner(ctx, t, s)
	seedLongConversation(t, openRawDatabase(t, dataDir), conversation, session)

	var branches, turns, activities int
	if err := openRawDatabase(t, dataDir).QueryRow(`SELECT (SELECT COUNT(*) FROM conversation_branches),
		(SELECT COUNT(*) FROM conversation_turns), (SELECT COUNT(*) FROM conversation_activities)`).Scan(&branches, &turns, &activities); err != nil {
		t.Fatalf("count seeded rows: %v", err)
	}
	if branches != longConversationBranches || turns != longConversationTurns || activities != longConversationActivities {
		t.Fatalf("seeded %d branches, %d turns, %d activities", branches, turns, activities)
	}

	loadCtx, cancel := context.WithTimeout(ctx, conversationSnapshotBudget)
	defer cancel()
	started := time.Now()
	snapshot, err := s.LoadConversationSnapshot(loadCtx, conversation.ID)
	elapsed := time.Since(started)
	if err != nil {
		t.Fatalf("LoadConversationSnapshot after %v (budget %v): %v", elapsed, conversationSnapshotBudget, err)
	}
	if elapsed > conversationSnapshotBudget {
		t.Fatalf("LoadConversationSnapshot took %v, budget %v", elapsed, conversationSnapshotBudget)
	}
	t.Logf("LoadConversationSnapshot took %v", elapsed)

	wantMessages := longConversationVisibleTurns * longConversationTurnMessages
	wantActivities := longConversationVisibleTurns * (longConversationTurnItems - longConversationTurnMessages)
	if len(snapshot.Turns) != longConversationVisibleTurns || len(snapshot.Messages) != wantMessages || len(snapshot.Activities) != wantActivities {
		t.Fatalf("snapshot has %d turns, %d messages, %d activities, want %d, %d, %d",
			len(snapshot.Turns), len(snapshot.Messages), len(snapshot.Activities),
			longConversationVisibleTurns, wantMessages, wantActivities)
	}
}

func seedLongConversationOwner(ctx context.Context, t *testing.T, s *sqlite.Store) (domain.SessionRecord, domain.ConversationRecord) {
	t.Helper()
	seedProject(t, s, "long")
	record := sampleRecord("long")
	record.Mode = domain.SessionModeChat
	session, err := s.CreateSession(ctx, record)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	conversation, err := s.CreateConversation(ctx, "conversation-long", domain.ConversationScopeSession, "long", session.ID, testNow)
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	return session, conversation
}
