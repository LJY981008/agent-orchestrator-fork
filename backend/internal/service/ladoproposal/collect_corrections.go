package ladoproposal

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/projectmemo"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladologwatch"
)

// correctionWords only order the corrections a run reads; they never drop one.
var correctionWords = []string{
	"말고", "이미", "요청하지", "하지 마", "하지마", "아니라", "왜 ", "다시", "잘못", "틀렸",
	"don't", "do not", "already", "instead", "not what", "wrong", "stop ", "again",
}

// collectCorrections turns the developer's messages into correction signals,
// one per message that is left once LADO's notices and slash commands are
// dropped, quote lines and code fences are taken out, and the rest is
// between LadoRuleCorrectionMinRunes and LadoRuleCorrectionMaxRunes long.
// Secrets and personal data are masked before the text is cut to
// LadoRuleEvidenceExcerptMax.
func collectCorrections(messages []domain.LadoRuleConversationMessage) []domain.LadoRuleEvidence {
	var out []domain.LadoRuleEvidence
	seen := map[string]bool{}
	for _, m := range messages {
		if m.ID == "" || seen[m.ID] {
			continue
		}
		text, ok := correctionText(m.Text)
		if !ok {
			continue
		}
		seen[m.ID] = true
		at := m.CreatedAt
		out = append(out, domain.LadoRuleEvidence{
			Kind:       domain.LadoRuleEvidenceCorrection,
			SignalKey:  domain.LadoRuleCorrectionSignalKey(m.ID),
			TaskID:     m.TaskID,
			Excerpt:    text,
			OccurredAt: &at,
		})
	}
	return out
}

// correctionText is a message's text as a correction, or false when the
// message is no correction.
func correctionText(text string) (string, bool) {
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, strings.TrimSpace(domain.LadoNoticePrefix)) || strings.HasPrefix(trimmed, "/") {
		return "", false
	}
	var kept []string
	fence := ""
	for _, line := range strings.Split(trimmed, "\n") {
		head := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(head, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(head, "```") || strings.HasPrefix(head, "~~~") {
			fence = head[:3]
			continue
		}
		if strings.HasPrefix(head, ">") {
			continue
		}
		kept = append(kept, line)
	}
	cleaned := strings.TrimSpace(strings.Join(kept, "\n"))
	if n := utf8.RuneCountInString(cleaned); n < domain.LadoRuleCorrectionMinRunes || n > domain.LadoRuleCorrectionMaxRunes {
		return "", false
	}
	cleaned = ladologwatch.Redact(projectmemo.Redact(cleaned), nil)
	return domain.ClipLadoRuleText(cleaned, domain.LadoRuleEvidenceExcerptMax), true
}

// prioritizedCorrections orders the corrections for the input: first those
// written after the newest active rule version, then those with a
// correction word, each newest first.
func prioritizedCorrections(corrections []domain.LadoRuleEvidence, rules activeRules) []domain.LadoRuleEvidence {
	var applied time.Time
	for _, rule := range rules {
		if rule.Version.CreatedAt.After(applied) {
			applied = rule.Version.CreatedAt
		}
	}
	rank := func(e domain.LadoRuleEvidence) int {
		r := 0
		if e.OccurredAt != nil && e.OccurredAt.After(applied) {
			r += 2
		}
		lower := strings.ToLower(e.Excerpt)
		if slices.ContainsFunc(correctionWords, func(w string) bool { return strings.Contains(lower, w) }) {
			r++
		}
		return r
	}
	out := slices.Clone(corrections)
	slices.SortStableFunc(out, func(a, b domain.LadoRuleEvidence) int {
		if ra, rb := rank(a), rank(b); ra != rb {
			return rb - ra
		}
		return occurredAt(b).Compare(occurredAt(a))
	})
	return out
}

func occurredAt(e domain.LadoRuleEvidence) time.Time {
	if e.OccurredAt == nil {
		return time.Time{}
	}
	return *e.OccurredAt
}

// correctionTexts are the excerpts of the corrections among the evidence.
func correctionTexts(evidence []domain.LadoRuleEvidence) []string {
	var out []string
	for _, e := range evidence {
		if e.Kind == domain.LadoRuleEvidenceCorrection {
			out = append(out, e.Excerpt)
		}
	}
	return out
}

// signalSize is the size of a signal's prompt form.
func signalSize(e domain.LadoRuleEvidence) (int, error) {
	data, err := json.Marshal(promptSignal(e))
	if err != nil {
		return 0, errors.Errorf("encode the signal %s: %w", e.SignalKey, err)
	}
	return len(data) + 1, nil
}

// fitPrefix is how many signals of the list, from the first, fit in budget,
// and their size.
func fitPrefix(list []domain.LadoRuleEvidence, budget int) (int, int, error) {
	used := 0
	for i, e := range list {
		size, err := signalSize(e)
		if err != nil {
			return 0, 0, err
		}
		if used+size > budget {
			return i, used, nil
		}
		used += size
	}
	return len(list), used, nil
}

// allocate fits the review and verify signals and the corrections in
// budget: half each, and what one side leaves the other may use. A run that
// fits nothing keeps one signal, as cutToSize does. It returns the work
// list, review signals first, and how many signals it left out.
func allocate(review, corrections []domain.LadoRuleEvidence, budget int) ([]domain.LadoRuleEvidence, int, error) {
	if len(corrections) == 0 {
		work, err := cutToSize(review, budget)
		if err != nil {
			return nil, 0, err
		}
		return work, len(review) - len(work), nil
	}
	if len(review) == 0 {
		work, err := cutToSize(corrections, budget)
		if err != nil {
			return nil, 0, err
		}
		return work, len(corrections) - len(work), nil
	}
	half := budget / 2
	nr, usedR, err := fitPrefix(review, half)
	if err != nil {
		return nil, 0, err
	}
	nc, usedC, err := fitPrefix(corrections, budget-half)
	if err != nil {
		return nil, 0, err
	}
	left := budget - usedR - usedC
	more, usedMore, err := fitPrefix(review[nr:], left)
	if err != nil {
		return nil, 0, err
	}
	nr += more
	more, _, err = fitPrefix(corrections[nc:], left-usedMore)
	if err != nil {
		return nil, 0, err
	}
	nc += more
	if nr+nc == 0 {
		nr = 1
	}
	work := append(slices.Clone(review[:nr]), corrections[:nc]...)
	return work, len(review) + len(corrections) - len(work), nil
}
