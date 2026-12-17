package cli

// LADO fork (#170): `ao lado selfwatch report`, what a self-watch analyst
// runs to hand LADO its report on one incident. An analyst writes no files:
// it pipes the report in with a quoted here-document
// (domain.LadoSelfReportCommandExample), and the daemon checks that the
// calling session is the incident's analyst and reads the report
// (domain.ParseLadoSelfAnalysisReport) before it files or links the issue.

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// submitLadoSelfAnalysisReportRequest is the body of
// POST /api/v1/lado/self-watch/incidents/{incidentId}/report: the calling
// analyst session and the report as the analyst piped it in.
type submitLadoSelfAnalysisReportRequest struct {
	SessionID string `json:"sessionId"`
	Content   string `json:"content"`
}

// ladoSelfReportMaxBytes caps what the command reads: a report's body
// limit plus room for its front matter. The daemon checks the body's own
// limit.
const ladoSelfReportMaxBytes = domain.LadoSelfReportBodyMaxBytes + 4<<10

// ladoSelfReportPath is the route an analyst's report goes to.
func ladoSelfReportPath(id domain.LadoSelfIncidentID) string {
	return "lado/self-watch/incidents/" + url.PathEscape(id.String()) + "/report"
}

func newLadoSelfWatchCommand(ctx *commandContext) *cobra.Command {
	selfWatch := &cobra.Command{
		Use:   "selfwatch",
		Short: "Hand LADO a self-watch analyst's report",
	}
	var incident string
	report := &cobra.Command{
		Use:   "report",
		Short: "Submit this analyst's report on a self-watch incident, read from stdin as front matter and Markdown",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return submitLadoSelfReport(cmd, ctx, incident)
		},
	}
	report.Flags().StringVar(&incident, "incident", "", "The incident id LADO gave you (required)")
	selfWatch.AddCommand(report)
	return selfWatch
}

// submitLadoSelfReport sends the report piped into cmd for incident, as the
// analyst session the command runs in, and tells the analyst it is done.
func submitLadoSelfReport(cmd *cobra.Command, ctx *commandContext, incident string) error {
	id, session, err := ladoSelfReporter(incident)
	if err != nil {
		return err
	}
	content, err := readLadoSelfReport(cmd.InOrStdin())
	if err != nil {
		return err
	}
	body := submitLadoSelfAnalysisReportRequest{SessionID: session, Content: string(content)}
	if err := ctx.postJSON(cmd.Context(), ladoSelfReportPath(id), body, nil); err != nil {
		return err
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "LADO took the report on incident %s. Your analysis is done.\n", id)
	return err
}

// ladoSelfReporter returns the incident and the session that reports: the
// analyst the command runs in.
func ladoSelfReporter(incident string) (domain.LadoSelfIncidentID, string, error) {
	raw := strings.TrimSpace(incident)
	if raw == "" {
		return 0, "", usageError{errors.New("usage: --incident is required")}
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 1 {
		return 0, "", usageError{fmt.Errorf("usage: %q is no incident id", incident)}
	}
	session := strings.TrimSpace(os.Getenv("AO_SESSION_ID"))
	if !sessionIDPattern.MatchString(session) {
		return 0, "", usageError{errors.New("usage: run this inside the LADO self-watch analyst's session (AO_SESSION_ID is not set)")}
	}
	return domain.LadoSelfIncidentID(n), session, nil
}

// readLadoSelfReport reads what an analyst pipes in, at most a report's
// limit. The daemon checks the report's form.
func readLadoSelfReport(in io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(in, ladoSelfReportMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read stdin: %w", err)
	}
	if len(raw) > ladoSelfReportMaxBytes {
		return nil, usageError{fmt.Errorf("the report is over %d bytes", ladoSelfReportMaxBytes)}
	}
	if strings.TrimSpace(string(raw)) == "" {
		return nil, usageError{errors.New("usage: pipe the report into the command; stdin is empty")}
	}
	return raw, nil
}
