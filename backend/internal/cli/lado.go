package cli

// LADO fork: `ao lado`, LADO's commands. `ao lado plan submit` and `ao lado
// plan critique submit` are what a LADO plan worker runs to hand LADO its plan
// or its findings (docs/LJY-PRD/TDD.md §5.1). A plan worker writes no files:
// it pipes the text in, and the daemon checks that the calling session is the
// request's designer or running critic. `ao lado part-review submit` is what
// a part reviewer runs to hand LADO its verdict on one part (#106); the
// daemon takes it only from the review's running reviewer session, once. `ao lado knowledge write` is in
// lado_knowledge.go, `ao lado relay` in lado_relay.go, `ao lado timings`
// in lado_timings.go, `ao lado limits` in lado_limits.go and `ao lado
// completion submit`, a completion judge's verdict (#122), in
// lado_completion.go. `ao lado heavy`, a heavy build or test in a
// computer-wide turn (#257), is in lado_heavy.go. `ao lado permit request`,
// permission for several sends or refunds at once (#282), is in
// lado_send_permit.go.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// maxLadoSubmitBytes caps what a submission reads from stdin: a plan's limit
// with room for JSON.
const maxLadoSubmitBytes = 2 << 20

// submitLadoPlanRequest mirrors controllers.SubmitLadoPlanRequest.
type submitLadoPlanRequest struct {
	SessionID string `json:"sessionId"`
	Content   string `json:"content"`
	Draft     bool   `json:"draft"`
}

// submitLadoCritiqueRequest mirrors controllers.SubmitLadoCritiqueRequest.
type submitLadoCritiqueRequest struct {
	SessionID string             `json:"sessionId"`
	Findings  []ladoFindingInput `json:"findings"`
}

// ladoFindingInput mirrors controllers.LadoPlanFindingDTO.
type ladoFindingInput struct {
	ID              string `json:"id"`
	Severity        string `json:"severity"`
	Title           string `json:"title"`
	FailureScenario string `json:"failure_scenario,omitempty"`
	Where           string `json:"where,omitempty"`
	Suggestion      string `json:"suggestion,omitempty"`
}

// submitLadoPartReviewRequest mirrors controllers.SubmitLadoPartReviewRequest.
type submitLadoPartReviewRequest struct {
	SessionID string `json:"sessionId"`
	Verdict   string `json:"verdict"`
	Findings  string `json:"findings"`
}

// ladoPlanSubmitResponse is the part of the daemon's answer the CLI prints.
type ladoPlanSubmitResponse struct {
	ID    string `json:"id"`
	Phase string `json:"phase"`
}

func newLadoCommand(ctx *commandContext) *cobra.Command {
	lado := &cobra.Command{
		Use:   "lado",
		Short: "LADO commands: hand LADO a plan, a review of one, a part review, a completion verdict or a self-watch report, write project knowledge, relay the developer's instruction to a worker, show how long tasks took, measure what workers carry into their first model call, list or release account usage limits, open pages in a worker's own browser, run a heavy build or test in a computer-wide turn, and ask the developer to allow messages or refunds",
	}
	plan := &cobra.Command{
		Use:   "plan",
		Short: "Hand LADO a plan or a review of one",
	}
	plan.AddCommand(newLadoPlanSubmitCommand(ctx), newLadoCritiqueCommand(ctx))
	lado.AddCommand(plan, newLadoPartReviewCommand(ctx), newLadoKnowledgeCommand(ctx), newLadoRelayCommand(ctx), newLadoTimingsCommand(ctx), newLadoLimitsCommand(ctx), newLadoFeaturesCommand(ctx), newLadoBundleCommand(ctx),
		newLadoCompletionCommand(ctx), newLadoSelfWatchCommand(ctx), newLadoContextCommand(ctx), newLadoBrowserCommand(ctx), newLadoHeavyCommand(ctx), newLadoPermitCommand(ctx))
	return lado
}

func newLadoPlanSubmitCommand(ctx *commandContext) *cobra.Command {
	var request string
	var draft bool
	cmd := &cobra.Command{
		Use:   "submit",
		Short: "Submit the plan file, read from stdin, as this plan worker's draft or final plan",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			session, err := ladoSubmitter(request)
			if err != nil {
				return err
			}
			content, err := readLadoSubmission(cmd)
			if err != nil {
				return err
			}
			var res ladoPlanSubmitResponse
			path := "lado/plan-requests/" + url.PathEscape(strings.TrimSpace(request)) + "/submit"
			if err := ctx.postJSON(cmd.Context(), path, submitLadoPlanRequest{SessionID: session, Content: string(content), Draft: draft}, &res); err != nil {
				return err
			}
			if draft {
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "LADO took the draft of %s. Wait for its message about the review.\n", res.ID)
			} else {
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "LADO took the plan of %s and pins it as a revision.\n", res.ID)
			}
			return err
		},
	}
	cmd.Flags().StringVar(&request, "request", "", "The plan request id LADO gave you (required)")
	cmd.Flags().BoolVar(&draft, "draft", false, "Submit the draft LADO reviews, not the final plan")
	return cmd
}

