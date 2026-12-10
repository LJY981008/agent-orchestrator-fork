package ladoqueue

// The contract section of a part worker's prompt (#154, docs/LJY-PRD/TDD.md
// §5.4). A plan split into parts fixes the contract the parts agree on in its
// `## 계약` section (#127), so that parts in the same phase build both sides
// at once against fakes. The part prompt brings that section forward, with
// the parts of the worker's phase, the worker's own steps and what to do with
// the contract. A plan without a contract section gets the prompt it got
// before.

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

const (
	// partContractMaxBytes caps the contract body the section copies; the
	// whole plan follows the section, so a cut loses nothing.
	partContractMaxBytes = 4096
	// partBriefMaxBytes caps a title or a step sentence in the section.
	partBriefMaxBytes = 240
	// partContractSectionMaxBytes is what the whole section stays under,
	// with the most parts, the longest titles and the longest steps.
	partContractSectionMaxBytes = 10240
)

// partContractHeading heads the section.
const partContractHeading = "## The contract and the parts beside you"

// contractTitles are the headings, after "## ", that open a contract section:
// the designer writes 계약, and a plan in English writes Contract(s).
var contractTitles = []string{"계약", "Contract", "Contracts"}

// codeFence is an open fenced code block: its character and length.
type codeFence struct {
	char byte
	size int
}

// fenceRun splits a line, after at most three spaces of indent, into its
// leading run of ` or ~ and the rest. size is 0 when the line has no run.
func fenceRun(line string) (char byte, size int, rest string) {
	indent := 0
	for indent < len(line) && indent < 4 && line[indent] == ' ' {
		indent++
	}
	if indent > 3 || indent == len(line) {
		return 0, 0, ""
	}
	s := line[indent:]
	char = s[0]
	if char != '`' && char != '~' {
		return 0, 0, ""
	}
	for size < len(s) && s[size] == char {
		size++
	}
	return char, size, s[size:]
}

// openingFence is the fence a line opens: three or more ` or ~.
func openingFence(line string) (codeFence, bool) {
	char, size, _ := fenceRun(line)
	if size < 3 {
		return codeFence{}, false
	}
	return codeFence{char: char, size: size}, true
}

// closes says whether line closes the fence: the same character, at least as
// many, and nothing but spaces after them, as CommonMark has it.
func (f codeFence) closes(line string) bool {
	char, size, rest := fenceRun(line)
	return char == f.char && size >= f.size && strings.TrimSpace(rest) == ""
}

// atxHeading reads a Markdown ATX heading line: its level and its text, with
// the spaces around it and a closing run of # taken off.
func atxHeading(line string) (int, string, bool) {
	indent := 0
	for indent < len(line) && indent < 4 && line[indent] == ' ' {
		indent++
	}
	if indent > 3 {
		return 0, "", false
	}
	s := line[indent:]
	level := 0
	for level < len(s) && s[level] == '#' {
		level++
	}
	if level == 0 || level > 6 {
		return 0, "", false
	}
	rest := s[level:]
	if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		return 0, "", false
	}
	text := strings.TrimSpace(rest)
	if trimmed := strings.TrimRight(text, "#"); trimmed == "" {
		text = ""
	} else if trimmed != text && strings.TrimRight(trimmed, " \t") != trimmed {
		text = strings.TrimSpace(trimmed)
	}
	return level, text, true
}

// isContractTitle says whether a level 2 heading's text names the contract:
// one of contractTitles (Contract and Contracts in any case), alone or
// followed by a space, "(" or ":".
func isContractTitle(text string) bool {
	for _, title := range contractTitles {
		if len(text) < len(title) || !strings.EqualFold(text[:len(title)], title) {
			continue
		}
		if len(text) == len(title) {
			return true
		}
		switch text[len(title)] {
		case ' ', '\t', '(', ':':
			return true
		}
	}
	return false
}

// planContract is the first contract section of a plan's body: the lines
// after its `## 계약` heading up to the next level 1 or 2 heading, or the end.
// Headings inside fenced code blocks do not count. It is "" when the plan has
// no contract section or an empty one.
func planContract(body string) string {
	var (
		open    *codeFence
		inside  bool
		section []string
	)
	for _, line := range strings.Split(body, "\n") {
		if open != nil {
			if open.closes(line) {
				open = nil
			}
		} else if f, ok := openingFence(line); ok {
			open = &f
		} else if level, text, ok := atxHeading(line); ok && level <= 2 {
			if inside {
				break
			}
			if level == 2 && isContractTitle(text) {
				inside = true
				continue
			}
		}
		if inside {
			section = append(section, line)
		}
	}
	return strings.TrimSpace(strings.Join(section, "\n"))
}

// clipContract cuts s to at most limit bytes at its last line end, or at a rune
// boundary when its first line alone is longer. When the cut leaves a fenced
// code block open, a line closing it follows, so what comes after reads as
// text. The bool says whether s was cut.
func clipContract(s string, limit int) (string, bool) {
	if len(s) <= limit {
		return s, false
	}
	cut := s[:limit]
	if at := strings.LastIndexByte(cut, '\n'); at > 0 {
		cut = cut[:at]
	} else {
		end := limit
		for end > 0 && !utf8.RuneStart(s[end]) {
			end--
		}
		cut = s[:end]
	}
	cut = strings.ToValidUTF8(cut, "")
	var open *codeFence
	for _, line := range strings.Split(cut, "\n") {
		if open != nil {
			if open.closes(line) {
				open = nil
			}
		} else if f, ok := openingFence(line); ok {
			open = &f
		}
	}
	if open != nil {
		cut += "\n" + strings.Repeat(string(open.char), open.size)
	}
	return cut, true
}

