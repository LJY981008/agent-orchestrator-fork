package cli

// LADO fork: `ao lado bundle propose`, what a LADO project's Chat
// orchestrator runs when the developer asks in which order to approve
// several plans (issue #141, docs/LJY-PRD/adr/0021-approval-bundles.md).
// Proposing approves nothing: the developer approves the bundle from the
// approval card of the orchestrator's chat, with the desktop app's
// confirmation. AO_SESSION_ID names the orchestrator, as for `ao lado relay`.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

// maxLadoBundleNoteBytes caps a note read from stdin or a file: the
// daemon's limit of 2000 characters, every one up to four bytes.
const maxLadoBundleNoteBytes = 8 << 10

// createLadoBundleRequest mirrors controllers.CreateLadoApprovalBundleRequest.
type createLadoBundleRequest struct {
	SessionID string     `json:"sessionId"`
	Stages    [][]string `json:"stages"`
	After     []string   `json:"after,omitempty"`
	Note      string     `json:"note,omitempty"`
}

// ladoBundleResponse is the part of controllers.LadoApprovalBundleResponse
// the CLI prints.
type ladoBundleResponse struct {
	ID              string `json:"id"`
	SupersededCount int    `json:"supersededCount"`
	After           []struct {
		TaskID string `json:"taskId"`
		Issue  string `json:"issue"`
	} `json:"after"`
	Items []struct {
		Stage          int    `json:"stage"`
		TaskID         string `json:"taskId"`
		Issue          string `json:"issue"`
		Title          string `json:"title"`
		RevisionNumber int    `json:"revisionNumber"`
		Risk           string `json:"risk"`
		IssueChanged   bool   `json:"issueChanged"`
	} `json:"items"`
}

func newLadoBundleCommand(ctx *commandContext) *cobra.Command {
	bundle := &cobra.Command{
		Use:   "bundle",
		Short: "Propose the order in which the developer approves several plans",
		Args:  cobra.NoArgs,
	}
	bundle.AddCommand(newLadoBundleProposeCommand(ctx))
	return bundle
}

func newLadoBundleProposeCommand(ctx *commandContext) *cobra.Command {
	var stages, after []string
	var note, noteFile string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "propose",
		Short: "Propose an approval bundle the developer approves from the chat's approval card",
		Long: "Run this as a LADO project's Chat orchestrator when the developer asks in which order to approve plans. " +
			"Each --stage lists the tasks of one stage, comma separated, stage 1 first: task ids or issue numbers ('#141,#142'). " +
			"A task of a later stage starts only after every task of the earlier stages merged; --after names tasks outside " +
			"the bundle, such as ones already running, that every task waits for. Each task's latest plan must be one the " +
			"developer may approve now. Proposing approves and queues nothing and replaces your open proposal: the developer " +
			"approves from the approval card in your chat, and may leave tasks out, change stages or release waits. Never say " +
			"you approved anything. The note (--note, or --note-file with - for stdin) says why this order. AO_SESSION_ID names you.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			session := strings.TrimSpace(os.Getenv("AO_SESSION_ID"))
			if !sessionIDPattern.MatchString(session) {
				return usageError{errors.New("usage: run this inside the orchestrator's session (AO_SESSION_ID is not set)")}
			}
			req := createLadoBundleRequest{SessionID: session, After: splitLadoTaskRefs(after)}
			for i, stage := range stages {
				refs := splitLadoTaskRefs([]string{stage})
				if len(refs) == 0 {
					return usageError{fmt.Errorf("usage: --stage %d names no task: list its tasks comma separated, such as '#141,#142'", i+1)}
				}
				req.Stages = append(req.Stages, refs)
			}
			if len(req.Stages) == 0 {
				return usageError{errors.New("usage: --stage is required, once per stage in order: '#141,#142'")}
			}
			flags := cmd.Flags()
			if flags.Changed("note") && flags.Changed("note-file") {
				return usageError{errors.New("usage: pass the note with --note or --note-file, not both")}
			}
			if flags.Changed("note-file") {
				raw, err := readLadoBundleNote(cmd, noteFile)
				if err != nil {
					return err
				}
				note = raw
			}
			req.Note = strings.TrimSpace(note)
			var raw json.RawMessage
			if err := ctx.postJSON(cmd.Context(), "lado/approval-bundles", req, &raw); err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), raw)
			}
			var res ladoBundleResponse
			if err := json.Unmarshal(raw, &res); err != nil {
				return fmt.Errorf("read the daemon's answer: %w", err)
			}
			return printLadoBundle(cmd.OutOrStdout(), res)
		},
	}
	cmd.Flags().StringArrayVar(&stages, "stage", nil, "The tasks of one stage, comma separated ('#141,#142' or lado-task ids); repeat once per stage, stage 1 first (required)")
	cmd.Flags().StringArrayVar(&after, "after", nil, "Tasks outside the bundle every task waits for, comma separated; may repeat")
	cmd.Flags().StringVar(&note, "note", "", "Why this order, at most 2000 characters (or --note-file)")
	cmd.Flags().StringVar(&noteFile, "note-file", "", "Read the note from this file, or from stdin with -")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the bundle as JSON")
	return cmd
}

