package cli

// LADO fork: `ao lado features`, which reads which LADO features are on in a
// project and what waits for the developer in each (issue #278). An
// orchestrator reads it before it suggests a change to the harness.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
)

// ladoFeature mirrors controllers.LadoFeatureResponse.
type ladoFeature struct {
	ID       string `json:"id"`
	Purpose  string `json:"purpose"`
	State    string `json:"state"`
	Scope    string `json:"scope"`
	Mode     string `json:"mode"`
	Waiting  int    `json:"waiting"`
	Material int    `json:"material"`
	Settings string `json:"settings"`
	Error    string `json:"error"`
}

// ladoFeatures mirrors controllers.LadoFeaturesResponse.
type ladoFeatures struct {
	ProjectID string        `json:"projectId"`
	LadoMode  bool          `json:"ladoMode"`
	Features  []ladoFeature `json:"features"`
	ReadAt    time.Time     `json:"readAt"`
}

func newLadoFeaturesCommand(ctx *commandContext) *cobra.Command {
	var project string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "features",
		Short: "Read which LADO features are on in a project and what waits for the developer",
		Long: "Read every LADO feature of a project: whether it is on, the results waiting for the developer, the " +
			"material piled up while it is off, and where in the app the developer changes it. Read it before you " +
			"suggest a change to the harness or to how work runs. The answer holds counts only. Without --project it " +
			"uses AO_PROJECT_ID, then the project that holds the current folder.",
		Args: ladoNoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			details, err := ctx.resolveTaskProject(cmd.Context(), project)
			if err != nil {
				return err
			}
			var raw json.RawMessage
			if err := ctx.getJSON(cmd.Context(), "lado/projects/"+url.PathEscape(details.ID)+"/features", &raw); err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), raw)
			}
			var res ladoFeatures
			if err := json.Unmarshal(raw, &res); err != nil {
				return fmt.Errorf("decode the LADO features: %w", err)
			}
			return writeLadoFeatures(cmd.OutOrStdout(), res)
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "Project id (defaults to AO_PROJECT_ID, then the current folder's project)")
	ctx.bindJSON(cmd, &asJSON)
	return cmd
}

func writeLadoFeatures(out io.Writer, res ladoFeatures) error {
	if !res.LadoMode {
		_, err := fmt.Fprintf(out, "LADO mode is off in %s, so it has no LADO features.\n", res.ProjectID)
		return err
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "FEATURE\tSTATE\tSCOPE\tMODE\tWAITING\tMATERIAL\tSETTINGS"); err != nil {
		return err
	}
	for _, f := range res.Features {
		state := f.State
		if f.Error != "" {
			state += " (" + f.Error + ")"
		}
		if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%d\t%s\n", f.ID, state, f.Scope, ladoOrDash(f.Mode),
			f.Waiting, f.Material, f.Settings); err != nil {
			return err
		}
	}
	return tw.Flush()
}
