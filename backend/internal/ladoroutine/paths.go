package ladoroutine

import (
	"os"
	"path/filepath"
	"strings"
)

// resolvePath is p, relative to cwd, with every symbolic link of its existing
// part resolved the way the kernel resolves it: ".." after a link goes to the
// link target's parent. The part that does not exist yet is joined as written.
// exists says whether the whole path exists.
func resolvePath(p, cwd string) (resolved string, exists bool) {
	if !filepath.IsAbs(p) {
		// Not filepath.Join: it would clean "link/.." away lexically.
		p = cwd + string(filepath.Separator) + p
	}
	parts := strings.Split(filepath.ToSlash(p), "/")
	cur := string(filepath.Separator)
	if vol := filepath.VolumeName(p); vol != "" {
		cur = vol + string(filepath.Separator)
		parts = strings.Split(filepath.ToSlash(p[len(vol):]), "/")
	}
	missing := false
	for _, part := range parts {
		switch part {
		case "", ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
			if missing {
				// "missing/../link": back on a path that exists, the
				// links after it must be resolved again.
				if _, err := os.Lstat(cur); err == nil {
					missing = false
				}
			}
			continue
		}
		next := filepath.Join(cur, part)
		if missing {
			cur = next
			continue
		}
		if _, err := os.Lstat(next); err != nil {
			missing = true
			cur = next
			continue
		}
		target, err := filepath.EvalSymlinks(next)
		if err != nil {
			// A dangling link: where it points is unknown.
			return "", false
		}
		cur = target
	}
	return cur, !missing
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// within reports whether path is root or below it; both resolved.
func within(path, root string) bool {
	if root == "" || path == "" {
		return false
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// secretDataExts are the extensions with which a name holding "token" or
// "secret" is taken for a secret: data and settings files, not source.
var secretDataExts = map[string]bool{"": true, ".json": true, ".yaml": true, ".yml": true, ".toml": true, ".txt": true}

// secretDirs are folders whose files are all taken for secrets.
var secretDirs = map[string]bool{".ssh": true, ".aws": true, ".gnupg": true, ".docker": true, ".kube": true}

// secretName reports whether a file name looks like it holds a secret:
// .env*, *.pem, *.key, *.p12, *.pfx, id_* keys (no extension or .pub),
// credentials*.json, .npmrc, .netrc,
// .pgpass, and *token* or *secret* with a data extension or none. Source
// files such as token_store.go or secret_test.go are not secrets.
func secretName(name string) bool {
	n := strings.ToLower(name)
	switch {
	case strings.HasPrefix(n, ".env"),
		strings.HasSuffix(n, ".pem"), strings.HasSuffix(n, ".key"),
		strings.HasSuffix(n, ".p12"), strings.HasSuffix(n, ".pfx"),
		strings.HasPrefix(n, "id_") && (filepath.Ext(n) == "" || filepath.Ext(n) == ".pub"),
		strings.HasPrefix(n, "credentials") && strings.HasSuffix(n, ".json"),
		n == ".npmrc", n == ".netrc", n == ".pgpass":
		return true
	}
	if strings.Contains(n, "token") || strings.Contains(n, "secret") {
		return secretDataExts[filepath.Ext(n)]
	}
	return false
}

// secretPath reports a secret file name, a secret folder or a file in one, in
// the path as written or as resolved.
func secretPath(paths ...string) bool {
	for _, p := range paths {
		if p == "" {
			continue
		}
		parts := strings.Split(filepath.ToSlash(p), "/")
		if secretName(parts[len(parts)-1]) {
			return true
		}
		for _, part := range parts {
			if secretDirs[strings.ToLower(part)] {
				return true
			}
		}
	}
	return false
}
