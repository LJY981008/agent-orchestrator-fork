package ladochrome

import (
	"os"
	"path/filepath"
)

// darwinBrowsers are the Chromium browsers' folders under
// ~/Library/Application Support. LADO only reads the manifests there.
var darwinBrowsers = []browserFolder{
	{"Google Chrome", filepath.Join("Google", "Chrome")},
	{"Google Chrome Beta", filepath.Join("Google", "Chrome Beta")},
	{"Google Chrome Canary", filepath.Join("Google", "Chrome Canary")},
	{"Chromium", "Chromium"},
	{"Microsoft Edge", "Microsoft Edge"},
	{"Brave", filepath.Join("BraveSoftware", "Brave-Browser")},
	{"Vivaldi", "Vivaldi"},
	{"Opera", "com.operasoftware.Opera"},
}

// DefaultNativeHostLocations lists the manifests that exist now.
func DefaultNativeHostLocations() []NativeHostLocation {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	return folderLocations([]string{filepath.Join(home, "Library", "Application Support")}, darwinBrowsers)
}
