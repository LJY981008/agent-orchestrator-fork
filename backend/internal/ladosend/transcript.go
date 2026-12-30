// Package ladosend decides, before a tool runs, whether a LADO session's tool
// call is the last step of sending a message or making a refund (issue #282).
// It reads only the call and the end of the session's own transcript; the
// daemon decides whether the developer allowed the action.
package ladosend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"
)

const (
	transcriptTailBytes = 8 << 20
	transcriptChunk     = 1 << 20
	resultWait          = time.Second
	resultPoll          = 50 * time.Millisecond
)

type toolEvent struct {
	id     string
	name   string
	input  json.RawMessage
	result string
	done   bool
}

type transcriptRecord struct {
	IsSidechain bool   `json:"isSidechain"`
	AgentID     string `json:"agentId"`
	Message     struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type transcriptBlock struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	Text      string          `json:"text"`
}

func loadToolEvents(ctx context.Context, call Call) ([]toolEvent, error) {
	deadline := time.Now().Add(resultWait)
	for {
		events, err := readToolEvents(ctx, call)
		if err != nil {
			return nil, err
		}
		events = dropCurrentCall(events, call)
		if len(events) == 0 || events[len(events)-1].done || !time.Now().Before(deadline) {
			return events, nil
		}
		timer := time.NewTimer(min(resultPoll, time.Until(deadline)))
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

func readToolEvents(ctx context.Context, call Call) ([]toolEvent, error) {
	path, err := transcriptFile(call)
	if err != nil {
		return nil, err
	}
	data, err := readTail(ctx, path, transcriptTailBytes)
	if err != nil {
		return nil, err
	}
	return parseToolEvents(data, call.AgentID), nil
}

func transcriptFile(call Call) (string, error) {
	path := call.TranscriptPath
	if strings.TrimSpace(path) == "" {
		return "", errors.New("the hook gave no transcript path")
	}
	if call.AgentID == "" {
		return path, nil
	}
	if strings.ContainsAny(call.AgentID, `/\`) || strings.Contains(call.AgentID, "..") {
		return "", fmt.Errorf("the hook gave an unusable agent id %q", call.AgentID)
	}
	own := "agent-" + call.AgentID + ".jsonl"
	if filepath.Base(path) == own {
		return path, nil
	}
	return filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents", own), nil
}

func readTail(ctx context.Context, path string, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := os.Open(path) //nolint:gosec // the hook payload names the session's own transcript
	if err != nil {
		return nil, fmt.Errorf("open transcript: %w", err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat transcript: %w", err)
	}
	offset := max(info.Size()-limit, 0)
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek transcript: %w", err)
	}
	var buf bytes.Buffer
	chunk := make([]byte, transcriptChunk)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, err := f.Read(chunk)
		buf.Write(chunk[:n])
		if errors.Is(err, io.EOF) || int64(buf.Len()) >= limit {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read transcript: %w", err)
		}
	}
	data := buf.Bytes()
	if offset > 0 {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		} else {
			data = nil
		}
	}
	return data, nil
}

func parseToolEvents(data []byte, agentID string) []toolEvent {
	var events []toolEvent
	index := map[string]int{}
	for line := range bytes.SplitSeq(data, []byte{'\n'}) {
		if !bytes.Contains(line, []byte(`"tool_use"`)) && !bytes.Contains(line, []byte(`"tool_result"`)) {
			continue
		}
		var rec transcriptRecord
		if json.Unmarshal(line, &rec) != nil {
			continue
		}
		if agentID == "" && rec.IsSidechain || agentID != "" && rec.AgentID != "" && rec.AgentID != agentID {
			continue
		}
		var blocks []transcriptBlock
		if json.Unmarshal(rec.Message.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			switch b.Type {
			case "tool_use":
				if b.ID == "" {
					continue
				}
				index[b.ID] = len(events)
				events = append(events, toolEvent{id: b.ID, name: b.Name, input: b.Input})
			case "tool_result":
				if i, ok := index[b.ToolUseID]; ok {
					events[i].result = resultText(b.Content)
					events[i].done = true
				}
			}
		}
	}
	return events
}

func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []transcriptBlock
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	parts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func dropCurrentCall(events []toolEvent, call Call) []toolEvent {
	if call.ToolUseID != "" {
		for i, e := range events {
			if e.id == call.ToolUseID {
				return events[:i]
			}
		}
		return events
	}
	if n := len(events); n > 0 && !events[n-1].done && events[n-1].name == call.ToolName && sameJSON(events[n-1].input, call.ToolInput) {
		return events[:n-1]
	}
	return events
}

func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

func stoppedByHook(result string) bool {
	return strings.Contains(result, DenyPrefix) || strings.HasPrefix(result, "PreToolUse:") && strings.Contains(result, "hook error")
}
