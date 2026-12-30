package ladoproposal

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// ladoRuleFailureKinds are the verification items whose failures are rule
// material: what a worker's change itself broke. The others (base branch,
// protection, review, evidence, database changes) say little about a rule a
// diff could keep.
var ladoRuleFailureKinds = []domain.LadoVerifyKind{
	domain.LadoVerifyCommands,
	domain.LadoVerifyRequiredChecks,
	domain.LadoVerifyPaths,
	domain.LadoVerifyCommitMessages,
}

// collectSignals turns a run's materials into its work list, one evidence
// per signal, each with the task of its PR: every review comment the store
// gave (the first of a human thread, or a human comment without one), then
// every failure of a material item, one per (PR, kind, name) from the PR's
// latest failing record. A record that does not decode is skipped.
func collectSignals(materials domain.LadoRuleMaterials) []domain.LadoRuleEvidence {
	work := make([]domain.LadoRuleEvidence, 0, len(materials.Comments)+len(materials.Failures))
	seen := map[string]int{}
	add := func(e domain.LadoRuleEvidence) {
		if i, ok := seen[e.SignalKey]; ok {
			// A later record of the same PR replaces the earlier one's text.
			work[i] = e
			return
		}
		seen[e.SignalKey] = len(work)
		work = append(work, e)
	}
	for _, c := range materials.Comments {
		if c.CommentID == "" || c.TaskID == "" || strings.TrimSpace(c.Body) == "" {
			continue
		}
		add(domain.LadoRuleEvidence{
			Kind:      domain.LadoRuleEvidenceReviewComment,
			SignalKey: domain.LadoRuleReviewSignalKey(c.PRURL, c.CommentID),
			TaskID:    c.TaskID,
			PRURL:     c.PRURL,
			URL:       c.URL,
			File:      c.File,
			Line:      c.Line,
			Excerpt:   domain.ClipLadoRuleText(c.Body, domain.LadoRuleEvidenceExcerptMax),
		})
	}
	for _, f := range materials.Failures {
		if f.TaskID == "" {
			continue
		}
		for _, failure := range verifyFailures(f.Content) {
			add(domain.LadoRuleEvidence{
				Kind:       domain.LadoRuleEvidenceVerifyFailure,
				SignalKey:  domain.LadoRuleVerifySignalKey(f.PRURL, failure.kind, failure.name),
				TaskID:     f.TaskID,
				PRURL:      f.PRURL,
				VerifyKind: failure.kind,
				VerifyName: failure.name,
				Excerpt:    domain.ClipLadoRuleText(failure.excerpt, domain.LadoRuleEvidenceExcerptMax),
			})
		}
	}
	return work
}

// verifyFailure is one failure of a verification item: the item kind, the
// check, command or code it failed on, and a line that says how.
type verifyFailure struct {
	kind    domain.LadoVerifyKind
	name    string
	excerpt string
}

// verifyFailures reads the failing material items of a record's content:
// each failed command by its name, each failed required check by its name,
// and the paths and commit message items by their code. A failing item
// without a failed command or check counts by its code.
func verifyFailures(content json.RawMessage) []verifyFailure {
	var record struct {
		Items []domain.LadoVerifyItem `json:"items"`
	}
	if err := json.Unmarshal(content, &record); err != nil {
		return nil
	}
	var out []verifyFailure
	for _, item := range record.Items {
		if item.Outcome != domain.LadoVerifyFail || !slices.Contains(ladoRuleFailureKinds, item.Kind) {
			continue
		}
		named := itemFailures(item)
		if len(named) == 0 && item.Code != "" {
			named = []verifyFailure{{kind: item.Kind, name: item.Code, excerpt: string(item.Kind) + " failed: " + item.Code}}
		}
		out = append(out, named...)
	}
	return out
}