func newLadoCritiqueCommand(ctx *commandContext) *cobra.Command {
	critique := &cobra.Command{
		Use:   "critique",
		Short: "Hand LADO a critic's findings",
	}
	var request string
	submit := &cobra.Command{
		Use:   "submit",
		Short: `Submit this critic's findings, read from stdin as {"findings":[...]}`,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			session, err := ladoSubmitter(request)
			if err != nil {
				return err
			}
			raw, err := readLadoSubmission(cmd)
			if err != nil {
				return err
			}
			var body struct {
				Findings []ladoFindingInput `json:"findings"`
			}
			if err := json.Unmarshal(raw, &body); err != nil {
				return usageError{fmt.Errorf(`read the findings: want JSON {"findings":[...]}: %w`, err)}
			}
			if body.Findings == nil {
				body.Findings = []ladoFindingInput{}
			}
			path := "lado/plan-requests/" + url.PathEscape(strings.TrimSpace(request)) + "/critique"
			if err := ctx.postJSON(cmd.Context(), path, submitLadoCritiqueRequest{SessionID: session, Findings: body.Findings}, nil); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "LADO took %d findings. Your review is done.\n", len(body.Findings))
			return err
		},
	}
	submit.Flags().StringVar(&request, "request", "", "The plan request id LADO gave you (required)")
	critique.AddCommand(submit)
	return critique
}

func newLadoPartReviewCommand(ctx *commandContext) *cobra.Command {
	partReview := &cobra.Command{
		Use:   "part-review",
		Short: "Hand LADO a part reviewer's verdict",
	}
	var request, verdict string
	submit := &cobra.Command{
		Use:   "submit",
		Short: "Submit this part reviewer's verdict, with the findings read from stdin",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			session, err := ladoSubmitter(request)
			if err != nil {
				return err
			}
			v := domain.LadoPartReviewVerdict(strings.TrimSpace(verdict))
			if !v.Valid() {
				return usageError{errors.New("usage: --verdict must be approved or changes_requested")}
			}
			findings, err := readLadoPartReviewFindings(cmd, v)
			if err != nil {
				return err
			}
			path := "lado/part-reviews/" + url.PathEscape(strings.TrimSpace(request)) + "/submit"
			if err := ctx.postJSON(cmd.Context(), path, submitLadoPartReviewRequest{SessionID: session, Verdict: string(v), Findings: findings}, nil); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "LADO took your verdict (%s) on %s. Your review is done.\n", v, strings.TrimSpace(request))
			return err
		},
	}
	submit.Flags().StringVar(&request, "request", "", "The part review id LADO gave you (required)")
	submit.Flags().StringVar(&verdict, "verdict", "", "approved or changes_requested (required)")
	partReview.AddCommand(submit)
	return partReview
}

// readLadoPartReviewFindings reads a part reviewer's findings from stdin, as
// they are. Approved findings may be empty; asking for changes needs them.
func readLadoPartReviewFindings(cmd *cobra.Command, verdict domain.LadoPartReviewVerdict) (string, error) {
	raw, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), domain.LadoPartReviewFindingsMaxBytes+1))
	if err != nil {
		return "", fmt.Errorf("read stdin: %w", err)
	}
	if len(raw) > domain.LadoPartReviewFindingsMaxBytes {
		return "", usageError{fmt.Errorf("the findings are over %d bytes", domain.LadoPartReviewFindingsMaxBytes)}
	}
	if verdict == domain.LadoPartReviewVerdictChangesRequested && strings.TrimSpace(string(raw)) == "" {
		return "", usageError{errors.New("usage: changes_requested needs the findings on stdin; it is empty")}
	}
	return string(raw), nil
}

// ladoSubmitter returns the session that submits: the plan worker the command
// runs in.
func ladoSubmitter(request string) (string, error) {
	if strings.TrimSpace(request) == "" {
		return "", usageError{errors.New("usage: --request is required")}
	}
	session := strings.TrimSpace(os.Getenv("AO_SESSION_ID"))
	if !sessionIDPattern.MatchString(session) {
		return "", usageError{errors.New("usage: run this inside the LADO plan worker's session (AO_SESSION_ID is not set)")}
	}
	return session, nil
}

// readLadoSubmission reads what a plan worker pipes in.
func readLadoSubmission(cmd *cobra.Command) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), maxLadoSubmitBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read stdin: %w", err)
	}
	if len(raw) > maxLadoSubmitBytes {
		return nil, usageError{fmt.Errorf("the submission is over %d bytes", maxLadoSubmitBytes)}
	}
	if strings.TrimSpace(string(raw)) == "" {
		return nil, usageError{errors.New("usage: pipe the text into the command; stdin is empty")}
	}
	return raw, nil
}
