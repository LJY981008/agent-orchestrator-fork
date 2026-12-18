package cli

// LADO fork: `ao lado context`, which measures what LADO workers carry into
// their first model call (#187): the AO system prompt by section, what the
// session's Claude config home holds and the usage of the first assistant
// message in its transcript. It is a local tool: the sessions of a task come
// from the daemon's timings answer and everything else is read from the
// files and the database of this machine, which it opens read-only.

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladocontext"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladosetup"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

// ladoContextSession is one measured session.
type ladoContextSession struct {
	SessionID string `json:"sessionId"`
	Role      string `json:"role"`
	// Found is false when the database has no such session; nothing else is
	// measured then.
	Found  bool   `json:"found"`
	Kind   string `json:"kind,omitempty"`
	Folder string `json:"folder,omitempty"`
	// Prompt is the AO system prompt (prompts/<id>/system.md) by section.
	Prompt      []ladocontext.Section `json:"prompt,omitempty"`
	PromptTotal ladocontext.Size      `json:"promptTotal"`
	// LadoHome is true when the session has its own LADO Claude home; Home
	// is then that home, else the base Claude folder.
	LadoHome bool             `json:"ladoHome"`
	Home     ladocontext.Home `json:"home"`
	// Transcript and FirstUsage are the first model call, when there is one.
	Transcript *ladocontext.Transcript `json:"transcript,omitempty"`
	FirstUsage *ladocontext.Usage      `json:"firstUsage,omitempty"`
	FirstCall  int64                   `json:"firstCall"`
}

// ladoContextRole names a session's role from its client request id, the
// way the timings roles do, with the roles timings has no name for.
func ladoContextRole(clientRequestID string, kind domain.SessionKind) string {
	if _, role, _, ok := domain.ParseLadoPlanWorkerClientRequestID(clientRequestID); ok {
		if role == domain.LadoPlanRoleCritic {
			return "critic"
		}
		return "designer"
	}
	switch {
	case domain.IsLadoGardenerClientRequestID(clientRequestID):
		return "gardener"
	case domain.IsLadoJudgeClientRequestID(clientRequestID):
		return "judge"
	case domain.IsLadoPartReviewerClientRequestID(clientRequestID):
		return "part-review"
	case domain.IsLadoSelfAnalystClientRequestID(clientRequestID):
		return "selfwatch"
	}
	if r, ok := domain.ParseLadoRunClientRequestID(clientRequestID); ok {
		switch {
		case r.Resolve():
			return "resolve"
		case r.Role == domain.LadoRoleSingle:
			return "worker"
		default:
			return r.Role
		}
	}
	if domain.IsLadoWorkerClientRequestID(clientRequestID) {
		return "lado"
	}
	if kind == "" {
		return "-"
	}
	return "non-lado " + string(kind)
}

func newLadoContextCommand(ctx *commandContext) *cobra.Command {
	var (
		task      string
		sessions  []string
		claudeDir string
		sections  bool
		asJSON    bool
	)
	cmd := &cobra.Command{
		Use:   "context",
		Short: "Measure what LADO workers carry into their first model call",
		Long: "Measure, per session, the AO system prompt section by section, what the session's Claude config home " +
			"holds (top-level Markdown, rules, skills, agents, commands, plugins, MCP servers, auto memory) and the " +
			"first model call the transcript records (input + cache creation + cache read tokens). --task measures " +
			"the sessions of a LADO task, --session the named sessions. It reads this machine's files and database " +
			"read-only; run it where the daemon runs.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			task = strings.TrimSpace(task)
			if (task == "") == (len(sessions) == 0) {
				return usageError{errors.New("usage: pass exactly one of --task or --session")}
			}
			type wanted struct{ id, role string }
			var want []wanted
			if task != "" {
				var res ladoTaskTimings
				if err := ctx.getJSON(cmd.Context(), "lado/tasks/"+url.PathEscape(task)+"/timings", &res); err != nil {
					return err
				}
				for _, s := range res.Sessions {
					want = append(want, wanted{id: s.SessionID, role: s.Role})
				}
			}
			for _, id := range sessions {
				if id = strings.TrimSpace(id); id != "" {
					want = append(want, wanted{id: id})
				}
			}
			stateDir, dataDir, _, err := config.ResolvePaths()
			if err != nil {
				return err
			}
			if claudeDir == "" {
				claudeDir = defaultClaudeDir()
			}
			store, err := sqlite.OpenReadOnly(cmd.Context(), dataDir)
			if err != nil {
				return fmt.Errorf("open the database read-only: %w", err)
			}
			defer func() { _ = store.Close() }()
			out := make([]ladoContextSession, 0, len(want))
			for _, w := range want {
				rec, ok, err := store.GetSession(cmd.Context(), domain.SessionID(w.id))
				if err != nil {
					return fmt.Errorf("read session %s: %w", w.id, err)
				}
				m := ladoContextSession{SessionID: w.id, Role: w.role}
				if ok {
					m = measureLadoContext(rec, stateDir, dataDir, claudeDir)
					if w.role != "" && m.Role != w.role {
						m.Role = w.role + "/" + m.Role
					}
				}
				out = append(out, m)
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), out)
			}
			return writeLadoContext(cmd.OutOrStdout(), out, sections)
		},
	}
	cmd.Flags().StringVar(&task, "task", "", "The LADO task whose sessions to measure")
	cmd.Flags().StringArrayVar(&sessions, "session", nil, "A session to measure; repeat for more")
	cmd.Flags().StringVar(&claudeDir, "claude-dir", "", "The base Claude folder of sessions without a LADO home (default $CLAUDE_CONFIG_DIR or ~/.claude)")
	cmd.Flags().BoolVar(&sections, "sections", false, "Also print each session's system prompt section by section")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output the measurements as JSON")
	return cmd
}

