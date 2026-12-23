package domain

// LADO fork: the skills section of a worker's evidence file (#236). A single
// or integration worker writes, under `skills:` in lado/evidence.md, the
// skills it read beyond the plan (extra), the skills that say something
// wrong (updates) and the skills that should exist (candidates). A part
// worker writes the same as fixed lines of its done report, which the
// integration worker moves into the evidence file. LADO stores the section
// as the session's waiting skill notes (LadoSkillNote); it never enters the
// verification record or its hash.

import (
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	// LadoSkillReportMaxItems is the most entries of each kind a report
	// keeps; the rest are dropped.
	LadoSkillReportMaxItems = 20
	// LadoSkillReportMaxRunes is the most characters a report keeps of one
	// line; a longer line is cut.
	LadoSkillReportMaxRunes = 200
)

// LadoSkillReport is what a worker reported of the project's skills.
type LadoSkillReport struct {
	// Extra names the skills the worker read beyond the plan's.
	Extra []string
	// Updates are the skills that say something wrong.
	Updates []LadoSkillUpdate
	// Candidates are the skills that should exist.
	Candidates []LadoSkillCandidate
}

// LadoSkillUpdate is one wrong statement of a skill: Wrong what the skill
// says, Right what is true now, with a path.
type LadoSkillUpdate struct {
	// Repo is the repository the worker wrote (#239), as LadoSkillNote.Repo;
	// "" when it wrote none.
	Repo  string
	Skill string
	Wrong string
	Right string
}

// LadoSkillCandidate is a skill that should exist: Name the proposed name,
// Covers the behaviour it would hold.
type LadoSkillCandidate struct {
	// Repo is the repository the worker wrote (#239), as LadoSkillNote.Repo;
	// "" when it wrote none.
	Repo   string
	Name   string
	Covers string
}

// Empty reports a report with no entry.
func (r LadoSkillReport) Empty() bool {
	return len(r.Extra) == 0 && len(r.Updates) == 0 && len(r.Candidates) == 0
}

// CleanLadoSkillReport returns the entries of r LADO keeps, in order: each
// name as LadoStepSkills reads one (backticks and a leading "/" off, "없음",
// "none" and "-" dropped), each text on one line and cut to
// LadoSkillReportMaxRunes, and at most LadoSkillReportMaxItems of each kind.
// An entry without its name, an update without its wrong statement, a
// repeat, and an entry in which LadoKnowledgeSecret finds a credential form
// are dropped. An entry's Repo is kept as ladoSkillReportRepo cleans it, and
// two entries of different repositories are not repeats. Its lists are
// empty, not nil.
func CleanLadoSkillReport(r LadoSkillReport) LadoSkillReport {
	out := LadoSkillReport{Extra: []string{}, Updates: []LadoSkillUpdate{}, Candidates: []LadoSkillCandidate{}}
	for _, raw := range r.Extra {
		name := ladoSkillName(raw)
		if name == "" || ladoSkillReportSecret(raw) || len(out.Extra) >= LadoSkillReportMaxItems || slices.Contains(out.Extra, name) {
			continue
		}
		out.Extra = append(out.Extra, name)
	}
	for _, raw := range r.Updates {
		update := LadoSkillUpdate{Repo: ladoSkillReportRepo(raw.Repo), Skill: ladoSkillName(raw.Skill), Wrong: ladoSkillReportText(raw.Wrong), Right: ladoSkillReportText(raw.Right)}
		if update.Skill == "" || update.Wrong == "" || ladoSkillReportSecret(raw.Repo, raw.Skill, raw.Wrong, raw.Right) ||
			len(out.Updates) >= LadoSkillReportMaxItems || slices.ContainsFunc(out.Updates, func(u LadoSkillUpdate) bool {
			return u.Repo == update.Repo && u.Skill == update.Skill && u.Wrong == update.Wrong
		}) {
			continue
		}
		out.Updates = append(out.Updates, update)
	}
	for _, raw := range r.Candidates {
		candidate := LadoSkillCandidate{Repo: ladoSkillReportRepo(raw.Repo), Name: ladoSkillName(raw.Name), Covers: ladoSkillReportText(raw.Covers)}
		if candidate.Name == "" || ladoSkillReportSecret(raw.Repo, raw.Name, raw.Covers) ||
			len(out.Candidates) >= LadoSkillReportMaxItems || slices.Contains(out.Candidates, candidate) {
			continue
		}
		out.Candidates = append(out.Candidates, candidate)
	}
	return out
}

// Notes are the report's entries as the session's waiting skill notes, in
// the order updates, candidates, extra reads. A candidate's Covers is its
// note's Wrong. An update's and a candidate's Repo is its note's, as the
// worker wrote it; an extra read has none, its name may name one
// ("back/verify"). The store gives each its ID and times.
func (r LadoSkillReport) Notes(project ProjectID, task LadoTaskID, session SessionID) []LadoSkillNote {
	notes := make([]LadoSkillNote, 0, len(r.Updates)+len(r.Candidates)+len(r.Extra))
	note := func(kind LadoSkillNoteKind, repo, skill, wrong, right string) LadoSkillNote {
		return LadoSkillNote{ProjectID: project, TaskID: task, SessionID: session, Kind: kind, Repo: repo, Skill: skill, Wrong: wrong, Right: right, State: LadoSkillNoteWaiting}
	}
	for _, u := range r.Updates {
		notes = append(notes, note(LadoSkillNoteUpdate, u.Repo, u.Skill, u.Wrong, u.Right))
	}
	for _, c := range r.Candidates {
		notes = append(notes, note(LadoSkillNoteCandidate, c.Repo, c.Name, c.Covers, ""))
	}
	for _, name := range r.Extra {
		notes = append(notes, note(LadoSkillNoteExtra, "", name, "", ""))
	}
	return notes
}

// ladoSkillReportRepo is a repository a report wrote, as a folder: spaces,
// backticks and a trailing "/" off, "./" as LadoSkillRepoRoot. A value with a
// space, a backslash, a ".." part, an absolute path, or longer than
// LadoSkillReportMaxRunes is no folder and gives "". It does not check that
// the workspace registers it: the caller does, against its skill list.
func ladoSkillReportRepo(raw string) string {
	repo := strings.Trim(strings.TrimSpace(raw), "`")
	repo = strings.TrimRight(repo, "/")
	switch {
	case repo == "":
		return ""
	case repo == LadoSkillRepoRoot:
		return LadoSkillRepoRoot
	case utf8.RuneCountInString(repo) > LadoSkillReportMaxRunes, !utf8.ValidString(repo),
		strings.ContainsAny(repo, " \t\n\\"), strings.HasPrefix(repo, "/"):
		return ""
	}
	for _, part := range strings.Split(repo, "/") {
		if part == "" || part == "." || part == ".." {
			return ""
		}
	}
	return repo
}

// ladoSkillReportText is a report's text on one line, cut to
// LadoSkillReportMaxRunes.
func ladoSkillReportText(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if !utf8.ValidString(text) {
		return ""
	}
	if utf8.RuneCountInString(text) > LadoSkillReportMaxRunes {
		text = string([]rune(text)[:LadoSkillReportMaxRunes]) + "…"
	}
	return text
}

// ladoSkillReportSecret reports whether any of an entry's texts, as the
// worker wrote them, holds a common credential form.
func ladoSkillReportSecret(texts ...string) bool {
	for _, text := range texts {
		if LadoKnowledgeSecret([]byte(text)) != "" {
			return true
		}
	}
	return false
}
