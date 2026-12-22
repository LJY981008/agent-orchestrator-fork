// Package ladoskillscan finds, in one session's conversation file, the reads
// of the skills a LADO plan named (#236). It reads on from where the last
// pass stopped, like ladousage's compaction counter, and counts a read only
// from the tool record: a Skill tool call, a Read of a SKILL.md, or a shell
// command that reads the file, each only once its result came back without
// an error. What the worker wrote in prose never counts.
//
// The package holds no store and no clock: the caller keeps the State it
// returns (it is JSON) and passes it back on the next pass.
package ladoskillscan

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// Kind is the harness that wrote the conversation file.
type Kind string

const (
	// KindClaude is a Claude Code transcript (assistant tool_use, user
	// tool_result records).
	KindClaude Kind = "claude"
	// KindCodex is a Codex rollout (function_call and its output, or a
	// command execution event with an exit code).
	KindCodex Kind = "codex"
)

// How a skill was read.
const (
	HowSkillTool = "skill_tool"
	HowFileRead  = "file_read"
	HowShellRead = "shell_read"
)

// Target is one skill to look for. Reading any one of its paths counts.
// Paths are SKILL.md paths relative to the session's work folder, such as
// ".claude/skills/verify/SKILL.md"; the same skill may live under both
// .claude/skills and .agents/skills. In a project of several repositories
// (#239) a path starts with its repository's folder, such as
// "back/.claude/skills/verify/SKILL.md".
//
// Rivals are the SKILL.md paths, in the same form, of the skills of the
// same folder name in the project's other repositories. A read the scanner
// cannot tell apart from a read of a rival is ambiguous: a relative path
// inside the repository (".claude/skills/verify/SKILL.md" after
// "cd back"), or a Skill tool call by the bare name. With no rivals both
// are reads, as they are in a single repository.
type Target struct {
	Name   string
	Paths  []string
	Rivals []string
}

// Hit is one read of a target. Path is the file read (for a Skill tool call,
// the target's path the tool loads). Ambiguous marks a command that named
// the path but is not a known read, or whose result the scanner could not
// tell: the caller shows it as unconfirmed, not as read.
type Hit struct {
	Name      string    `json:"name"`
	Path      string    `json:"path,omitempty"`
	How       string    `json:"how"`
	At        time.Time `json:"at"`
	Ambiguous bool      `json:"ambiguous,omitempty"`
}

// PendingCall is a tool call that touched a target and whose result was not
// in the file yet. Its hits count once the result says it succeeded.
type PendingCall struct {
	ID   string `json:"id"`
	Hits []Hit  `json:"hits"`
}

// State is where the next pass goes on from. It is JSON so the caller can
// store it as is.
type State struct {
	// Offset is the byte offset after the last whole line read.
	Offset int64 `json:"offset"`
	// Pending holds at most maxPending calls, the oldest dropped first.
	Pending []PendingCall `json:"pending,omitempty"`
	// ToolCalls counts the tool calls the file recorded so far. A file read
	// to its end with no tool call at all is one whose format the scanner
	// may not understand; the caller can show that as a problem rather than
	// as "not read". It is an addition to the plan's contract and may be
	// ignored.
	ToolCalls int64 `json:"toolCalls,omitempty"`
}

// maxPending bounds State.Pending.
const maxPending = 200

// maxReadPerPass bounds how much of one file one pass reads; the rest is read
// on the next passes. A variable so tests can lower it.
var maxReadPerPass int64 = 64 << 20

// Scan reads file from prev.Offset to its last whole line, at most 64 MiB,
// and returns the reads of targets it found, at most one per target: the
// first sure read, or else the first ambiguous one. A file shorter than
// prev.Offset was replaced and is read again from its start, with no
// pending calls. A missing file returns an error that matches
// os.ErrNotExist; the caller keeps prev then.
func Scan(ctx context.Context, file string, kind Kind, targets []Target, prev State) ([]Hit, State, error) {
	if kind != KindClaude && kind != KindCodex {
		return nil, prev, errors.Errorf("scan skill reads in %s: unknown kind %q", file, kind)
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, prev, errors.Errorf("scan skill reads: %w", err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, prev, errors.Errorf("scan skill reads: %w", err)
	}
	st := prev
	st.Pending = clonePending(prev.Pending)
	if info.Size() < st.Offset || st.Offset < 0 {
		st = State{}
	}
	if info.Size() == st.Offset {
		return nil, st, nil
	}
	if _, err := f.Seek(st.Offset, io.SeekStart); err != nil {
		return nil, prev, errors.Errorf("scan skill reads in %s: %w", file, err)
	}
	sc := newScanner(kind, targets, st)
	start := st.Offset
	r := bufio.NewReaderSize(io.LimitReader(f, maxReadPerPass), 64<<10)
	for {
		if err := ctx.Err(); err != nil {
			return nil, prev, err
		}
		line, err := r.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			// A partial last line, or the pass's limit: read it next time.
			// A single line longer than the limit would stop the scanner
			// for good, so it is skipped; its tail then fails to decode.
			if sc.state.Offset == start && int64(len(line)) >= maxReadPerPass {
				sc.state.Offset += int64(len(line))
			}
			break
		}
		if err != nil {
			return nil, prev, errors.Errorf("scan skill reads in %s: %w", file, err)
		}
		sc.state.Offset += int64(len(line))
		sc.line(bytes.TrimSpace(line))
	}
	return sc.finish()
}

