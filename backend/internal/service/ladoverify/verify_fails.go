package ladoverify

// LADO fork (#126, docs/LJY-PRD/TDD.md §5.11): the fails of verification
// items per PR head. lado_verifications keeps one record per execution and
// head and rewrites it at every computation, so a fail a later wait or pass
// replaced on the same head leaves no trace there. After it stores a record
// the loop opens a fail row for each item that fails and clears the head's
// open row of each item that passes, asks for a confirmation or turns to
// info. A wait does neither, and the record is not compared with the one
// before it: fail, wait, pass on the same head (a CI run again) clears the
// fail. The review metrics read the rows to tell a fail a new head fixed
// from one the same head cleared. A row that cannot be written is logged;
// the record, its hash and the integration approval do not depend on it.

import (
	"context"
	"maps"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// itemFailState is what the loop knows of an execution's open fail rows on
// one head, so that it writes only when an item changes: mayOpen holds the
// kinds whose row may be open. Until the loop wrote the head once (after a
// restart, or when the execution moves to another head and back), every
// kind may have an open row: all is true.
type itemFailState struct {
	head    string
	all     bool
	mayOpen map[domain.LadoVerifyKind]bool
}

// recordItemFails opens and clears the fail rows of the stored record's
// items.
func (s *Service) recordItemFails(ctx context.Context, record domain.LadoVerification) {
	if record.ExecutionSessionID == "" || record.HeadSHA == "" {
		return
	}
	state := s.itemFailState(record.ExecutionSessionID, record.HeadSHA)
	seen := map[domain.LadoVerifyKind]bool{}
	for _, item := range record.Items {
		seen[item.Kind] = true
		switch {
		case item.Outcome == domain.LadoVerifyFail:
			if !state.all && state.mayOpen[item.Kind] {
				continue
			}
			_, err := s.deps.Store.OpenLadoVerifyItemFail(ctx, domain.LadoVerifyItemFail{
				ExecutionSessionID: record.ExecutionSessionID,
				PRURL:              record.PRURL,
				HeadSHA:            record.HeadSHA,
				Kind:               item.Kind,
				Code:               item.Code,
				FailedAt:           record.ComputedAt,
			})
			if err != nil {
				s.deps.Log.Warn("LADO could not record a verification item's fail", "session", record.ExecutionSessionID,
					"head", record.HeadSHA, "item", item.Kind, "err", err)
				// The next pass opens it again; an open row is kept as it is.
				delete(state.mayOpen, item.Kind)
				continue
			}
			state.mayOpen[item.Kind] = true
		case domain.LadoVerifyFailClears(item.Outcome):
			if !state.all && !state.mayOpen[item.Kind] {
				continue
			}
			if _, err := s.deps.Store.ClearLadoVerifyItemFail(ctx, record.ExecutionSessionID, record.HeadSHA, item.Kind,
				item.Outcome, record.ComputedAt); err != nil {
				s.deps.Log.Warn("LADO could not record that a verification item's fail cleared", "session", record.ExecutionSessionID,
					"head", record.HeadSHA, "item", item.Kind, "err", err)
				state.mayOpen[item.Kind] = true
				continue
			}
			delete(state.mayOpen, item.Kind)
		default:
			// A wait leaves a row as it is, and so does the loop's
			// knowledge of it.
			if state.all {
				state.mayOpen[item.Kind] = true
			}
		}
	}
	if state.all {
		// A kind the record does not hold may still have a row from
		// before.
		for _, kind := range append(domain.LadoVerifyKinds(), domain.LadoVerifyDBChanges) {
			if !seen[kind] {
				state.mayOpen[kind] = true
			}
		}
		state.all = false
	}
	s.setItemFailState(record.ExecutionSessionID, state)
}

// itemFailState returns a copy of what the loop knows of the execution's
// fail rows on head; all for a head it has not written yet.
func (s *Service) itemFailState(session domain.SessionID, head string) itemFailState {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, ok := s.itemFails[session]
	if !ok || state.head != head {
		return itemFailState{head: head, all: true, mayOpen: map[domain.LadoVerifyKind]bool{}}
	}
	state.mayOpen = maps.Clone(state.mayOpen)
	return state
}

// setItemFailState keeps what the loop knows of the execution's fail rows:
// one head per execution, the one it verified last.
func (s *Service) setItemFailState(session domain.SessionID, state itemFailState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.itemFails == nil {
		s.itemFails = map[domain.SessionID]itemFailState{}
	}
	s.itemFails[session] = state
}
