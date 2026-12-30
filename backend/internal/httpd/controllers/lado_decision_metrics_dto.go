package controllers

// LADO fork: DTOs of the decision metrics (issue #280). Times are RFC 3339;
// averages, medians and seconds are rounded to two decimals.

import "time"

// LadoDecisionMetricsQuery is the period measured, [from, to).
type LadoDecisionMetricsQuery struct {
	From string `query:"from" required:"true" format:"date-time" description:"Start of the period, inclusive (RFC 3339)."`
	To   string `query:"to" required:"true" format:"date-time" description:"End of the period, exclusive (RFC 3339). Must not be before from."`
}

// LadoDecisionMetricsResponse is the developer's decision metrics over a
// period, computed at read time. Days are the daemon's local days.
type LadoDecisionMetricsResponse struct {
	From            time.Time                          `json:"from"`
	To              time.Time                          `json:"to"`
	Decisions       LadoDecisionMetricsDecisions       `json:"decisions"`
	Waits           []LadoDecisionMetricsWait          `json:"waits" description:"One row per kind: plan_approval, integration_approval, ask, db_change."`
	ProjectSwitches LadoDecisionMetricsProjectSwitches `json:"projectSwitches"`
	StatusMessages  LadoDecisionMetricsStatusMessages  `json:"statusMessages"`
}

// LadoDecisionMetricsDecisions counts plan approvals (a bundle once),
// integration approvals, Ask answers and DB apply confirmations.
type LadoDecisionMetricsDecisions struct {
	Count           int     `json:"count"`
	PerDayMedian    float64 `json:"perDayMedian" description:"Median decisions per day, over days with a decision."`
	PerDayMax       int     `json:"perDayMax"`
	WithinOneMinute int     `json:"withinOneMinute" description:"Decisions made within one minute of the previous decision."`
}

// LadoDecisionMetricsWait is how long one kind of decision waited.
type LadoDecisionMetricsWait struct {
	Kind          string  `json:"kind" enum:"plan_approval,integration_approval,ask,db_change"`
	Count         int     `json:"count" description:"Decisions whose wait is known."`
	MedianSeconds float64 `json:"medianSeconds"`
	P90Seconds    float64 `json:"p90Seconds"`
}

// LadoDecisionMetricsProjectSwitches are changes of project between
// consecutive decisions of a day, averaged over days with a decision.
type LadoDecisionMetricsProjectSwitches struct {
	PerDayAverage              float64 `json:"perDayAverage"`
	OutsideMyTurnPerDayAverage float64 `json:"outsideMyTurnPerDayAverage" description:"Switches leaving out pairs whose two decisions were both handled in the My turn list."`
	ProjectsPerDayMedian       float64 `json:"projectsPerDayMedian"`
}

// LadoDecisionMetricsStatusMessages counts messages people wrote asking how
// work stands; the text is never returned.
type LadoDecisionMetricsStatusMessages struct {
	Count         int     `json:"count"`
	PerDayAverage float64 `json:"perDayAverage" description:"Over every calendar day of the period."`
}
