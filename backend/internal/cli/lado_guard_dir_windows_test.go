package cli

import (
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// ladoShellRepo makes a repository on branch with the origin remote and
// returns its folder, and the same folder with no drive as Git Bash writes a
// rooted path: C:\Users\x is /Users/x.
func ladoShellRepo(t *testing.T, branch, origin string) (repo, rooted string) {
	t.Helper()
	repo = filepath.Join(t.TempDir(), "repo")
	for _, args := range [][]string{
		{"init", "-q", "-b", branch, repo},
		{"-C", repo, "remote", "add", "origin", origin},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	volume := filepath.VolumeName(repo)
	if len(volume) != 2 || volume[1] != ':' {
		t.Fatalf("temporary folder %s has no drive letter", repo)
	}
	return repo, filepath.ToSlash(repo[len(volume):])
}

func isolateLadoGitConfig(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// In Git Bash cd /c/Users/x enters C:\Users\x. Both guards read that folder's
// repository, not the one of the folder the command starts in.
func TestLadoGuardsFollowCdIntoAGitBashDrivePath(t *testing.T) {
	isolateLadoGitConfig(t)
	cwd, _ := ladoShellRepo(t, "ao/x/root", "https://github.com/start/folder.git")
	repo, rooted := ladoShellRepo(t, "main", "https://github.com/a/b.git")
	shell := "/" + strings.ToLower(repo[:1]) + rooted

	writes, unreadable := newLadoIssueGuard(execLadoGit{}).scan("cd '"+shell+"' && gh issue comment 5 -b x", cwd)
	if want := []ladoIssueWrite{issueGH("a/b", 5, ladoIssueActionComment)}; unreadable != "" || !reflect.DeepEqual(writes, want) {
		t.Errorf("cd %s: writes = %+v, unreadable = %q, want %+v", shell, writes, unreadable, want)
	}

	if why := newLadoPushGuard(execLadoGit{}, nil).decide("git push", cwd); why != "" {
		t.Errorf("git push on the work branch refused: %s", why)
	}
	for _, command := range []string{"cd '" + shell + "' && git push", "git -C '" + shell + "' push"} {
		if why := newLadoPushGuard(execLadoGit{}, nil).decide(command, cwd); !strings.Contains(why, "current branch main") {
			t.Errorf("%s: reason = %q, want the current branch main refused", command, why)
		}
	}
}

// A Git Bash path with no drive is a mount such as /tmp, whose Windows folder
// the guard does not know. git reads such a path on the current drive, so the
// guard must not ask it: the repository stays unknown, and the daemon then
// decides by the issue number alone.
func TestLadoIssueGuardDoesNotGuessTheDriveOfAGitBashPath(t *testing.T) {
	isolateLadoGitConfig(t)
	cwd, _ := ladoShellRepo(t, "ao/x/root", "https://github.com/start/folder.git")
	repo, rooted := ladoShellRepo(t, "main", "https://github.com/a/b.git")
	t.Chdir(filepath.Dir(repo)) // makes the repository's drive the current one

	out, err := exec.Command("git", "-C", rooted, "config", "--get", "remote.origin.url").CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "https://github.com/a/b.git" {
		t.Fatalf("git -C %s without the guard: %q, %v; the check below needs it to read the repository", rooted, out, err)
	}

	want := []ladoIssueWrite{issueGH("", 5, ladoIssueActionComment)}
	for _, cd := range []string{
		"cd '" + rooted + "'",
		"cd '" + strings.TrimSuffix(rooted, "/repo") + "' && cd repo",
	} {
		writes, unreadable := newLadoIssueGuard(execLadoGit{}).scan(cd+" && gh issue comment 5 -b x", cwd)
		if unreadable != "" || !reflect.DeepEqual(writes, want) {
			t.Errorf("%s: writes = %+v, unreadable = %q, want %+v", cd, writes, unreadable, want)
		}
	}
}
