package ladoskillscan

// Claude Code transcripts (checked against real transcripts of Claude Code
// 2.1.33x). A tool call is a content block of an assistant record:
//
//	{"type":"assistant","isSidechain":false,"timestamp":"...","message":{"content":[
//	  {"type":"tool_use","id":"toolu_1","name":"Skill","input":{"skill":"verify"}}]}}
//
// and its result a content block of a later user record:
//
//	{"type":"user","timestamp":"...","message":{"content":[
//	  {"type":"tool_result","tool_use_id":"toolu_1","content":"Launching skill: verify"}]}}
//
// with "is_error":true when the call failed (a missing file, a command that
// exited non-zero, a denied permission). Claude Code also writes the request
// it sends as "api-request-blob" records holding the same blocks; only the
// assistant and user records count, so a call is not seen twice.

import (
	"bytes"
	"encoding/json"
	"time"
)

var (
	claudeAssistant = []byte(`"type":"assistant"`)
	claudeToolUse   = []byte(`"type":"tool_use"`)
	claudeSidechain = []byte(`"isSidechain":true`)
)

type claudeRecord struct {
	Type      string `json:"type"`
	Sidechain bool   `json:"isSidechain"`
	Timestamp string `json:"timestamp"`
	Message   struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type claudeBlock struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
}

type claudeInput struct {
	Skill    string `json:"skill"`
	FilePath string `json:"file_path"`
	Command  string `json:"command"`
}

func (s *scanner) claudeLine(line []byte) {
	if bytes.Contains(line, claudeAssistant) && !bytes.Contains(line, claudeSidechain) {
		s.state.ToolCalls += int64(bytes.Count(line, claudeToolUse))
	}
	if !s.interesting(line) {
		return
	}
	var rec claudeRecord
	if json.Unmarshal(line, &rec) != nil || rec.Sidechain {
		return
	}
	if rec.Type != "assistant" && rec.Type != "user" {
		return
	}
	var blocks []claudeBlock
	if json.Unmarshal(rec.Message.Content, &blocks) != nil {
		return // a plain text message
	}
	at := recordTime(rec.Timestamp)
	for _, b := range blocks {
		switch {
		case rec.Type == "assistant" && b.Type == "tool_use":
			s.call(b.ID, claudeCallHits(b, s.targets, at))
		case rec.Type == "user" && b.Type == "tool_result":
			outcome := resultSucceeded
			if b.IsError {
				outcome = resultFailed
			}
			s.result(b.ToolUseID, outcome, at)
		}
	}
}

// claudeCallHits returns the targets one tool call reads, if it succeeds.
func claudeCallHits(b claudeBlock, targets []Target, at time.Time) []Hit {
	var in claudeInput
	if json.Unmarshal(b.Input, &in) != nil {
		return nil
	}
	switch b.Name {
	case "Skill":
		return skillToolHits(in.Skill, targets, at)
	case "Read":
		return fileHits(in.FilePath, HowFileRead, targets, at)
	case "Bash":
		return shellHits(in.Command, targets, at)
	}
	return nil
}