func itemFailures(item domain.LadoVerifyItem) []verifyFailure {
	var out []verifyFailure
	switch item.Kind {
	case domain.LadoVerifyCommands:
		var d domain.LadoCommandsDetails
		if json.Unmarshal(item.Details, &d) != nil {
			return nil
		}
		for _, run := range d.Runs {
			switch domain.LadoCheckRunStatus(run.Status) {
			case domain.LadoCheckRunFailed, domain.LadoCheckRunError, domain.LadoCheckRunTimedOut:
			default:
				continue
			}
			if run.Name == "" {
				continue
			}
			excerpt := fmt.Sprintf("check command %q %s", run.Name, run.Status)
			if run.ExitCode != nil {
				excerpt += fmt.Sprintf(" (exit code %d)", *run.ExitCode)
			}
			out = append(out, verifyFailure{kind: item.Kind, name: run.Name, excerpt: excerpt})
		}
	case domain.LadoVerifyRequiredChecks:
		var d domain.LadoRequiredChecksDetails
		if json.Unmarshal(item.Details, &d) != nil {
			return nil
		}
		for _, check := range d.Checks {
			status := domain.PRCheckStatus(check.Status)
			if !check.Required || check.Name == "" || (status != domain.PRCheckFailed && status != domain.PRCheckCancelled) {
				continue
			}
			out = append(out, verifyFailure{kind: item.Kind, name: check.Name,
				excerpt: fmt.Sprintf("required CI check %q %s", check.Name, check.Status)})
		}
	case domain.LadoVerifyPaths:
		var d domain.LadoPathsDetails
		if json.Unmarshal(item.Details, &d) != nil || item.Code == "" {
			return nil
		}
		out = append(out, verifyFailure{kind: item.Kind, name: item.Code,
			excerpt: "changed protected paths: " + strings.Join(d.Protected, ", ")})
	case domain.LadoVerifyCommitMessages:
		var d domain.LadoCommitMessagesDetails
		if json.Unmarshal(item.Details, &d) != nil || item.Code == "" {
			return nil
		}
		var lines []string
		for _, c := range d.Commits {
			if c.Result != "" && c.Result != "ok" && c.Result != "pass" {
				lines = append(lines, fmt.Sprintf("%q: %s", c.Subject, c.Result))
			}
		}
		if d.PRTitle.Result != "" && d.PRTitle.Result != "ok" && d.PRTitle.Result != "pass" {
			lines = append(lines, fmt.Sprintf("PR title %q: %s", d.PRTitle.Text, d.PRTitle.Result))
		}
		out = append(out, verifyFailure{kind: item.Kind, name: item.Code,
			excerpt: "commit messages refused: " + strings.Join(lines, "; ")})
	}
	return out
}

// withoutCited leaves out the signals any of the proposals cites as
// evidence, whatever its state: a signal is evidence of one proposal at most,
// so a rejected proposal's evidence never makes another. A proposal closed
// because judging it again got no answer gives its signals back.
func withoutCited(work []domain.LadoRuleEvidence, proposals []domain.LadoRuleProposal) []domain.LadoRuleEvidence {
	cited := map[string]bool{}
	for _, p := range proposals {
		if p.State == domain.LadoRuleProposalSuperseded && p.DecisionReason == domain.LadoRuleSupersededRejudgeUnanswered {
			continue
		}
		for _, e := range p.Evidence {
			cited[e.SignalKey] = true
		}
	}
	out := make([]domain.LadoRuleEvidence, 0, len(work))
	for _, e := range work {
		if !cited[e.SignalKey] {
			out = append(out, e)
		}
	}
	return out
}

// signalKeys returns the work list's signal keys.
func signalKeys(work []domain.LadoRuleEvidence) []string {
	keys := make([]string, len(work))
	for i, e := range work {
		keys[i] = e.SignalKey
	}
	return keys
}

// prioritized orders the work list so what can repeat comes first: the
// inline review comments when they come from two tasks, and the failures of
// each (kind, name) that does; then the rest, in their order. Cutting the
// list at the input limit drops the rest first.
func prioritized(work []domain.LadoRuleEvidence) []domain.LadoRuleEvidence {
	type group struct {
		kind       domain.LadoRuleEvidenceKind
		verifyKind domain.LadoVerifyKind
		verifyName string
	}
	groupOf := func(e domain.LadoRuleEvidence) (group, bool) {
		switch {
		case e.Inline():
			return group{kind: e.Kind}, true
		case e.Kind == domain.LadoRuleEvidenceVerifyFailure:
			return group{kind: e.Kind, verifyKind: e.VerifyKind, verifyName: e.VerifyName}, true
		}
		return group{}, false
	}
	tasks := map[group]map[domain.LadoTaskID]bool{}
	for _, e := range work {
		if g, ok := groupOf(e); ok && e.TaskID != "" {
			if tasks[g] == nil {
				tasks[g] = map[domain.LadoTaskID]bool{}
			}
			tasks[g][e.TaskID] = true
		}
	}
	first := make([]domain.LadoRuleEvidence, 0, len(work))
	var rest []domain.LadoRuleEvidence
	for _, e := range work {
		if g, ok := groupOf(e); ok && len(tasks[g]) >= domain.LadoRuleMinTasks {
			first = append(first, e)
			continue
		}
		rest = append(rest, e)
	}
	return append(first, rest...)
}

// cutToSize keeps the longest prefix of the work list whose prompt form fits
// in maxBytes. One signal always fits, so a run never has an empty list from
// a long excerpt alone.
func cutToSize(work []domain.LadoRuleEvidence, maxBytes int) ([]domain.LadoRuleEvidence, error) {
	total := 0
	for i, e := range work {
		data, err := json.Marshal(promptSignal(e))
		if err != nil {
			return nil, errors.Errorf("encode the signal %s: %w", e.SignalKey, err)
		}
		total += len(data) + 1
		if total > maxBytes && i > 0 {
			return work[:i], nil
		}
	}
	return work, nil
}
