package ladoverify

// LADO fork (#126, docs/LJY-PRD/TDD.md §5.13): the fails of verification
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

// itemFailState is what the loop knows of an execution's fail rows on one
// head, so that it writes only when an item changes. open holds the kinds
// whose row the loop opened itself: a fail again writes nothing. mayOpen
// holds the kinds that may have a row from before the loop knew the head
// (after a restart, or when the execution moves to another head and back):
// a pass, confirm or info clears it, and a fail asks the store, which opens
// a row only when none is open. A wait changes neither.
type itemFailState struct {
	head    string
	open    map[domain.LadoVerifyKind]bool
	mayOpen map[domain.LadoVerifyKind]bool
}

// recordItemFails opens and clears the fail rows of the stored record's
// items.
func (s *Service) recordItemFails(ctx context.Context, record domain.LadoVerification) {
	if record.ExecutionSessionID == "" || record.HeadSHA == "" {
		return
	}
	state := s.itemFailState(record.ExecutionSessionID, record.HeadSHA)
	for _, item := range record.Items {
		switch {
		case item.Outcome == domain.LadoVerifyFail:
			if state.open[item.Kind] {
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
				state.mayOpen[item.Kind] = true
				continue
			}
			state.open[item.Kind] = true
			delete(state.mayOpen, item.Kind)
		case domain.LadoVerifyFailClears(item.Outcome):
			if !state.open[item.Kind] && !state.mayOpen[item.Kind] {
				continue
			}
			if _, err := s.deps.Store.ClearLadoVerifyItemFail(ctx, record.ExecutionSessionID, record.HeadSHA, item.Kind,
				item.Outcome, record.ComputedAt); err != nil {
				s.deps.Log.Warn("LADO could not record that a verification item's fail cleared", "session", record.ExecutionSessionID,
					"head", record.HeadSHA, "item", item.Kind, "err", err)
				state.mayOpen[item.Kind] = true
				continue
			}
			delete(state.open, item.Kind)
			delete(state.mayOpen, item.Kind)
		}
	}
	s.setItemFailState(record.ExecutionSessionID, state)
}

// itemFailState returns a copy of what the loop knows of the execution's
// fail rows on head. For a head it did not write last, every kind may have
// a row and none is known open.
func (s *Service) itemFailState(session domain.SessionID, head string) itemFailState {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, ok := s.itemFails[session]
	if !ok || state.head != head {
		state = itemFailState{head: head, open: map[domain.LadoVerifyKind]bool{}, mayOpen: map[domain.LadoVerifyKind]bool{}}
		for _, kind := range append(domain.LadoVerifyKinds(), domain.LadoVerifyDBChanges, domain.LadoVerifyCompletion) {
			state.mayOpen[kind] = true
		}
		return state
	}
	state.open = maps.Clone(state.open)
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
