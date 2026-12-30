package ladoproposal

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// The keys of the run's orchestrator notices.
const (
	conversationsNoticeKey = "rule_conversations:"
	proposedNoticeKey      = "rule_proposed:"
)

const (
	conversationsNoticeKo = "다음 정기 실행부터 규칙 제안이 이 프로젝트의 개발자 대화도 읽습니다. 끄려면 설정 › 규칙 › 규칙 제안 실행에서 정기 실행을 끕니다."
	conversationsNoticeEn = "From the next scheduled run, rule proposals also read this project's developer chats. To stop it, turn off Scheduled runs in Settings › Rules › Rule proposal runs."
	proposedNoticeKo      = "규칙 제안 %d건이 승인을 기다립니다(설정 › 규칙 › 규칙 제안)"
	proposedNoticeEn      = "%d rule proposals wait for approval (Settings › Rules › Rule proposals)"
)

func conversationsNoticePrefix(projectID domain.ProjectID) string {
	return conversationsNoticeKey + string(projectID) + ":"
}

// readsChats reports whether the run reads the developer's chats. A manual
// run does. A scheduled run does only once a notice that chats are read
// reached the project's orchestrator; until then it adds that notice when
// none is waiting, and reads none.
func (s *Service) readsChats(ctx context.Context, run *domain.LadoRuleProposalRun, at time.Time) bool {
	if run.Trigger != domain.LadoRuleRunSchedule {
		return true
	}
	if s.deps.Notices == nil {
		return false
	}
	notices, err := s.deps.Notices.ListLadoOrchestratorNotices(ctx, run.ProjectID)
	if err != nil {
		s.deps.Log.Warn("lado rule proposal run: read the notices", "project", run.ProjectID, "err", err)
		return false
	}
	prefix := conversationsNoticePrefix(run.ProjectID)
	waiting := false
	for _, n := range notices {
		if !strings.HasPrefix(n.Key, prefix) {
			continue
		}
		if !n.SentAt.IsZero() {
			return true
		}
		if n.DroppedAt.IsZero() {
			waiting = true
		}
	}
	if !waiting {
		s.addNotice(ctx, run, prefix+string(run.ID), noticeLine(ladoNoticeText(s.language(ctx), conversationsNoticeKo, conversationsNoticeEn)), at)
	}
	return false
}

// notifyProposed tells the orchestrator, once per run, how many proposals
// the run stored and their names.
func (s *Service) notifyProposed(ctx context.Context, run *domain.LadoRuleProposalRun, names []string, at time.Time) {
	if s.deps.Notices == nil || len(names) == 0 {
		return
	}
	quoted := make([]string, 0, len(names))
	for _, name := range names {
		if name = strings.Join(strings.Fields(name), " "); name != "" {
			quoted = append(quoted, fmt.Sprintf("%q", name))
		}
	}
	text := fmt.Sprintf(ladoNoticeText(s.language(ctx), proposedNoticeKo, proposedNoticeEn), len(names))
	if len(quoted) > 0 {
		text += ": " + strings.Join(quoted, ", ")
	}
	s.addNotice(ctx, run, proposedNoticeKey+string(run.ID), noticeLine(text), at)
}

// addNotice adds one notice; a failed one is only logged.
func (s *Service) addNotice(ctx context.Context, run *domain.LadoRuleProposalRun, key, text string, at time.Time) {
	_, err := s.deps.Notices.AddLadoOrchestratorNotice(ctx, domain.LadoOrchestratorNotice{
		ProjectID: run.ProjectID, Key: key, Text: text, OccurredAt: at,
	})
	if err != nil {
		s.deps.Log.Warn("lado rule proposal run: add the notice", "run", run.ID, "project", run.ProjectID, "key", key, "err", err)
	}
}

// noticeLine is a notice with LADO's prefix, cut to LadoNoticeMaxRunes.
func noticeLine(text string) string {
	line := domain.LadoNoticePrefix + text
	if utf8.RuneCountInString(line) > domain.LadoNoticeMaxRunes {
		line = string([]rune(line)[:domain.LadoNoticeMaxRunes-1]) + "…"
	}
	return line
}

// ladoNoticeText picks the Korean wording for Korean or an unknown language,
// and the English one otherwise.
func ladoNoticeText(lang domain.LadoResponseLanguage, ko, en string) string {
	if lang == domain.LadoResponseLanguageKorean || !lang.Valid() {
		return ko
	}
	return en
}
