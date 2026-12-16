package ladometrics

// What the developer did to executions before their integration approval.

import (
	"encoding/json"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// BeforeIntegration counts the period's executions and how the developer
// turned them back before an integration approval. Each count is of
// executions.
type BeforeIntegration struct {
	Executions int
	// Approved: the execution got an integration approval (an
	// integration.approved audit event).
	Approved int
	// Merged: a PR of the execution merged.
	Merged int
	// Rejected: the execution settled closed without a merge, or its task
	// was cancelled before a merge.
	Rejected int
	// Replanned: the task was queued again with another plan revision after
	// the execution started, and the execution did not merge.
	Replanned int
	// Relayed: an orchestrator instruction reached a worker of the task
	// after the execution started and before the integration approval of
	// its last PR (else its settlement, else now).
	Relayed int
}

// summarizeBeforeIntegration counts the executions.
func summarizeBeforeIntegration(f facts, now time.Time) BeforeIntegration {
	approvals := firstApprovals(f.events)
	var out BeforeIntegration
	for _, exec := range f.executions {
		out.Executions++
		prs := f.prsOf(exec.SessionID)
		merged := exec.SettledPRState == string(domain.PRStateMerged)
		allClosed := len(prs) > 0
		for _, pr := range prs {
			merged = merged || prMerged(pr)
			allClosed = allClosed && prClosed(pr)
		}
		if _, ok := approvals[exec.SessionID]; ok {
			out.Approved++
		}
		if merged {
			out.Merged++
		} else {
			if exec.SettledPRState == string(domain.PRStateClosed) || allClosed || !exec.TaskCancelledAt.IsZero() {
				out.Rejected++
			}
			if replannedAfter(f.revisions, exec) {
				out.Replanned++
			}
		}
		if relayedBefore(f.relays, exec, approvalCutoff(exec, prs, approvals[exec.SessionID], now)) {
			out.Relayed++
		}
	}
	return out
}

// firstApprovals returns, by execution and PR, the time of the first
// integration.approved audit event that named the PR (its payload's pr, or
// pr of each of its prs). An event naming no PR is kept under "".
func firstApprovals(events []domain.LadoMetricsAuditEvent) map[domain.SessionID]map[string]time.Time {
	out := map[domain.SessionID]map[string]time.Time{}
	for _, event := range events {
		if event.Action != "integration.approved" {
			continue
		}
		var payload struct {
			PR  string `json:"pr"`
			PRs []struct {
				PR string `json:"pr"`
			} `json:"prs"`
		}
		_ = json.Unmarshal(event.Payload, &payload) // a payload LADO cannot read names no PR
		urls := []string{payload.PR}
		if len(payload.PRs) > 0 {
			urls = urls[:0]
			for _, one := range payload.PRs {
				urls = append(urls, one.PR)
			}
		}
		if out[event.SessionID] == nil {
			out[event.SessionID] = map[string]time.Time{}
		}
		for _, url := range urls {
			if at, ok := out[event.SessionID][url]; !ok || event.At.Before(at) {
				out[event.SessionID][url] = event.At
			}
		}
	}
	return out
}

// approvalCutoff is the end of the time relays count against: the first
// approval of the execution's last approved PR when every PR got one, else
// the settlement, else now.
func approvalCutoff(exec domain.LadoMetricsExecution, prs []domain.LadoMetricsPR, approvals map[string]time.Time, now time.Time) time.Time {
	var cutoff time.Time
	switch {
	case len(approvals) == 0:
	case len(prs) == 0:
		for _, at := range approvals {
			if at.After(cutoff) {
				cutoff = at
			}
		}
	default:
		for _, pr := range prs {
			at, ok := approvals[pr.URL]
			if !ok {
				cutoff = time.Time{}
				break
			}
			if at.After(cutoff) {
				cutoff = at
			}
		}
	}
	if cutoff.IsZero() {
		cutoff = exec.SettledAt
	}
	if cutoff.IsZero() {
		cutoff = now
	}
	return cutoff
}

// relayedBefore reports whether a relay of the execution's task was
// delivered after the execution started and by the cutoff.
func relayedBefore(relays []domain.LadoMetricsRelay, exec domain.LadoMetricsExecution, cutoff time.Time) bool {
	for _, relay := range relays {
		if relay.TaskID != exec.TaskID || relay.DeliveredAt.IsZero() {
			continue
		}
		if !relay.DeliveredAt.Before(exec.StartedAt) && !relay.DeliveredAt.After(cutoff) {
			return true
		}
	}
	return false
}

// replannedAfter reports whether the execution's task was queued again with
// another plan revision after the execution started.
func replannedAfter(revisions []domain.LadoMetricsTaskRevision, exec domain.LadoMetricsExecution) bool {
	for _, revision := range revisions {
		if revision.TaskID == exec.TaskID && revision.EntryID != exec.QueueEntryID &&
			revision.RevisionID != exec.RevisionID && revision.EnqueuedAt.After(exec.StartedAt) {
			return true
		}
	}
	return false
}