// clipBrief is s on one line, cut to partBriefMaxBytes at a rune boundary.
func clipBrief(s string) string {
	s = oneLine(s)
	if len(s) <= partBriefMaxBytes {
		return s
	}
	end := partBriefMaxBytes
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end]
}

// briefStepList names at most LadoPlanPartMaxSteps step numbers, and how many
// more there are.
func briefStepList(steps []int) string {
	if len(steps) <= domain.LadoPlanPartMaxSteps {
		return stepList(steps)
	}
	return fmt.Sprintf("%s and %d more", stepList(steps[:domain.LadoPlanPartMaxSteps]), len(steps)-domain.LadoPlanPartMaxSteps)
}

// siblingStatus says where a part of the worker's phase is.
func siblingStatus(state domain.LadoPartState) string {
	switch state {
	case domain.LadoPartMerged:
		return "It is already merged into your branch: build on its real code, not on a fake."
	case domain.LadoPartDone, domain.LadoPartMerging, domain.LadoPartConflict:
		return "It is finished but not yet merged into your branch."
	default:
		return "It is being built beside you and is not in your branch."
	}
}

// contractSection is the part prompt's contract section for part: the parts
// of its phase in the plan, the parts of later phases, its own steps, the
// contract and what to do with it. The phases come from the parsed plan, as
// when the run started; the titles, steps and states from the run's parts.
// A part the plan does not name gets the section without the parts.
func contractSection(plan domain.LadoPlan, contract string, part domain.LadoTaskPart, parts []domain.LadoTaskPart) string {
	byID := map[string]domain.LadoTaskPart{}
	for _, p := range parts {
		byID[p.PartID] = p
	}
	var b strings.Builder
	b.WriteString(partContractHeading + "\n\n")
	b.WriteString("The plan below fixes a contract: what its parts agree on, such as types, APIs, schemas or messages, so that the parts of one phase can build both sides at the same time.\n\n")

	waitBeside := false
	if siblings, later, known := phaseParts(plan, part.PartID); known {
		if len(siblings) == 0 {
			b.WriteString("No other part runs in your phase.\n")
		} else {
			b.WriteString("The other parts of your phase:\n\n")
			for _, sibling := range siblings {
				title, steps := sibling.Title, sibling.Steps
				state := domain.LadoPartState("")
				if run, ok := byID[sibling.ID]; ok {
					if run.Title != "" {
						title = run.Title
					}
					if len(run.Steps) > 0 {
						steps = run.Steps
					}
					state = run.State
				}
				if state != domain.LadoPartMerged {
					waitBeside = true
				}
				fmt.Fprintf(&b, "- `%s` (%s): steps %s. %s\n", sibling.ID, clipBrief(title), briefStepList(steps), siblingStatus(state))
			}
		}
		if len(later) > 0 {
			ids := codeList(later)
			if len(later) == 1 {
				fmt.Fprintf(&b, "\nPart %s starts after the parts it depends on are merged; it is not running beside you, so do not wait for it.\n", ids)
			} else {
				fmt.Fprintf(&b, "\nParts %s start after the parts they depend on are merged; they are not running beside you, so do not wait for them.\n", ids)
			}
		}
		b.WriteString("\n")
	}

	var mine []string
	for _, n := range part.Steps {
		if n >= 1 && n <= len(plan.Steps) {
			mine = append(mine, fmt.Sprintf("- Step %d: %s", n, clipBrief(plan.Steps[n-1])))
		}
	}
	if len(mine) > 0 {
		b.WriteString("Your steps:\n\n")
		for i, line := range mine {
			if i == domain.LadoPlanPartMaxSteps {
				fmt.Fprintf(&b, "- and %d more steps: read them in the plan below.\n", len(mine)-i)
				break
			}
			b.WriteString(line + "\n")
		}
		b.WriteString("\n")
	}

	clipped, cut := clipContract(contract, partContractMaxBytes)
	b.WriteString("The contract, as the plan writes it:\n\n<contract>\n")
	b.WriteString(clipped)
	b.WriteString("\n</contract>\n")
	if cut {
		fmt.Fprintf(&b, "(The contract was cut at %d bytes: read the whole contract section in the plan below.)\n", partContractMaxBytes)
	}

	b.WriteString("\nWhat to do with it:\n\n")
	b.WriteString("- First find which side of the contract your steps build: the side that defines a type or the side that uses it, the server of an API or its client, the writer of a schema or its reader.\n")
	b.WriteString("- Then build that side exactly as written: the same names, fields, types and messages.\n")
	b.WriteString("- Do not change the contract. If your steps cannot be done without changing it, run `ao report --needs-input --note \"<the change and why>\"` and wait.\n")
	if waitBeside {
		b.WriteString("- Do not wait for the parts beside you and do not build their side. Test your side against the fake or stub your steps name; when they name none, " +
			"keep the smallest fake of the contract inside your tests only, never in product code.\n")
	}
	b.WriteString("- In your done report, say which side of the contract you built and which fake or stub you tested against, so the integration worker can put the real side in its place.\n")
	return b.String()
}

// phaseParts are the plan's other parts in id's phase and the ids of the
// parts in later phases, both in the plan's order. known is false when the
// plan does not name id.
func phaseParts(plan domain.LadoPlan, id string) (siblings []domain.LadoPlanPart, later []string, known bool) {
	phases := domain.LadoPartPhases(plan.Parts)
	mine, known := phases[id]
	if !known {
		return nil, nil, false
	}
	for _, other := range plan.Parts {
		if other.ID == id {
			continue
		}
		switch phase := phases[other.ID]; {
		case phase == mine:
			siblings = append(siblings, other)
		case phase > mine:
			later = append(later, other.ID)
		}
	}
	return siblings, later, true
}
