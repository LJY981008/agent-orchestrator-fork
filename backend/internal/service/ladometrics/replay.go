package ladometrics

// The blocks of verification items: a block opens when an item of a PR of an
// execution fails and ends when it stops failing or when the PR's story ends.
// The replay reads the last record of every head (lado_verifications) and the
// fail rows of lado_verify_item_fails, which keep fails a later record of the
// same head overwrote, in time order (docs/LJY-PRD/TDD.md §5.13).

import (
	"slices"
	"sort"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// BlockEnd says how a block of a verification item ended.
type BlockEnd string

// Block ends.
const (
	// EndFixed: the item passed (or needed a confirmation, or turned to info)
	// on another head of the same PR — a pushed change fixed it.
	EndFixed BlockEnd = "fixed"
	// EndSameHead: the item cleared on the head it failed on, and its result
	// depends only on the code and a rerun (commands, required checks, the
	// review): a false alarm.
	EndSameHead BlockEnd = "same_head"
	// EndResolvedOffCode: the item cleared on the head it failed on, and its
	// input lies outside the commits (the PR title, the plan or rules, the
	// base, protection, evidence, database changes): fixed outside the code,
	// not a false alarm.
	EndResolvedOffCode BlockEnd = "resolved_off_code"
	// EndOverridden: still failing when the PR merged.
	EndOverridden BlockEnd = "overridden"
	// EndAbandoned: still failing when the PR closed or the task was
	// cancelled.
	EndAbandoned BlockEnd = "abandoned"
	// EndOpen: still failing.
	EndOpen BlockEnd = "open"
)

// VerifyKindSummary is what one verification item blocked over the period
// and how its blocks ended.
type VerifyKindSummary struct {
	Kind            domain.LadoVerifyKind
	Blocked         int
	Fixed           int
	SameHead        int
	ResolvedOffCode int
	Overridden      int
	Abandoned       int
	Open            int
}

// block is one replayed block of an item of a PR of an execution.
type block struct {
	Session domain.SessionID
	PRURL   string
	Kind    domain.LadoVerifyKind
	// Code is the item's code when the block opened.
	Code     string
	OpenedAt time.Time
	// Head is the last head the item failed on.
	Head string
	End  BlockEnd
}

// blocks is the result of a replay.
type blocks []block

// summaries counts the blocks by item, one summary for every known item in
// domain order and database changes last.
func (bs blocks) summaries() []VerifyKindSummary {
	kinds := append(domain.LadoVerifyKinds(), domain.LadoVerifyDBChanges)
	out := make([]VerifyKindSummary, len(kinds))
	index := map[domain.LadoVerifyKind]int{}
	for i, kind := range kinds {
		out[i].Kind = kind
		index[kind] = i
	}
	for _, b := range bs {
		i, ok := index[b.Kind]
		if !ok {
			continue
		}
		sum := &out[i]
		sum.Blocked++
		switch b.End {
		case EndFixed:
			sum.Fixed++
		case EndSameHead:
			sum.SameHead++
		case EndResolvedOffCode:
			sum.ResolvedOffCode++
		case EndOverridden:
			sum.Overridden++
		case EndAbandoned:
			sum.Abandoned++
		default:
			sum.Open++
		}
	}
	return out
}

// sameHeadIsFalseAlarm reports whether clearing a fail of kind on the head it
// failed on means the fail was a false alarm: the item's result depends only
// on the commits and a rerun (LADO verifies no uncommitted change), so the
// same code passing later means it failed for no fault of the code.
func sameHeadIsFalseAlarm(kind domain.LadoVerifyKind) bool {
	switch kind {
	case domain.LadoVerifyCommands, domain.LadoVerifyRequiredChecks, domain.LadoVerifyReview:
		return true
	default:
		return false
	}
}

// replayEvent is one step of a block key's story.
type replayEvent struct {
	at   time.Time
	head string
	// order breaks ties at one time: fail rows open first, records next,
	// clearings last.
	order int
	// fail is true for a failing item (a record's or a fail row's opening).
	fail bool
	// clears is true for a record's item that ended a fail (pass, confirm,
	// info).
	clears bool
	// sameHeadClear is true for a fail row's clearing.
	sameHeadClear bool
	code          string
}

type blockKey struct {
	session domain.SessionID
	prURL   string
	kind    domain.LadoVerifyKind
}

// replayBlocks replays the verification records and fail rows of the
// executions. Records and fails of a PR the execution no longer counts (a
// replaced tracked PR, or a PR the session left for a newer one) are left
// out: the execution went on with another PR.
func replayBlocks(f facts) blocks {
	type prKey struct {
		session domain.SessionID
		url     string
	}
	prs := map[prKey]domain.LadoMetricsPR{}
	for _, pr := range f.prs {
		prs[prKey{pr.SessionID, pr.URL}] = pr
	}
	cancelled := map[domain.SessionID]bool{}
	for _, exec := range f.executions {
		cancelled[exec.SessionID] = !exec.TaskCancelledAt.IsZero()
	}
	counted := func(session domain.SessionID, url string) bool {
		_, ok := prs[prKey{session, url}]
		return ok
	}

	events := map[blockKey][]replayEvent{}
	for _, record := range f.records {
		if !counted(record.SessionID, record.PRURL) {
			continue
		}
		for _, item := range record.Items {
			key := blockKey{record.SessionID, record.PRURL, item.Kind}
			event := replayEvent{at: record.ComputedAt, head: record.HeadSHA, order: 1, code: item.Code}
			switch {
			case item.Outcome == domain.LadoVerifyFail:
				event.fail = true
			case domain.LadoVerifyFailClears(item.Outcome):
				event.clears = true
			default:
				continue // a wait changes nothing
			}
			events[key] = append(events[key], event)
		}
	}
	for _, fail := range f.fails {
		if !counted(fail.ExecutionSessionID, fail.PRURL) {
			continue
		}
		key := blockKey{fail.ExecutionSessionID, fail.PRURL, fail.Kind}
		events[key] = append(events[key], replayEvent{at: fail.FailedAt, head: fail.HeadSHA, order: 0, fail: true, code: fail.Code})
		if fail.ClearedAt != nil {
			events[key] = append(events[key], replayEvent{at: *fail.ClearedAt, head: fail.HeadSHA, order: 2, sameHeadClear: true})
		}
	}

	keys := make([]blockKey, 0, len(events))
	for key := range events {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.session != b.session {
			return a.session < b.session
		}
		if a.prURL != b.prURL {
			return a.prURL < b.prURL
		}
		return a.kind < b.kind
	})

	var out blocks
	for _, key := range keys {
		steps := events[key]
		slices.SortStableFunc(steps, func(a, b replayEvent) int {
			if c := a.at.Compare(b.at); c != 0 {
				return c
			}
			return a.order - b.order
		})
		var open *block
		closeAs := func(end BlockEnd) {
			open.End = end
			out = append(out, *open)
			open = nil
		}
		for _, step := range steps {
			switch {
			case step.fail:
				if open == nil {
					open = &block{Session: key.session, PRURL: key.prURL, Kind: key.kind, Code: step.code, OpenedAt: step.at}
				}
				open.Head = step.head
			case open == nil:
				// Nothing to end.
			case step.clears && step.head != open.Head:
				closeAs(EndFixed)
			case step.sameHeadClear && step.head == open.Head:
				if sameHeadIsFalseAlarm(key.kind) {
					closeAs(EndSameHead)
				} else {
					closeAs(EndResolvedOffCode)
				}
			}
			// A record that clears the block's own head is the fail row's
			// clearing seen from the record; the fail row ends the block.
		}
		if open != nil {
			pr := prs[prKey{key.session, key.prURL}]
			switch {
			case prMerged(pr):
				closeAs(EndOverridden)
			case prClosed(pr) || cancelled[key.session]:
				closeAs(EndAbandoned)
			default:
				closeAs(EndOpen)
			}
		}
	}
	return out
}
