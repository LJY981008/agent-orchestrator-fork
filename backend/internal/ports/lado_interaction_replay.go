package ports

// LADO fork (#105): how a Chat controller learns that the store kept a settled
// approval or question that a pending request replays.

import "context"

type interactionReplayKey struct{}

// WithInteractionReplay returns a context through which UpsertActivity reports
// that it left a settled approval or question as it was, because the incoming
// pending request replays it. The projection that stored the request knows
// this as it writes; a later read of pending rows cannot, since a person may
// answer a real request before that read runs.
func WithInteractionReplay(ctx context.Context, replayed *bool) context.Context {
	return context.WithValue(ctx, interactionReplayKey{}, replayed)
}

// MarkInteractionReplay records on ctx's WithInteractionReplay flag, if any,
// that the store kept a settled request.
func MarkInteractionReplay(ctx context.Context) {
	if replayed, ok := ctx.Value(interactionReplayKey{}).(*bool); ok && replayed != nil {
		*replayed = true
	}
}
