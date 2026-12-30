package cli

// LADO fork (#282): `ao lado permit request`, the developer's permission for
// several messages or refunds asked for at once, before the send gate stops
// each one (lado_send_gate.go). The daemon shows the request as one card; the
// developer allows it in the desktop app, and each item passes the gate once.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

// ladoSendPermitRequest mirrors the request body of POST /lado/send-permits.
type ladoSendPermitRequest struct {
	SessionID string         `json:"sessionId"`
	Items     []ladoSendItem `json:"items"`
}

// ladoSendPermitResponse is the part of the daemon's answer the CLI prints.
type ladoSendPermitResponse struct {
	Permit struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Items  []struct {
			ladoSendItem
			Used bool `json:"used"`
		} `json:"items"`
	} `json:"permit"`
}

func newLadoPermitCommand(ctx *commandContext) *cobra.Command {
	permit := &cobra.Command{
		Use:   "permit",
		Short: "Ask the developer to allow messages or refunds before the send gate stops them",
	}
	var asJSON bool
	request := &cobra.Command{
		Use:   "request",
		Short: `Ask for one permission covering the messages or refunds read from stdin as {"items":[...]}`,
		Long: `Reads {"items":[{"kind","via","place","page","to","toKnown","content","summary"}]} from stdin.
kind is message or refund, via is browser, tool or command, place is the host, tool name or program,
to is who receives it and content is what goes out, one "name: value" line per field typed.
The developer allows the request in the Orchestrator desktop app; until then each item is still refused.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			session := strings.TrimSpace(os.Getenv("AO_SESSION_ID"))
			if !sessionIDPattern.MatchString(session) {
				return usageError{errors.New("usage: run this inside the LADO session that sends (AO_SESSION_ID is not set)")}
			}
			raw, err := readLadoSubmission(cmd)
			if err != nil {
				return err
			}
			var body struct {
				Items []ladoSendItem `json:"items"`
			}
			if err := json.Unmarshal(raw, &body); err != nil {
				return usageError{fmt.Errorf(`read the items: want JSON {"items":[...]}: %w`, err)}
			}
			if len(body.Items) == 0 {
				return usageError{errors.New(`usage: {"items":[...]} needs at least one item`)}
			}
			var res ladoSendPermitResponse
			if err := ctx.postJSON(cmd.Context(), "lado/send-permits", ladoSendPermitRequest{SessionID: session, Items: body.Items}, &res); err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), res)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(),
				"LADO made permission request %s for %d items (%s). The developer allows it in the Orchestrator desktop app; a message tells you when. Send nothing before then.\n",
				res.Permit.ID, len(res.Permit.Items), res.Permit.Status)
			return err
		},
	}
	ctx.bindJSON(request, &asJSON)
	permit.AddCommand(request)
	return permit
}
