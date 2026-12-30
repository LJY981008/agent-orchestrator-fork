package domain

// LADO fork (#192): the shape of a LADO worker's needs-input question. The
// note's first line is one question the developer can answer without reading
// on: not empty, at most LadoAskQuestionMaxFirstLine characters, ending in "?"
// (or the full-width "？"). A question about something risky starts with the
// "[risk]" or "[위험]" mark. The lines below carry the options, the
// recommendation, what happens without an answer and the background; the
// workers' instructions ask for them, and the Ask tab folds the background.
// The report service refuses a needs-input report of a LADO Ask worker whose
// first line breaks the shape, or that has no recommendation line above the
// background (#280; "Recommendation: none" when there is none), so the Ask
// list can offer the recommendation as a one-press answer
// (ladoask.CheckReport).

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

const (
	// LadoAskQuestionMaxFirstLine caps the question's first line, the risk
	// mark included, in characters (runes).
	LadoAskQuestionMaxFirstLine = 140
	// LadoAskQuestionFormatCode is the apierr code of a needs-input report
	// refused for its question's shape.
	LadoAskQuestionFormatCode = "LADO_ASK_QUESTION_FORMAT"
)

// The problems CheckLadoAskQuestion finds, as LadoAskQuestionError.Problem.
const (
	// LadoAskQuestionEmpty: the first line is empty once the risk mark is
	// taken off.
	LadoAskQuestionEmpty = "empty"
	// LadoAskQuestionTooLong: the first line is longer than
	// LadoAskQuestionMaxFirstLine.
	LadoAskQuestionTooLong = "too_long"
	// LadoAskQuestionNotQuestion: the first line does not end in "?" or "？".
	LadoAskQuestionNotQuestion = "not_question"
	// LadoAskQuestionNoRecommendation: no recommendation line comes before
	// the background (CheckLadoAskRecommendation).
	LadoAskQuestionNoRecommendation = "no_recommendation"
)

// The risk marks a question's first line may start with. The ASCII mark is
// matched without regard to case; the workers' instructions teach it.
const (
	LadoAskRiskMark   = "[risk]"
	ladoAskRiskMarkKo = "[위험]"
)

// LadoAskStuckSentence sends a system problem away from the developer. The
// workers' question form section and the report service's refusal of a
// needs-input note both say it word for word.
const LadoAskStuckSentence = "A tool, permission or precondition error is not a question for the developer: report it with `ao report --stuck`."

// ErrLadoAskQuestionFormat is what every LadoAskQuestionError matches.
var ErrLadoAskQuestionFormat = errors.New("needs-input question is not in the LADO question shape")

// LadoAskQuestionError is why CheckLadoAskQuestion or
// CheckLadoAskRecommendation refused a note. Problem is one of
// LadoAskQuestionEmpty, LadoAskQuestionTooLong, LadoAskQuestionNotQuestion
// and LadoAskQuestionNoRecommendation; Length is the first line's length in
// characters, the risk mark included. It matches ErrLadoAskQuestionFormat.
type LadoAskQuestionError struct {
	Problem string
	Length  int
}

func (e *LadoAskQuestionError) Error() string {
	return ErrLadoAskQuestionFormat.Error() + ": " + e.Problem
}

// Unwrap makes the error match ErrLadoAskQuestionFormat.
func (e *LadoAskQuestionError) Unwrap() error { return ErrLadoAskQuestionFormat }

// LadoAskQuestionFirstLine is a note's first line: the text before the first
// "\n", without a trailing "\r" and without white space around it. The risk
// mark, if any, stays.
func LadoAskQuestionFirstLine(note string) string {
	line, _, _ := strings.Cut(note, "\n")
	return strings.TrimSpace(strings.TrimSuffix(line, "\r"))
}

// LadoAskQuestionRisky reports whether a note's first line starts with a risk
// mark: "[risk]" in any ASCII case, or "[위험]".
func LadoAskQuestionRisky(note string) bool {
	_, ok := cutLadoAskRiskMark(LadoAskQuestionFirstLine(note))
	return ok
}