func defaultClaudeDir() string {
	if dir := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude")
}

// measureLadoContext reads one session's prompt, home and transcript.
func measureLadoContext(rec domain.SessionRecord, stateDir, dataDir, claudeDir string) ladoContextSession {
	m := ladoContextSession{
		SessionID: string(rec.ID),
		Role:      ladoContextRole(rec.ClientRequestID, rec.Kind),
		Found:     true,
		Kind:      string(rec.Kind),
		Folder:    rec.Metadata.WorkspacePath,
	}
	if data, err := os.ReadFile(filepath.Join(dataDir, "prompts", string(rec.ID), "system.md")); err == nil {
		m.Prompt = ladocontext.PromptSections(string(data))
		m.PromptTotal = ladocontext.PromptTotal(m.Prompt)
	}
	home := claudeDir
	if dir := filepath.Join(ladosetup.HomesRoot(stateDir), string(rec.ID), "claude"); isDir(dir) {
		home, m.LadoHome = dir, true
	}
	m.Home = ladocontext.ReadHome(home, rec.Metadata.WorkspacePath, rec.Metadata.WorkspaceRepoPath)

	var transcript ladocontext.Transcript
	var err error
	if path := rec.Metadata.NativeTranscriptPath; path != "" && isFile(path) {
		transcript = ladocontext.Transcript{Path: path, Exact: true}
	} else {
		id := rec.Metadata.ProviderConversationID
		if id == "" {
			id = rec.Metadata.AgentSessionID
		}
		dir := filepath.Join(home, "projects", ladocontext.ProjectKey(rec.Metadata.WorkspacePath))
		transcript, err = ladocontext.PickTranscript(dir, id, rec.CreatedAt)
	}
	if err == nil {
		m.Transcript = &transcript
		if usage, ok, err := ladocontext.FirstUsageOf(transcript.Path); err == nil && ok {
			m.FirstUsage = &usage
			m.FirstCall = usage.FirstCall()
		}
	}
	return m
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func writeLadoContext(out io.Writer, sessions []ladoContextSession, sections bool) error {
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(w, "SESSION\tROLE\tPROMPT B\tPROMPT ~TOK\tHOME\tMD B\tRULES\tSKILLS\tAGENTS\tCMDS\tPLUGINS\tMCP\tMEMORY B\tFIRST CALL\tIN+CC+CR"); err != nil {
		return err
	}
	for _, s := range sessions {
		if !s.Found {
			if _, err := fmt.Fprintf(w, "%s\t%s\tnot found\t\t\t\t\t\t\t\t\t\t\t\t\n", s.SessionID, ladoOrDash(s.Role)); err != nil {
				return err
			}
			continue
		}
		h := s.Home
		home := "base"
		if s.LadoHome {
			home = "lado"
		}
		memory := "-"
		if h.Memory != nil {
			memory = strconv.FormatInt(h.Memory.Bytes, 10)
			if h.AutoMemoryOff {
				memory += " (off)"
			}
		}
		first, parts := "-", "-"
		if s.FirstUsage != nil {
			first = strconv.FormatInt(s.FirstCall, 10)
			parts = fmt.Sprintf("%d+%d+%d", s.FirstUsage.Input, s.FirstUsage.CacheCreation, s.FirstUsage.CacheRead)
			if s.Transcript != nil && !s.Transcript.Exact {
				first += " (by time)"
			}
		}
		if _, err := fmt.Fprintf(w, "%s\t%s\t%d\t%d\t%s\t%d\t%d\t%s\t%s\t%s\t%d\t%d/%d\t%s\t%s\t%s\n",
			s.SessionID, ladoOrDash(s.Role), s.PromptTotal.Bytes, s.PromptTotal.EstTokens, home,
			h.MarkdownBytes, h.Rules.Count, ladoContextItems(h.Skills), ladoContextItems(h.Agents),
			ladoContextItems(h.Commands), len(h.EnabledPlugins), h.MCPServers, h.ProjectMCPServers, memory, first, parts); err != nil {
			return err
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if !sections {
		return nil
	}
	for _, s := range sessions {
		if len(s.Prompt) == 0 {
			continue
		}
		if _, err := fmt.Fprintf(out, "\n%s (%s) system prompt\n", s.SessionID, ladoOrDash(s.Role)); err != nil {
			return err
		}
		w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
		if _, err := fmt.Fprintln(w, "SECTION\tBYTES\tCHARS\t~TOK"); err != nil {
			return err
		}
		for _, sec := range s.Prompt {
			if _, err := fmt.Fprintf(w, "%s\t%d\t%d\t%d\n", ladoContextHeading(sec.Heading), sec.Size.Bytes, sec.Size.Chars, sec.Size.EstTokens); err != nil {
				return err
			}
			for _, sub := range sec.Subsections {
				if _, err := fmt.Fprintf(w, "  %s\t%d\t%d\t%d\n", ladoContextHeading(sub.Heading), sub.Size.Bytes, sub.Size.Chars, sub.Size.EstTokens); err != nil {
					return err
				}
			}
		}
		if err := w.Flush(); err != nil {
			return err
		}
	}
	return nil
}

func ladoContextItems(i ladocontext.Items) string {
	return fmt.Sprintf("%d/%dB", i.Count, i.DescriptionBytes)
}

func ladoContextHeading(h string) string {
	if h == "" {
		return "(before the first heading)"
	}
	return h
}
