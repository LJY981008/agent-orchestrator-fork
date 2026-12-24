package usage

import (
	"context"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// LADO fork (issue #224): a transcript that stays missing used to be retried
// every five minutes for as long as its session row existed, and every retry
// asked for discovery, which re-read the whole sessions table twice. These
// rules bound that work:
//
//   - only the first failure of a missing streak asks for discovery and warns;
//     later retries log at debug;
//   - the failure that reaches domain.UsageMissingSourceGiveUpFailures, after a
//     missing failure, stops retrying. A finished session's source completes so
//     its binding settles as partial; a live session's source stays an error
//     so file events still reach it;
//   - after that, an ingest that still finds no file writes nothing.
//
// The reconcile pass in service/usage reactivates a given-up source whose file
// came back.

// ladoMissingSource handles a source whose transcript could not be opened.
func (i *Ingestor) ladoMissingSource(
	ctx context.Context,
	source domain.UsageSourceContext,
	now time.Time,
) (IngestResult, error) {
	record := source.Source
	finalizing := source.BindingState == domain.UsageBindingFinalizing
	if domain.UsageSourceGaveUp(record) {
		// A live session's given-up source is finalized later, when its
		// session ends: settle the binding then instead of waiting forever.
		if !finalizing {
			return IngestResult{}, nil
		}
		if record.State != domain.UsageSourceComplete {
			if _, err := i.store.MarkUsageSourceGivenUp(
				ctx, record.ID, domain.UsageSourceComplete, record.FailureCount, now,
			); err != nil {
				return IngestResult{}, err
			}
		}
		return IngestResult{}, i.completeBinding(ctx, record.BindingID, now)
	}
	repeated := record.LastErrorCode == domain.UsageErrorArtifactMissing
	failures := record.FailureCount + 1
	if !repeated || failures < domain.UsageMissingSourceGiveUpFailures {
		result, err := i.retrySource(ctx, record, domain.UsageErrorArtifactMissing, now, nil)
		if repeated {
			// One discovery pass per streak finds a moved file; the pending
			// discovery timer covers the rest.
			result.Reconcile = false
			result.MissingRetry = true
		}
		return result, err
	}
	state := domain.UsageSourceError
	if finalizing {
		state = domain.UsageSourceComplete
	}
	if _, err := i.store.MarkUsageSourceGivenUp(ctx, record.ID, state, failures, now); err != nil {
		return IngestResult{}, err
	}
	if finalizing {
		if err := i.completeBinding(ctx, record.BindingID, now); err != nil {
			return IngestResult{GaveUp: true}, err
		}
	}
	return IngestResult{GaveUp: true}, nil
}
