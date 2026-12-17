//go:build windows

package ladochrome

import (
	"golang.org/x/sys/windows/registry"
)

// windowsBrowsers are the browsers' registry keys under HKEY_CURRENT_USER.
// Each reads <key>\NativeMessagingHosts\<host> whose default value names the
// manifest file. LADO only reads these values.
var windowsBrowsers = []struct {
	name string
	key  string
}{
	{"Google Chrome", `Software\Google\Chrome`},
	{"Chromium", `Software\Chromium`},
	{"Microsoft Edge", `Software\Microsoft\Edge`},
	{"Brave", `Software\BraveSoftware\Brave-Browser`},
	{"Vivaldi", `Software\Vivaldi`},
	{"Opera", `Software\Opera Software`},
}

// The host key names.
var windowsHostKeys = map[string]string{
	claudeCodeManifest:    "com.anthropic.claude_code_browser_extension",
	claudeDesktopManifest: "com.anthropic.claude_browser_extension",
}

// DefaultNativeHostLocations lists the registry values that exist now. A
// value whose manifest file is missing stays in the list (manifest_missing).
func DefaultNativeHostLocations() []NativeHostLocation {
	var locs []NativeHostLocation
	for _, b := range windowsBrowsers {
		for _, hm := range hostManifests {
			value, ok := registryDefault(b.key + `\NativeMessagingHosts\` + windowsHostKeys[hm.file])
			if !ok || value == "" {
				continue
			}
			locs = append(locs, NativeHostLocation{Browser: b.name, Host: hm.host, ManifestPath: value, FromRegistry: true})
		}
	}
	return locs
}

func registryDefault(path string) (string, bool) {
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer func() { _ = key.Close() }()
	value, _, err := key.GetStringValue("")
	if err != nil {
		return "", false
	}
	return value, true
}
