package ladocontext

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// maxTranscriptLine bounds one JSONL line. A line with a large tool result
// can pass the scanner's default 64 KiB.
const maxTranscriptLine = 64 << 20

// Usage is what the first assistant message of a transcript records. The
// first call is Input + CacheCreation + CacheRead: every token the model read
// before it answered, cached or not.
type Usage struct {
	Input         int64 `json:"inputTokens"`
	CacheCreation int64 `json:"cacheCreationInputTokens"`
	CacheRead     int64 `json:"cacheReadInputTokens"`
	Output        int64 `json:"outputTokens"`
}

// FirstCall is the tokens the first model call read.
func (u Usage) FirstCall() int64 { return u.Input + u.CacheCreation + u.CacheRead }

// ProjectKey is the folder name Claude Code keeps a working folder's
// transcripts under in its projects folder: every character other than an
// ASCII letter or digit becomes '-'.
func ProjectKey(cwd string) string {
	var b strings.Builder
	b.Grow(len(cwd))
	for i := 0; i < len(cwd); i++ {
		c := cwd[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			b.WriteByte(c)
		} else {
			b.WriteByte('-')
		}
	}
	return b.String()
}

// ErrNoTranscript is returned when no transcript fits the session.
var ErrNoTranscript = errors.New("no transcript for the session")

// Transcript is the file PickTranscript chose and how.
type Transcript struct {
	Path string `json:"path"`
	// Exact is true when the file is named after the Claude session id. A
	// file picked by time may belong to another session in the same folder.
	Exact bool `json:"exact"`
}

// PickTranscript chooses the transcript of one session in dir, a folder of
// Claude Code transcripts (projects/<ProjectKey(cwd)>). With a Claude session
// id it takes "<id>.jsonl" and nothing else, so another session that ran in
// the same folder, a restore or a restart is not measured instead. Without
// an id it takes the file whose first record is the earliest at or after
// createdAt.
func PickTranscript(dir, claudeSessionID string, createdAt time.Time) (Transcript, error) {
	if id := strings.TrimSpace(claudeSessionID); id != "" {
		if strings.ContainsAny(id, `/\`) || id == "." || id == ".." {
			return Transcript{}, ErrNoTranscript
		}
		path := filepath.Join(dir, id+".jsonl")
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return Transcript{}, ErrNoTranscript
		}
		return Transcript{Path: path, Exact: true}, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Transcript{}, ErrNoTranscript
	}
	type candidate struct {
		path string
		at   time.Time
	}
	var found []candidate
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		at, ok := firstTimestamp(path)
		if !ok || at.Before(createdAt) {
			continue
		}
		found = append(found, candidate{path: path, at: at})
	}
	if len(found) == 0 {
		return Transcript{}, ErrNoTranscript
	}
	sort.Slice(found, func(i, j int) bool {
		if !found[i].at.Equal(found[j].at) {
			return found[i].at.Before(found[j].at)
		}
		return found[i].path < found[j].path
	})
	return Transcript{Path: found[0].path}, nil
}

// transcriptLine is the part of a JSONL record these functions read.
type transcriptLine struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Message   *struct {
		Role  string `json:"role"`
		Usage *struct {
			Input         int64 `json:"input_tokens"`
			CacheCreation int64 `json:"cache_creation_input_tokens"`
			CacheRead     int64 `json:"cache_read_input_tokens"`
			Output        int64 `json:"output_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

func newScanner(r io.Reader) *bufio.Scanner {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 1<<20), maxTranscriptLine)
	return sc
}

// firstTimestamp is the time of the first record with a timestamp.
func firstTimestamp(path string) (time.Time, bool) {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}, false
	}
	defer func() { _ = f.Close() }()
	sc := newScanner(f)
	for sc.Scan() {
		var line transcriptLine
		if json.Unmarshal(sc.Bytes(), &line) != nil || line.Timestamp == "" {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, line.Timestamp)
		if err != nil {
			continue
		}
		return at, true
	}
	return time.Time{}, false
}

// FirstUsage reads the usage of the first assistant message with usage in a
// JSONL transcript. ok is false when there is none yet.
func FirstUsage(r io.Reader) (Usage, bool, error) {
	sc := newScanner(r)
	for sc.Scan() {
		var line transcriptLine
		if json.Unmarshal(sc.Bytes(), &line) != nil {
			continue
		}
		if line.Type != "assistant" || line.Message == nil || line.Message.Usage == nil {
			continue
		}
		u := line.Message.Usage
		return Usage{Input: u.Input, CacheCreation: u.CacheCreation, CacheRead: u.CacheRead, Output: u.Output}, true, nil
	}
	return Usage{}, false, sc.Err()
}

// FirstUsageOf reads FirstUsage from a file.
func FirstUsageOf(path string) (Usage, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return Usage{}, false, err
	}
	defer func() { _ = f.Close() }()
	return FirstUsage(f)
}
