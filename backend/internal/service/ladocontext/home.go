package ladocontext

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// maxItemDepth bounds how deep agents and commands nest. A link loop stops
// there.
const maxItemDepth = 8

// File is one file and its size.
type File struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

// Items counts one kind of item (skills, agents, commands) and the bytes of
// their descriptions, the part Claude Code lists to the model up front.
type Items struct {
	Count            int `json:"count"`
	DescriptionBytes int `json:"descriptionBytes"`
}

// Home is what one Claude config folder gives a session that works in one
// folder.
type Home struct {
	Dir string `json:"dir"`
	// Markdown is every top-level Markdown file (CLAUDE.md and the like).
	Markdown      []File `json:"markdown,omitempty"`
	MarkdownBytes int64  `json:"markdownBytes"`
	// Rules is the Markdown under rules/, loaded like CLAUDE.md.
	Rules        Items `json:"rules"`
	RulesBytes   int64 `json:"rulesBytes"`
	Skills       Items `json:"skills"`
	Agents       Items `json:"agents"`
	Commands     Items `json:"commands"`
	OutputStyles int   `json:"outputStyles"`
	// EnabledPlugins is every plugin settings.json or settings.local.json
	// turns on.
	EnabledPlugins []string `json:"enabledPlugins,omitempty"`
	// MCPServers counts the user's servers in .claude.json; ProjectMCPServers
	// counts the ones .claude.json keeps for the working folder.
	MCPServers        int `json:"mcpServers"`
	ProjectMCPServers int `json:"projectMcpServers"`
	// AutoMemoryOff is true when settings turn auto memory off. The
	// CLAUDE_CODE_DISABLE_AUTO_MEMORY env of a session is not seen here.
	AutoMemoryOff bool `json:"autoMemoryOff"`
	// Memory is the MEMORY.md auto memory would load for the folder, if any.
	Memory *File `json:"memory,omitempty"`
}

// ReadHome lists a Claude config folder for a session working in cwd. repo,
// when not empty, is the repository folder whose auto memory may be the one
// loaded. Links are followed. A missing folder gives an empty Home.
func ReadHome(dir, cwd, repo string) Home {
	h := Home{Dir: dir}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		name := e.Name()
		if !strings.EqualFold(filepath.Ext(name), ".md") {
			continue
		}
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		h.Markdown = append(h.Markdown, File{Name: name, Bytes: info.Size()})
		h.MarkdownBytes += info.Size()
	}
	h.Rules, h.RulesBytes = markdownFiles(filepath.Join(dir, "rules"))
	h.Skills = skills(filepath.Join(dir, "skills"))
	h.Agents = nestedItems(filepath.Join(dir, "agents"))
	h.Commands = nestedItems(filepath.Join(dir, "commands"))
	h.OutputStyles = nestedItems(filepath.Join(dir, "output-styles")).Count

	plugins := map[string]bool{}
	for _, name := range []string{"settings.json", "settings.local.json"} {
		settings := readObject(filepath.Join(dir, name))
		var enabled map[string]json.RawMessage
		if raw, ok := settings["enabledPlugins"]; ok && json.Unmarshal(raw, &enabled) == nil {
			for plugin, on := range enabled {
				var b bool
				if json.Unmarshal(on, &b) == nil {
					plugins[plugin] = b
				}
			}
		}
		if raw, ok := settings["autoMemoryEnabled"]; ok {
			var on bool
			if json.Unmarshal(raw, &on) == nil {
				h.AutoMemoryOff = !on
			}
		}
	}
	for plugin, on := range plugins {
		if on {
			h.EnabledPlugins = append(h.EnabledPlugins, plugin)
		}
	}
	sort.Strings(h.EnabledPlugins)

	config := readObject(filepath.Join(dir, ".claude.json"))
	h.MCPServers = len(objectOf(config["mcpServers"]))
	if projects := objectOf(config["projects"]); projects != nil {
		h.ProjectMCPServers = len(objectOf(objectOf(projects[cwd])["mcpServers"]))
	}

	for _, folder := range []string{cwd, repo} {
		if folder == "" {
			continue
		}
		path := filepath.Join(dir, "projects", ProjectKey(folder), "memory", "MEMORY.md")
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			h.Memory = &File{Name: filepath.Join("projects", ProjectKey(folder), "memory", "MEMORY.md"), Bytes: info.Size()}
			break
		}
	}
	return h
}

// skills counts skills/<name>/SKILL.md and the bytes of their descriptions.
func skills(dir string) Items {
	var out Items
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name(), "SKILL.md"))
		if err != nil {
			continue
		}
		out.Count++
		out.DescriptionBytes += len(Description(data))
	}
	return out
}

// nestedItems counts the Markdown files under dir, at any depth, and the
// bytes of their descriptions.
func nestedItems(dir string) Items {
	var out Items
	walkMarkdown(dir, 0, func(data []byte) {
		out.Count++
		out.DescriptionBytes += len(Description(data))
	})
	return out
}

// markdownFiles counts the Markdown files under dir and their whole size.
func markdownFiles(dir string) (Items, int64) {
	var out Items
	var size int64
	walkMarkdown(dir, 0, func(data []byte) {
		out.Count++
		size += int64(len(data))
	})
	return out, size
}

func walkMarkdown(dir string, depth int, visit func([]byte)) {
	if depth > maxItemDepth {
		return
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		if info.IsDir() {
			walkMarkdown(path, depth+1, visit)
			continue
		}
		if !info.Mode().IsRegular() || !strings.EqualFold(filepath.Ext(e.Name()), ".md") {
			continue
		}
		if data, err := os.ReadFile(path); err == nil {
			visit(data)
		}
	}
}

// Description is the description a skill, agent or command shows the model:
// the front matter's description value, with its continuation lines, or
// else the first non-empty line of the body.
func Description(data []byte) string {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	body := text
	if rest, ok := strings.CutPrefix(text, "---\n"); ok {
		if end := strings.Index(rest, "\n---"); end >= 0 {
			front := rest[:end]
			body = rest[end+len("\n---"):]
			if d, ok := frontDescription(front); ok {
				return d
			}
		}
	}
	for _, line := range strings.Split(body, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

func frontDescription(front string) (string, bool) {
	lines := strings.Split(front, "\n")
	for i, line := range lines {
		value, ok := strings.CutPrefix(line, "description:")
		if !ok {
			continue
		}
		parts := []string{strings.TrimSpace(value)}
		for _, next := range lines[i+1:] {
			if next == "" || next[0] != ' ' && next[0] != '\t' {
				break
			}
			parts = append(parts, strings.TrimSpace(next))
		}
		return strings.TrimSpace(strings.Join(parts, " ")), true
	}
	return "", false
}

func readObject(path string) map[string]json.RawMessage {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return objectOf(bytes.TrimSpace(data))
}

func objectOf(raw json.RawMessage) map[string]json.RawMessage {
	var out map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}
