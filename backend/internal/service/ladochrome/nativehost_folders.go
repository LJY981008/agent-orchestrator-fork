//go:build linux || darwin

package ladochrome

import (
	"os"
	"path/filepath"
)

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
