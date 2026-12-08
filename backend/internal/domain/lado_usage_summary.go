package domain

// LADO fork: upstream deleted the per-session usage summary read model with
// its unused endpoint (upstream #8097). LADO's task usage (issue #42) still
// adds sessions up through it, so the types live on here.

// UsageMetricTotals are a session's token and estimated-cost totals.
type UsageMetricTotals struct {
	InputTokens         *int64
	CachedInputTokens   *int64
	UncachedInputTokens *int64
	OutputTokens        *int64
	ProcessedTokens     *int64
	EstimatedCost       *EstimatedCost
}

// SessionUsageSummary is one session's usage totals.
type SessionUsageSummary struct {
	SessionID  SessionID
	Incomplete bool
	Totals     UsageMetricTotals
}