// cutLadoAskRiskMark takes a leading risk mark off line, and reports whether
// there was one.
func cutLadoAskRiskMark(line string) (string, bool) {
	if len(line) >= len(LadoAskRiskMark) && strings.EqualFold(line[:len(LadoAskRiskMark)], LadoAskRiskMark) {
		return line[len(LadoAskRiskMark):], true
	}
	if rest, ok := strings.CutPrefix(line, ladoAskRiskMarkKo); ok {
		return rest, true
	}
	return line, false
}

// CheckLadoAskQuestion checks a needs-input note's first line: not empty once
// the risk mark is taken off, at most LadoAskQuestionMaxFirstLine characters
// with the mark, and ending in "?" or "？". The lines below are not checked.
// A refusal is a *LadoAskQuestionError.
func CheckLadoAskQuestion(note string) error {
	line := LadoAskQuestionFirstLine(note)
	length := utf8.RuneCountInString(line)
	rest, _ := cutLadoAskRiskMark(line)
	switch {
	case strings.TrimSpace(rest) == "":
		return errors.Errorf("%w", &LadoAskQuestionError{Problem: LadoAskQuestionEmpty, Length: length})
	case length > LadoAskQuestionMaxFirstLine:
		return errors.Errorf("%w", &LadoAskQuestionError{Problem: LadoAskQuestionTooLong, Length: length})
	case !strings.HasSuffix(line, "?") && !strings.HasSuffix(line, "？"):
		return errors.Errorf("%w", &LadoAskQuestionError{Problem: LadoAskQuestionNotQuestion, Length: length})
	}
	return nil
}

// LadoAskNoteExample is a needs-input note in the LADO question shape. The
// workers' question form section and the report service's refusal both show
// it, so a refused worker can send its note again at once.
const LadoAskNoteExample = "Should the cache key include the locale?\n" +
	"Options: yes (one entry per locale) / no (one shared entry)\n" +
	"Recommendation: include the locale, the pages differ by locale.\n" +
	"If no answer: the work waits.\n" +
	"Background: <what you found>"

// LadoAskRecommendationNone is what a recommendation line says when the
// worker recommends no choice (#280).
const LadoAskRecommendationNone = "none"

var (
	ladoAskRecommendationLabel = regexp.MustCompile(`(?i)^\s*(?:recommendation|권장|추천)\s*[:：](.*)$`)
	ladoAskBackgroundLabel     = regexp.MustCompile(`(?i)^\s*(?:background|배경)\s*[:：]`)
)

// ladoAskRecommendationLine finds the first "Recommendation:", "권장:" or
// "추천:" line below the question and above the "Background:" line, and
// returns its value without white space around it. ok is false when the note
// has no such line.
func ladoAskRecommendationLine(note string) (value string, ok bool) {
	_, rest, _ := strings.Cut(note, "\n")
	for _, line := range strings.Split(rest, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if ladoAskBackgroundLabel.MatchString(line) {
			return "", false
		}
		if m := ladoAskRecommendationLabel.FindStringSubmatch(line); m != nil {
			return strings.TrimSpace(m[1]), true
		}
	}
	return "", false
}

// LadoAskRecommendation is the answer a note's recommendation line offers, as
// the Ask list sends it with one press (#280). It is empty when the note has
// no recommendation line, when the line is empty and when it says "none" or
// "없음".
func LadoAskRecommendation(note string) string {
	value, _ := ladoAskRecommendationLine(note)
	bare := strings.TrimRight(value, ".。")
	if strings.EqualFold(bare, LadoAskRecommendationNone) || bare == "없음" {
		return ""
	}
	return value
}

// CheckLadoAskRecommendation refuses a needs-input note with no recommendation
// line above its background, as a *LadoAskQuestionError with Problem
// LadoAskQuestionNoRecommendation. A line that says "none" passes: the worker
// recommends no choice.
func CheckLadoAskRecommendation(note string) error {
	if _, ok := ladoAskRecommendationLine(note); ok {
		return nil
	}
	length := utf8.RuneCountInString(LadoAskQuestionFirstLine(note))
	return errors.Errorf("%w", &LadoAskQuestionError{Problem: LadoAskQuestionNoRecommendation, Length: length})
}
