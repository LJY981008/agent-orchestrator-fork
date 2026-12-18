// Package ladocontext measures what a LADO worker carries into its first
// model call (#187): the size of each "## " section of the AO system prompt,
// what the worker's Claude config home holds (Markdown, skills, agents,
// commands, plugins, MCP servers, auto memory) and the usage the first
// assistant message of its transcript records. It only reads files; the
// `ao lado context` command puts its results in a table per role.
package ladocontext

import (
	"strings"
	"unicode/utf8"
)

// KnowledgeHeading is the heading of the LADO project knowledge section,
// whose "### " subsections (the index of notes by kind) are measured apart.
const KnowledgeHeading = "## Project knowledge (LADO)"

// Size is the size of a piece of text: bytes, characters and an estimate of
// tokens.
type Size struct {
	Bytes     int `json:"bytes"`
	Chars     int `json:"chars"`
	EstTokens int `json:"estTokens"`
}

// SizeOf measures text. The token estimate is one token per four bytes of
// ASCII and one per character otherwise, a rough figure for comparing
// sections, not a count; the first call's usage is the real count.
func SizeOf(text string) Size {
	ascii := 0
	other := 0
	for _, r := range text {
		if r < utf8.RuneSelf {
			ascii++
		} else {
			other++
		}
	}
	return Size{Bytes: len(text), Chars: ascii + other, EstTokens: (ascii+3)/4 + other}
}

// Add sums two sizes.
func (s Size) Add(o Size) Size {
	return Size{Bytes: s.Bytes + o.Bytes, Chars: s.Chars + o.Chars, EstTokens: s.EstTokens + o.EstTokens}
}

// Section is one "## " section of a system prompt, from its heading line up
// to the next "## " heading. The text before the first heading is a section
// with an empty heading. Subsections are the "### " parts of the knowledge
// section only, with the text before the first one as an empty heading.
type Section struct {
	Heading     string    `json:"heading"`
	Size        Size      `json:"size"`
	Subsections []Section `json:"subsections,omitempty"`
}

// PromptSections splits a system prompt into its "## " sections and measures
// each. Lines inside fenced code blocks are not headings.
func PromptSections(text string) []Section {
	parts := splitHeadings(text, "## ")
	out := make([]Section, 0, len(parts))
	for _, p := range parts {
		sec := Section{Heading: p.heading, Size: SizeOf(p.text)}
		if p.heading == KnowledgeHeading {
			for _, sub := range splitHeadings(p.text, "### ") {
				sec.Subsections = append(sec.Subsections, Section{Heading: sub.heading, Size: SizeOf(sub.text)})
			}
		}
		out = append(out, sec)
	}
	return out
}

// PromptTotal is the size of the whole prompt.
func PromptTotal(sections []Section) Size {
	var total Size
	for _, s := range sections {
		total = total.Add(s.Size)
	}
	return total
}

type headingPart struct {
	heading string
	text    string
}

// splitHeadings cuts text at lines that start with prefix (outside fenced
// code). Each part keeps its heading line and its trailing newline, so the
// parts put back together are the text.
func splitHeadings(text, prefix string) []headingPart {
	var parts []headingPart
	start := 0
	heading := ""
	fenced := false
	offset := 0
	for offset < len(text) {
		end := strings.IndexByte(text[offset:], '\n')
		line := text[offset:]
		next := len(text)
		if end >= 0 {
			line = text[offset : offset+end]
			next = offset + end + 1
		}
		trimmed := strings.TrimRight(line, "\r")
		if strings.HasPrefix(strings.TrimSpace(trimmed), "```") {
			fenced = !fenced
		}
		if !fenced && strings.HasPrefix(trimmed, prefix) {
			if offset > start || heading != "" {
				parts = append(parts, headingPart{heading: heading, text: text[start:offset]})
			}
			start = offset
			heading = strings.TrimSpace(trimmed)
		}
		offset = next
	}
	if len(text) > start || heading != "" {
		parts = append(parts, headingPart{heading: heading, text: text[start:]})
	}
	return parts
}
