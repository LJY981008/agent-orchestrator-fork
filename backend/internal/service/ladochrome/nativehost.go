package ladochrome

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// Claude Code rewrites its native host manifest each time it starts with
// Claude in Chrome, pointing the manifest's path at
// $CLAUDE_CONFIG_DIR/chrome/chrome-native-host. A LADO session's
// CLAUDE_CONFIG_DIR is its config home, so the manifest points into the home
// of the last session that started with Chrome (#185). This file reads those
// manifests so the daemon can keep that home and the settings card can show
// a broken one. It never writes or removes a manifest: Claude Code and
// Claude Desktop own them.

// The manifest file names of the two hosts.
const (
	claudeCodeManifest    = "com.anthropic.claude_code_browser_extension.json"
	claudeDesktopManifest = "com.anthropic.claude_browser_extension.json"
)

// maxManifestSize bounds a manifest read; a real one is a few hundred bytes.
const maxManifestSize = 1 << 20

// NativeHostLocation is a place a browser reads a native host manifest from.
// FromRegistry marks a Windows registry value naming ManifestPath: there the
// file may be missing while the value stays.
type NativeHostLocation struct {
	Browser      string
	Host         domain.LadoChromeHost
	ManifestPath string
	FromRegistry bool
}

// hostManifests pairs each host with its manifest file name.
var hostManifests = []struct {
	host domain.LadoChromeHost
	file string
}{
	{domain.LadoChromeHostClaudeCode, claudeCodeManifest},
	{domain.LadoChromeHostClaudeDesktop, claudeDesktopManifest},
}

// folderLocations lists the manifests in each browser's NativeMessagingHosts
// folder under the given config roots that exist, once per cleaned path.
func folderLocations(roots []string, browsers []browserFolder) []NativeHostLocation {
	seen := map[string]bool{}
	var locs []NativeHostLocation
	for _, root := range roots {
		if root == "" {
			continue
		}
		for _, b := range browsers {
			for _, hm := range hostManifests {
				p := filepath.Clean(filepath.Join(root, b.dir, "NativeMessagingHosts", hm.file))
				if seen[p] {
					continue
				}
				if _, err := os.Lstat(p); err != nil {
					continue
				}
				seen[p] = true
				locs = append(locs, NativeHostLocation{Browser: b.name, Host: hm.host, ManifestPath: p})
			}
		}
	}
	return locs
}

// browserFolder is a browser's name and its config folder under a root.
type browserFolder struct {
	name string
	dir  string
}

// ReadNativeHosts reads each location's manifest. A folder location whose
// file is gone is left out; every other problem is the entry's State, so
// one bad manifest never hides the others. homesRoot is the folder of LADO's
// session config homes; an empty one leaves HomeSessionID empty.
func ReadNativeHosts(locs []NativeHostLocation, homesRoot string) domain.LadoChromeNativeHosts {
	out := domain.LadoChromeNativeHosts{Hosts: []domain.LadoChromeNativeHost{}}
	for _, loc := range locs {
		host, ok := readNativeHost(loc)
		if !ok {
			continue
		}
		host.HomeSessionID = homeSession(homesRoot, host.TargetPath)
		if host.HomeSessionID == "" {
			host.HomeSessionID = homeSession(homesRoot, host.ManifestPath)
		}
		switch host.Host {
		case domain.LadoChromeHostClaudeCode:
			if host.State != domain.LadoChromeHostOK {
				out.Broken = true
			}
		case domain.LadoChromeHostClaudeDesktop:
			out.DesktopHostFound = true
		}
		out.Hosts = append(out.Hosts, host)
	}
	return out
}

func readNativeHost(loc NativeHostLocation) (domain.LadoChromeNativeHost, bool) {
	host := domain.LadoChromeNativeHost{
		Browser: loc.Browser, Host: loc.Host, ManifestPath: filepath.Clean(loc.ManifestPath),
	}
	data, err := readManifest(host.ManifestPath)
	switch {
	case errors.Is(err, fs.ErrNotExist) && loc.FromRegistry:
		host.State = domain.LadoChromeHostManifestMissing
		return host, true
	case errors.Is(err, fs.ErrNotExist):
		return host, false
	case err != nil:
		host.State = domain.LadoChromeHostUnreadable
		return host, true
	}
	var manifest struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil || strings.TrimSpace(manifest.Path) == "" {
		host.State = domain.LadoChromeHostUnreadable
		return host, true
	}
	target := manifest.Path
	if !filepath.IsAbs(target) {
		// Chrome reads a relative path against the manifest's folder (Windows).
		target = filepath.Join(filepath.Dir(host.ManifestPath), target)
	}
	host.TargetPath = filepath.Clean(target)
	info, err := os.Stat(host.TargetPath)
	switch {
	case err == nil && info.Mode().IsRegular():
		host.State = domain.LadoChromeHostOK
	case err == nil, errors.Is(err, fs.ErrNotExist):
		host.State = domain.LadoChromeHostTargetMissing
	default:
		host.State = domain.LadoChromeHostUnreadable
	}
	return host, true
}

// readManifest reads a manifest without writing it, refusing a huge file.
func readManifest(p string) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxManifestSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxManifestSize {
		return nil, errors.New("native host manifest is larger than 1 MiB")
	}
	return data, nil
}

// homeSession is the session folder under homesRoot that holds p, or "".
func homeSession(homesRoot, p string) domain.SessionID {
	if homesRoot == "" || p == "" {
		return ""
	}
	rel, err := filepath.Rel(filepath.Clean(homesRoot), p)
	if err != nil || rel == "." || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	first, _, _ := strings.Cut(rel, string(filepath.Separator))
	return domain.SessionID(first)
}

// ReferencedPaths are the manifest files and their targets, the paths whose
// session home cleanup must keep.
func ReferencedPaths(hosts domain.LadoChromeNativeHosts) []string {
	var paths []string
	for _, h := range hosts.Hosts {
		for _, p := range []string{h.ManifestPath, h.TargetPath} {
			if p != "" {
				paths = append(paths, p)
			}
		}
	}
	return paths
}

// HomesRoot is the folder of LADO's session config homes the service names
// home sessions against.
func (s *Service) HomesRoot() string { return s.homesRoot }

// NativeHosts reads the browsers' Claude native host manifests now. It
// never fails: each manifest's problem is its entry's State.
func (s *Service) NativeHosts(context.Context) (domain.LadoChromeNativeHosts, error) {
	return ReadNativeHosts(s.nativeHostLocations(), s.homesRoot), nil
}
