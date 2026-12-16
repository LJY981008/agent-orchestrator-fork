package cli

// LADO fork (#122): `ao lado completion submit`, what a completion judge runs
// to hand LADO its verdict on one check. A judge writes no files: it pipes
// the verdict JSON in with a quoted here-document
// (domain.LadoCompletionSubmitExample), and the daemon checks that the
// calling session is the check's judge and reads the verdict against the
// check's conditions (domain.ParseLadoCompletionVerdict).

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// submitLadoCompletionVerdictRequest is the body of
// POST /api/v1/lado/completion-checks/{checkId}/verdict: the calling judge
// session and the verdict JSON as the judge piped it in.
type submitLadoCompletionVerdictRequest struct {
	SessionID string `json:"sessionId"`
	Content   string `json:"content"`
}

// ladoCompletionVerdictPath is the route a judge's verdict goes to.
func ladoCompletionVerdictPath(check domain.LadoCompletionCheckID) string {
	return "lado/completion-checks/" + url.PathEscape(string(check)) + "/verdict"
}

func newLadoCompletionCommand(ctx *commandContext) *cobra.Command {
	completion := &cobra.Command{
		Use:   "completion",
		Short: "Hand LADO a completion judge's verdict",
	}
	var check string
	submit := &cobra.Command{
		Use:   "submit",
		Short: `Submit this judge's verdict on a completion check, read from stdin as {"result":...,"summary":...,"missing":[...]}`,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			id, session, err := ladoCompletionSubmitter(check)
			if err != nil {
				return err
			}
			content, err := readLadoCompletionVerdict(cmd.InOrStdin())
			if err != nil {
				return err
			}
			body := submitLadoCompletionVerdictRequest{SessionID: session, Content: string(content)}
			if err := ctx.postJSON(cmd.Context(), ladoCompletionVerdictPath(id), body, nil); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "LADO took the verdict on %s. Your check is done.\n", id)
			return err
		},
	}
	submit.Flags().StringVar(&check, "check", "", "The completion check id LADO gave you (required)")
	completion.AddCommand(submit)
	return completion
}

// ladoCompletionSubmitter returns the check and the session that submits:
// the judge the command runs in.
func ladoCompletionSubmitter(check string) (domain.LadoCompletionCheckID, string, error) {
	id := domain.LadoCompletionCheckID(strings.TrimSpace(check))
	if id == "" {
		return "", "", usageError{errors.New("usage: --check is required")}
	}
	if !id.Valid() {
		return "", "", usageError{fmt.Errorf("usage: %q is no completion check id", check)}
	}
	session := strings.TrimSpace(os.Getenv("AO_SESSION_ID"))
	if !sessionIDPattern.MatchString(session) {
		return "", "", usageError{errors.New("usage: run this inside the LADO completion judge's session (AO_SESSION_ID is not set)")}
	}
	return id, session, nil
}

// readLadoCompletionVerdict reads what a judge pipes in, at most a verdict's
// limit. The daemon checks the JSON against the check's conditions.
func readLadoCompletionVerdict(in io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(in, domain.LadoCompletionVerdictMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read stdin: %w", err)
	}
	if len(raw) > domain.LadoCompletionVerdictMaxBytes {
		return nil, usageError{fmt.Errorf("the verdict is over %d bytes", domain.LadoCompletionVerdictMaxBytes)}
	}
	if strings.TrimSpace(string(raw)) == "" {
		return nil, usageError{errors.New("usage: pipe the verdict JSON into the command; stdin is empty")}
	}
	return raw, nil
}
