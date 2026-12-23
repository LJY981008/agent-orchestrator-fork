package domain

// LADO fork: the repositories a plan's part works in (#239), so a part
// worker's instructions list the skills of those repositories alone.

import (
	"slices"
	"strings"
)

// LadoPartRepos returns the registered child folders of repos the part's
// affected paths lie in, in the order of repos and each once. A path lies in
// the longest folder its fixed prefix, the segments before the first
// wildcard, is or starts with, compared exactly; a path such as "**" lies in
// none. It is nil when no path lies in a folder, so a caller that finds no
// repository lists all of them.
func LadoPartRepos(part LadoPlanPart, repos []string) []string {
	var touched []string
	for _, glob := range part.AffectedPaths {
		if repo, _, ok := LadoPathRepo(ladoGlobFixedPrefix(glob), repos); ok && !slices.Contains(touched, repo) {
			touched = append(touched, repo)
		}
	}
	if len(touched) == 0 {
		return nil
	}
	var out []string
	for _, r := range repos {
		r = strings.Trim(r, "/")
		if slices.Contains(touched, r) && !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out
}

// ladoGlobFixedPrefix is a glob's segments before its first wildcard, with
// their case, joined by "/".
func ladoGlobFixedPrefix(glob string) string {
	var prefix []string
	for _, segment := range strings.Split(strings.TrimSpace(glob), "/") {
		if strings.ContainsAny(segment, "*?[") {
			break
		}
		prefix = append(prefix, segment)
	}
	return strings.Join(prefix, "/")
}