// splitLadoTaskRefs splits comma separated task refs, dropping blanks.
func splitLadoTaskRefs(values []string) []string {
	var out []string
	for _, v := range values {
		for _, ref := range strings.Split(v, ",") {
			if ref = strings.TrimSpace(ref); ref != "" {
				out = append(out, ref)
			}
		}
	}
	return out
}

// readLadoBundleNote reads the note from the file name, or from stdin for
// "-".
func readLadoBundleNote(cmd *cobra.Command, name string) (string, error) {
	var in io.Reader
	source := "stdin"
	if name == "-" {
		in = cmd.InOrStdin()
	} else {
		if strings.TrimSpace(name) == "" {
			return "", usageError{errors.New("usage: name the note's file, or - for stdin")}
		}
		f, err := os.Open(name)
		if err != nil {
			return "", fmt.Errorf("read the note: %w", err)
		}
		defer func() { _ = f.Close() }()
		in, source = f, name
	}
	raw, err := io.ReadAll(io.LimitReader(in, maxLadoBundleNoteBytes+1))
	if err != nil {
		return "", fmt.Errorf("read the note from %s: %w", source, err)
	}
	if len(raw) > maxLadoBundleNoteBytes {
		return "", usageError{fmt.Errorf("the note is over %d bytes", maxLadoBundleNoteBytes)}
	}
	return string(raw), nil
}

func printLadoBundle(out io.Writer, res ladoBundleResponse) error {
	lines := []string{fmt.Sprintf("LADO keeps approval bundle %s as a proposal; nothing is approved.", res.ID)}
	if res.SupersededCount > 0 {
		lines = append(lines, fmt.Sprintf("It replaces your %d earlier open proposal(s).", res.SupersededCount))
	}
	for _, item := range res.Items {
		line := fmt.Sprintf("  stage %d  %s  %s  r%d", item.Stage, ladoBundleTaskLabel(item.Issue, item.TaskID), item.Title, item.RevisionNumber)
		if item.Risk != "" {
			line += "  risk " + item.Risk
		}
		if item.IssueChanged {
			line += "  (the issue changed since the plan; the card leaves it out by default)"
		}
		lines = append(lines, line)
	}
	if len(res.After) > 0 {
		waits := make([]string, 0, len(res.After))
		for _, a := range res.After {
			waits = append(waits, ladoBundleTaskLabel(a.Issue, a.TaskID))
		}
		lines = append(lines, "  every task waits for "+strings.Join(waits, ", "))
	}
	lines = append(lines, "The developer approves it from the approval card in the chat. Do not say the plans are approved.")
	_, err := fmt.Fprintln(out, strings.Join(lines, "\n"))
	return err
}

func ladoBundleTaskLabel(issue, task string) string {
	if issue != "" {
		return issue
	}
	return task
}