func clonePending(in []PendingCall) []PendingCall {
	if len(in) == 0 {
		return nil
	}
	out := make([]PendingCall, len(in))
	for i, call := range in {
		out[i] = PendingCall{ID: call.ID, Hits: append([]Hit(nil), call.Hits...)}
	}
	return out
}

// scanner holds one pass's progress.
type scanner struct {
	kind    Kind
	targets []Target
	markers [][]byte
	state   State
	hits    []Hit
}

func newScanner(kind Kind, targets []Target, st State) *scanner {
	return &scanner{kind: kind, targets: targets, markers: lineMarkers(kind, targets), state: st}
}

// line handles one whole line of the file.
func (s *scanner) line(line []byte) {
	if len(line) == 0 {
		return
	}
	switch s.kind {
	case KindClaude:
		s.claudeLine(line)
	case KindCodex:
		s.codexLine(line)
	}
}

// interesting reports whether line can carry a call that touches a target or
// the result of a pending call, so the others are not decoded.
func (s *scanner) interesting(line []byte) bool {
	for _, m := range s.markers {
		if bytes.Contains(line, m) {
			return true
		}
	}
	return s.pendingIn(line)
}

func (s *scanner) pendingIn(line []byte) bool {
	for _, call := range s.state.Pending {
		if call.ID != "" && bytes.Contains(line, []byte(call.ID)) {
			return true
		}
	}
	return false
}

// call records a call's hits: kept pending until its result comes back.
func (s *scanner) call(id string, hits []Hit) {
	if len(hits) == 0 {
		return
	}
	if id == "" {
		// A call with no id can never be matched with its result.
		for _, h := range hits {
			h.Ambiguous = true
			s.hits = append(s.hits, h)
		}
		return
	}
	s.state.Pending = append(s.state.Pending, PendingCall{ID: id, Hits: hits})
	if over := len(s.state.Pending) - maxPending; over > 0 {
		s.state.Pending = append([]PendingCall(nil), s.state.Pending[over:]...)
	}
}

// resultOutcome is what a call's result says about it.
type resultOutcome int

const (
	resultFailed resultOutcome = iota
	resultSucceeded
	resultUnknown
)

// result settles a pending call. It reports whether id was pending.
func (s *scanner) result(id string, outcome resultOutcome, at time.Time) bool {
	for i, call := range s.state.Pending {
		if call.ID != id {
			continue
		}
		s.state.Pending = append(s.state.Pending[:i:i], s.state.Pending[i+1:]...)
		s.settle(call.Hits, outcome, at)
		return true
	}
	return false
}

// settle adds the hits of a call whose outcome is known.
func (s *scanner) settle(hits []Hit, outcome resultOutcome, at time.Time) {
	if outcome == resultFailed {
		return
	}
	for _, h := range hits {
		if !at.IsZero() {
			h.At = at
		}
		if outcome == resultUnknown {
			h.Ambiguous = true
		}
		s.hits = append(s.hits, h)
	}
}

// finish returns the pass's hits, one per target, and the next state.
func (s *scanner) finish() ([]Hit, State, error) {
	if len(s.state.Pending) == 0 {
		s.state.Pending = nil
	}
	var out []Hit
	index := map[string]int{}
	for _, h := range s.hits {
		i, seen := index[h.Name]
		switch {
		case !seen:
			index[h.Name] = len(out)
			out = append(out, h)
		case out[i].Ambiguous && !h.Ambiguous:
			out[i] = h
		}
	}
	return out, s.state, nil
}

// recordTime parses a record's timestamp, zero when it has none.
func recordTime(raw string) time.Time {
	at, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}
	}
	return at.UTC()
}
