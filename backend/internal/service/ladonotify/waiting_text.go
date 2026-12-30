package ladonotify

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// WaitingFacts are a project's results waiting for the developer and the
// material piled up for its features that are off.
type WaitingFacts struct {
	// RuleProposals, RetireProposals and SkillProposals wait for approval.
	// RuleProposals counts the issue drafts too.
	RuleProposals, RetireProposals, SkillProposals int
	// Material counts the material piled up for each feature that is off,
	// by feature id.
	Material map[string]int
}

// Waiting reads the facts of the waiting and material notices.
type Waiting interface {
	WaitingFacts(ctx context.Context, projectID domain.ProjectID) (WaitingFacts, error)
	Projects(ctx context.Context) ([]domain.ProjectID, error)
}

const (
	ladoFeatureRuleProposals  = "rule_proposals"
	ladoFeatureSkillProposals = "skill_proposals"
	ladoFeatureSelfWatch      = "self_watch"
)

type materialWords struct {
	name, nameEn, what, whatEn, place, placeEn string
}

var materialFeatures = map[string]materialWords{
	ladoFeatureRuleProposals: {
		name: "규칙 제안", nameEn: "Rule proposals",
		what: "리뷰·검증 신호", whatEn: "review and verify signal(s)",
		place: "설정 › 규칙 › 규칙 제안 실행", placeEn: "Settings › Rules › Rule proposal runs",
	},
	ladoFeatureSkillProposals: {
		name: "스킬 제안", nameEn: "Skill proposals",
		what: "열린 스킬 노트", whatEn: "open skill note(s)",
		place: "프로젝트 설정 › LADO › 스킬 제안", placeEn: "Project settings › LADO › Skill proposals",
	},
	ladoFeatureSelfWatch: {
		name: "LADO 자가 감시", nameEn: "LADO self-watch",
		what: "최근 7일 자동화 실패", whatEn: "automation failure(s) in the last 7 days",
		place: "프로젝트 설정 › LADO › LADO 자가 감시", placeEn: "Project settings › LADO › LADO self-watch",
	},
}

func (f WaitingFacts) waitingTotal() int {
	return max(f.RuleProposals, 0) + max(f.RetireProposals, 0) + max(f.SkillProposals, 0)
}

func waitingNoticeIn(lang domain.LadoResponseLanguage, f WaitingFacts) string {
	korean := noticeKorean(lang)
	var counts, places []string
	if f.RuleProposals > 0 || f.RetireProposals > 0 {
		if f.RuleProposals > 0 {
			counts = append(counts, pick(korean, fmt.Sprintf("규칙 제안 %d개", f.RuleProposals), fmt.Sprintf("%d rule proposal(s)", f.RuleProposals)))
		}
		if f.RetireProposals > 0 {
			counts = append(counts, pick(korean, fmt.Sprintf("규칙 폐기 %d개", f.RetireProposals), fmt.Sprintf("%d rule retirement(s)", f.RetireProposals)))
		}
		places = append(places, pick(korean, "설정 › 규칙", "Settings › Rules"))
	}
	if f.SkillProposals > 0 {
		counts = append(counts, pick(korean, fmt.Sprintf("스킬 제안 %d개", f.SkillProposals), fmt.Sprintf("%d skill proposal(s)", f.SkillProposals)))
		places = append(places, pick(korean, "프로젝트 설정 › LADO", "Project settings › LADO"))
	}
	if korean {
		return noticeLine(fmt.Sprintf("승인 대기 — %s. %s에서 승인하거나 거절", strings.Join(counts, ", "), strings.Join(places, " 또는 ")))
	}
	return noticeLine(fmt.Sprintf("waiting for approval — %s. Decide in %s", strings.Join(counts, ", "), strings.Join(places, " or ")))
}

func materialNoticeIn(lang domain.LadoResponseLanguage, feature string, count int) string {
	korean := noticeKorean(lang)
	w, ok := materialFeatures[feature]
	if !ok {
		return noticeLine(pick(korean,
			fmt.Sprintf("꺼진 기능 %s 에 재료가 쌓임 — %d개", feature, count),
			fmt.Sprintf("%s is off and has material piling up — %d item(s)", feature, count)))
	}
	if korean {
		return noticeLine(fmt.Sprintf("꺼진 %s에 재료가 쌓임 — %s %d개. 켜려면 %s", w.name, w.what, count, w.place))
	}
	return noticeLine(fmt.Sprintf("%s is off and has material piling up — %d %s. Turn it on in %s", w.nameEn, count, w.whatEn, w.placeEn))
}

// noticeKorean mirrors domain's rule: Korean for ko and invalid values, English otherwise.
func noticeKorean(lang domain.LadoResponseLanguage) bool {
	return lang == domain.LadoResponseLanguageKorean || !lang.Valid()
}

func pick(korean bool, ko, en string) string {
	if korean {
		return ko
	}
	return en
}

func noticeLine(text string) string {
	line := domain.LadoNoticePrefix + text
	if utf8.RuneCountInString(line) > domain.LadoNoticeMaxRunes {
		line = string([]rune(line)[:domain.LadoNoticeMaxRunes-1]) + "…"
	}
	return line
}
