package ladoverify

import (
	"strings"
	"testing"
	"time"
)

// TestParseDatedCommits reads git log -z --format=%H%x1f%ct%x1f%B as git
// prints it: each record ends with NUL, its message with a line break, and
// a message keeps its inner line breaks.
func TestParseDatedCommits(t *testing.T) {
	a, b := strings.Repeat("a1", 20), strings.Repeat("b2", 32)
	out := a + "\x1f1765000000\x1ffix(x): 로그인 오류를 고친다 (#12)\n\nRefs #9\n\x00" +
		b + "\x1f1765000060\x1fMerge pull request #13 from acme/side\n\nRevert \"feat(x): y (#116)\"\n\x00"
	commits, err := parseDatedCommits([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) != 2 {
		t.Fatalf("commits = %+v, want 2", commits)
	}
	if commits[0].SHA != a || !commits[0].Time.Equal(time.Unix(1765000000, 0)) || commits[0].Message != "fix(x): 로그인 오류를 고친다 (#12)\n\nRefs #9" {
		t.Errorf("first commit = %+v", commits[0])
	}
	if commits[1].SHA != b || !commits[1].Time.Equal(time.Unix(1765000060, 0)) ||
		commits[1].Message != "Merge pull request #13 from acme/side\n\nRevert \"feat(x): y (#116)\"" {
		t.Errorf("second commit = %+v", commits[1])
	}
	if commits[0].Time.Location() != time.UTC {
		t.Errorf("time zone = %s, want UTC", commits[0].Time.Location())
	}

	if commits, err := parseDatedCommits(nil); err != nil || len(commits) != 0 {
		t.Errorf("empty output = %+v, %v; want no commit", commits, err)
	}
	for _, bad := range []string{
		"commit " + a + "\nfix: x\n\x00",
		a + "\x1fsoon\x1ffix: x\n\x00",
		"a1b2\x1f1765000000\x1ffix: x\n\x00",
	} {
		if _, err := parseDatedCommits([]byte(bad)); err == nil {
			t.Errorf("%q read without an error", bad)
		}
	}
}
