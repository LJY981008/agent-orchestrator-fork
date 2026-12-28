package controllers

import (
	"strings"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// ladoMessageLineWindow is how many bytes of a long line ladoLatestMessageLine
// reads first; it doubles while the line's head decides nothing.
const ladoMessageLineWindow = 1 << 10

// ladoMessageFence opens or closes a markdown code block; such a line is skipped.
const ladoMessageFence = "```"

// ladoMessageLineDecided is how many runes a line's head must give before the
// rest of the line can no longer change the capped line. Where the head is cut,
// half of a "**" or "__" and the space before it may differ from the whole line,
// so two runes past latestMessageMaxRunes keep the first latestMessageMaxRunes.
const ladoMessageLineDecided = latestMessageMaxRunes + 2

var ladoMessageMarkup = strings.NewReplacer("**", "", "__", "", "`", "")

// ladoLatestMessageLine is latestMessageLine's rule read only as far as it
// decides: lines are taken one at a time and stop at the first readable one,
// and a long line is read from its head, a window that doubles until it is a
// fence, gives a line long enough to be capped, or reaches the line's end. A
// stored prompt can be tens of KB on one line, and the list shows 160 runes.
func ladoLatestMessageLine(text string) string {
	for {
		line, rest, more := strings.Cut(text, "\n")
		if out, ok := ladoMessageFromLine(line); ok {
			return out
		}
		if !more {
			return ""
		}
		text = rest
	}
}

// ladoMessageFromLine is one raw line's readable text, and whether it is one.
// "\n" never sits inside a UTF-8 sequence, so cleaning control characters per
// line equals cleaning the whole text first.
func ladoMessageFromLine(line string) (string, bool) {
	for n := ladoMessageLineWindow; n < len(line); n *= 2 {
		head := strings.TrimSpace(domain.SanitizeControlChars(line[:ladoMessageRuneCut(line, n)]))
		if strings.HasPrefix(head, ladoMessageFence) {
			return "", false
		}
		if out := ladoMessagePlain(head); utf8.RuneCountInString(out) >= ladoMessageLineDecided {
			return ladoMessageCap(out), true
		}
	}
	line = strings.TrimSpace(domain.SanitizeControlChars(line))
	if strings.HasPrefix(line, ladoMessageFence) {
		return "", false
	}
	if line = ladoMessagePlain(line); line == "" {
		return "", false
	}
	return ladoMessageCap(line), true
}

// ladoMessagePlain drops a trimmed line's leading markdown markers and inline
// emphasis and folds its whitespace.
func ladoMessagePlain(line string) string {
	line = strings.TrimLeft(line, "#>*-+ \t")
	if strings.ContainsAny(line, "*_`") {
		line = ladoMessageMarkup.Replace(line)
	}
	return strings.Join(strings.Fields(line), " ")
}

// ladoMessageCap is domain.CapSingleLine(line, latestMessageMaxRunes-1) for a
// line ladoMessagePlain gave. Such a line is valid UTF-8, since
// SanitizeControlChars replaces invalid bytes, and has no line break or outer
// space, so only the rune cap is left to do.
func ladoMessageCap(line string) string {
	runes := 0
	for i := range line {
		if runes == latestMessageMaxRunes-1 {
			return line[:i] + "…"
		}
		runes++
	}
	return line
}

// ladoMessageRuneCut moves n back to the start of the UTF-8 sequence it falls
// in, so the head decodes as the whole line does. With no start byte in the
// three bytes before, no valid sequence spans n and n is kept.
func ladoMessageRuneCut(line string, n int) int {
	for back := 0; back <= utf8.UTFMax-1; back++ {
		if utf8.RuneStart(line[n-back]) {
			return n - back
		}
	}
	return n
}
