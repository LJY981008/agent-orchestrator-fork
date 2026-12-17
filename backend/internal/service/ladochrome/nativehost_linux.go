package ladochrome

import (
	"os"
	"path/filepath"
)

// linuxBrowsers are the Chromium browsers' config folders under a config
// root (~/.config or $XDG_CONFIG_HOME).
var linuxBrowsers = []browserFolder{
	{"Google Chrome", "google-chrome"},
	{"Google Chrome Beta", "google-chrome-beta"},
	{"Google Chrome Dev", "google-chrome-unstable"},
	{"Chromium", "chromium"},
	{"Microsoft Edge", "microsoft-edge"},
	{"Microsoft Edge Beta", "microsoft-edge-beta"},
	{"Microsoft Edge Dev", "microsoft-edge-dev"},
	{"Brave", filepath.Join("BraveSoftware", "Brave-Browser")},
	{"Vivaldi", "vivaldi"},
	{"Opera", "opera"},
}

// DefaultNativeHostLocations lists the manifests that exist now under
// ~/.config and, when it is set to another folder, $XDG_CONFIG_HOME: the
// daemon's environment may differ from Claude Code's, so both are read.
func DefaultNativeHostLocations() []NativeHostLocation {
	home, _ := os.UserHomeDir()
	return linuxLocations(home, os.Getenv("XDG_CONFIG_HOME"))
}

func linuxLocations(home, xdg string) []NativeHostLocation {
	var roots []string
	if home != "" {
		roots = append(roots, filepath.Join(home, ".config"))
	}
	if xdg != "" && filepath.IsAbs(xdg) {
		roots = append(roots, xdg)
	}
	return folderLocations(roots, linuxBrowsers)
}
