package ladotask

// LADO fork: the browser section of an execution worker's standing
// instructions (issue #189). It points at LADO's built-in lado-browser skill
// and gives the three commands a worker needs most; the skill has the rest.

import (
	"context"
	"log/slog"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// browserSectionHeading heads the browser section.
const browserSectionHeading = "## Browser (LADO)"

// BrowserSandboxSentence is what the section and the skill tell a sandboxed
// Codex session.
const BrowserSandboxSentence = "A sandboxed Codex session (accept-edits or auto mode) cannot use it, and the wrapper says so: " +
	"do not work around it; write the verify run as `status: none` with that reason."

// BrowserSection is the browser section of skillPath for a worker whose role
// may open the isolated browser (domain.LadoBrowserEnabledFor: single, part
// and integration workers), or "". Whether the worker's project turned it off
// is PromptSource.BrowserSection's to ask.
func BrowserSection(skillPath string) string {
	if strings.TrimSpace(skillPath) == "" {
		return ""
	}
	return browserSectionHeading + "\n\n" +
		"You can open and check the app's pages with `ao lado browser`: the Playwright agent CLI in a headless browser of this session's own, " +
		"isolated under AO's data folder. It is not the developer's Chrome and not Claude in Chrome. " +
		"Read the skill at " + skillPath + " before the first use.\n\n" +
		"- Start the app first, then `ao lado browser open <url>` and `ao lado browser snapshot`, and act on the refs the snapshot shows.\n" +
		"- Save evidence with `ao lado browser screenshot --filename <artifact dir>/lado/verify/<name>.png` (an absolute path), register it with `ao artifact add`, and check `ao lado browser console error`.\n" +
		"- Run `ao lado browser close` before you report done.\n" +
		"- " + BrowserSandboxSentence
}

// BrowserSection is the browser section of sessionID's standing
// instructions: BrowserSection(p.BrowserSkill) for a worker whose role may
// open the browser and whose project keeps it on for that role (issue #193),
// "" for any other session or without BrowserSkill. A session or settings
// LADO cannot read leave the section out.
func (p PromptSource) BrowserSection(ctx context.Context, kind domain.SessionKind, sessionID domain.SessionID) string {
	if p.BrowserSkill == "" || kind != domain.KindWorker || p.Sessions == nil {
		return ""
	}
	leftOut := func(err error) string {
		log := p.Log
		if log == nil {
			log = slog.Default()
		}
		log.Warn("LADO left the browser section out of a session's instructions", "session", sessionID, "err", err)
		return ""
	}
	rec, found, err := p.Sessions.GetSession(ctx, sessionID)
	if err != nil {
		return leftOut(err)
	}
	if !found || !domain.LadoBrowserEnabledFor(rec.ClientRequestID) {
		return ""
	}
	var roles domain.LadoBrowserRoles
	if p.Settings != nil {
		settings, err := p.Settings.LadoProjectSettings(ctx, rec.ProjectID)
		if err != nil {
			return leftOut(err)
		}
		roles = settings.BrowserRoles
	}
	if !domain.LadoBrowserEnabledWith(rec.ClientRequestID, roles) {
		return ""
	}
	return BrowserSection(p.BrowserSkill)
}
