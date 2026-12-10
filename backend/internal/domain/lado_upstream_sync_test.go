package domain_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

func TestDefaultLadoUpstreamSync(t *testing.T) {
	s := domain.DefaultLadoUpstreamSync("p")
	if s.ProjectID != "p" || s.Remote != "" || s.Enabled() || s.Ref() != "" || s.Branch != "main" || s.CheckEnabled ||
		s.IntervalDays != 7 || s.CommitThreshold != 200 || s.OverlapThreshold != 0 || s.LastCheck != nil || s.SyncTaskID != "" {
		t.Fatalf("defaults = %+v", s)
	}
	if err := domain.ValidateLadoUpstreamSync(s); err != nil {
		t.Fatalf("the defaults are refused: %v", err)
	}
	s.Remote = "upstream"
	if !s.Enabled() || s.Ref() != "refs/remotes/upstream/main" {
		t.Fatalf("with a remote: enabled %v, ref %q", s.Enabled(), s.Ref())
	}
}

func TestValidateLadoUpstreamSync(t *testing.T) {
	valid := domain.DefaultLadoUpstreamSync("p")
	valid.Remote, valid.RemoteURL = "upstream", "https://github.com/acme/upstream.git"
	for _, edit := range []func(*domain.LadoUpstreamSync){
		func(*domain.LadoUpstreamSync) {},
		func(s *domain.LadoUpstreamSync) { s.Remote, s.RemoteURL = "", "" },
		func(s *domain.LadoUpstreamSync) { s.Branch = "release/v1.2" },
		func(s *domain.LadoUpstreamSync) { s.RemoteURL = "git@github.com:acme/upstream.git" },
		func(s *domain.LadoUpstreamSync) { s.IntervalDays = 1 },
		func(s *domain.LadoUpstreamSync) { s.IntervalDays = 30 },
		func(s *domain.LadoUpstreamSync) { s.CommitThreshold = 1 },
		func(s *domain.LadoUpstreamSync) { s.CommitThreshold = 100000 },
		func(s *domain.LadoUpstreamSync) { s.OverlapThreshold = 10000 },
	} {
		s := valid
		edit(&s)
		if err := domain.ValidateLadoUpstreamSync(s); err != nil {
			t.Errorf("%+v refused: %v", s, err)
		}
	}
	for field, edits := range map[string][]func(*domain.LadoUpstreamSync){
		"remote": {
			func(s *domain.LadoUpstreamSync) { s.Remote = "-upstream" },
			func(s *domain.LadoUpstreamSync) { s.Remote = "up stream" },
			func(s *domain.LadoUpstreamSync) { s.Remote = "up:stream" },
			func(s *domain.LadoUpstreamSync) { s.Remote = "up`stream" },
			func(s *domain.LadoUpstreamSync) { s.Remote = "업스트림" },
			func(s *domain.LadoUpstreamSync) { s.Remote = strings.Repeat("a", 201) },
		},
		"branch": {
			func(s *domain.LadoUpstreamSync) { s.Branch = "" },
			func(s *domain.LadoUpstreamSync) { s.Branch = "a..b" },
			func(s *domain.LadoUpstreamSync) { s.Branch = "main.lock" },
			func(s *domain.LadoUpstreamSync) { s.Branch = "x/.hidden" },
			func(s *domain.LadoUpstreamSync) { s.Branch = "main/" },
			func(s *domain.LadoUpstreamSync) { s.Branch = "main@{1}" },
			func(s *domain.LadoUpstreamSync) { s.Branch = "@" },
			func(s *domain.LadoUpstreamSync) { s.Branch = "ma*in" },
		},
		"remoteUrl": {
			func(s *domain.LadoUpstreamSync) { s.RemoteURL = "https://user:token@github.com/acme/upstream.git" },
			func(s *domain.LadoUpstreamSync) { s.RemoteURL = "https://github.com/acme/up\nstream" },
			func(s *domain.LadoUpstreamSync) { s.RemoteURL = " https://github.com/acme/upstream" },
			func(s *domain.LadoUpstreamSync) { s.RemoteURL = "https://x/" + strings.Repeat("a", 2048) },
		},
		"intervalDays": {
			func(s *domain.LadoUpstreamSync) { s.IntervalDays = 0 },
			func(s *domain.LadoUpstreamSync) { s.IntervalDays = 31 },
		},
		"commitThreshold": {
			func(s *domain.LadoUpstreamSync) { s.CommitThreshold = 0 },
			func(s *domain.LadoUpstreamSync) { s.CommitThreshold = 100001 },
		},
		"overlapThreshold": {
			func(s *domain.LadoUpstreamSync) { s.OverlapThreshold = -1 },
			func(s *domain.LadoUpstreamSync) { s.OverlapThreshold = 10001 },
		},
	} {
		for i, edit := range edits {
			s := valid
			edit(&s)
			err := domain.ValidateLadoUpstreamSync(s)
			var invalid *domain.LadoUpstreamSyncInvalidError
			if !errors.As(err, &invalid) || invalid.Field != field || !errors.Is(err, domain.ErrLadoUpstreamSyncInvalid) {
				t.Errorf("%s edit %d: err = %v, want an invalid %s", field, i, err, field)
			}
		}
	}
}

func TestLadoUpstreamRemoteURL(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"https://github.com/acme/up.git", "https://github.com/acme/up.git"},
		{" https://user:ghp_secret@github.com/acme/up.git\n", "https://github.com/acme/up.git"},
		{"https://oauth2@gitlab.example.test/acme/up", "https://gitlab.example.test/acme/up"},
		{"git@github.com:acme/up.git", "git@github.com:acme/up.git"},
		{"ssh://git@gitlab.example.test:2222/acme/up.git", "ssh://gitlab.example.test:2222/acme/up.git"},
	} {
		if got := domain.LadoUpstreamRemoteURL(tc.in); got != tc.want {
			t.Errorf("LadoUpstreamRemoteURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	for _, tc := range []struct {
		a, b string
		same bool
	}{
		{"https://github.com/acme/up.git", "https://github.com/acme/up", true},
		{"https://github.com/acme/up/", "https://token@github.com/acme/up.git", true},
		{"https://github.com/acme/up", "https://github.com/acme/fork", false},
		{"https://github.com/acme/up", "git@github.com:acme/up", false},
		{"", "", false},
	} {
		if got := domain.LadoUpstreamSameURL(tc.a, tc.b); got != tc.same {
			t.Errorf("LadoUpstreamSameURL(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.same)
		}
	}
}

func TestLadoUpstreamSyncTaskClosed(t *testing.T) {
	closed := map[domain.LadoTaskState]bool{
		domain.LadoTaskCompleted: true, domain.LadoTaskCancelled: true, domain.LadoTaskClosedUnmerged: true,
	}
	for _, state := range []domain.LadoTaskState{
		domain.LadoTaskDraft, domain.LadoTaskPlanned, domain.LadoTaskReviewRequired, domain.LadoTaskBlocked,
		domain.LadoTaskApproved, domain.LadoTaskQueued, domain.LadoTaskDispatching, domain.LadoTaskRunning,
		domain.LadoTaskValidating, domain.LadoTaskIntegrationPending, domain.LadoTaskIntegrating, domain.LadoTaskFailed,
		domain.LadoTaskCompleted, domain.LadoTaskCancelled, domain.LadoTaskClosedUnmerged,
	} {
		if got := domain.LadoUpstreamSyncTaskClosed(state); got != closed[state] {
			t.Errorf("LadoUpstreamSyncTaskClosed(%s) = %v, want %v", state, got, closed[state])
		}
	}
}

func TestLadoUpstreamSyncOverThreshold(t *testing.T) {
	s := domain.DefaultLadoUpstreamSync("p")
	for _, tc := range []struct {
		overlapThreshold, commits, overlap int
		want                               bool
	}{
		{0, 0, 999, false},
		{0, 199, 999, false},
		{0, 200, 0, true},
		{5, 10, 4, false},
		{5, 10, 5, true},
		{5, 0, 5, false},
	} {
		s.OverlapThreshold = tc.overlapThreshold
		if got := s.OverThreshold(tc.commits, tc.overlap); got != tc.want {
			t.Errorf("overlap threshold %d, %d commits, %d overlaps: %v, want %v", tc.overlapThreshold, tc.commits, tc.overlap, got, tc.want)
		}
	}
	for _, o := range []domain.LadoUpstreamCheckOutcome{domain.LadoUpstreamUpToDate, domain.LadoUpstreamNotified,
		domain.LadoUpstreamIssueCreated, domain.LadoUpstreamOpenTask, domain.LadoUpstreamCheckError} {
		if !o.Valid() {
			t.Errorf("%s is not valid", o)
		}
	}
	if domain.LadoUpstreamCheckOutcome("done").Valid() {
		t.Error("an unknown outcome is valid")
	}
}

func TestLadoNoticeUpstreamSync(t *testing.T) {
	sha := "0123456789abcdef0123456789abcdef01234567"
	ko, en := domain.LadoResponseLanguageKorean, domain.LadoResponseLanguageEnglish
	for _, tc := range []struct{ got, want string }{
		{domain.LadoNoticeUpstreamSyncIn(ko, "upstream", "main", sha, 214, 3, ""),
			"LADO 알림: upstream 새 커밋 — upstream/main @0123456, 214개, 겹치는 파일 3개"},
		{domain.LadoNoticeUpstreamSyncIn(ko, "upstream", "main", sha, 214, 3, "#136"),
			"LADO 알림: upstream 새 커밋 — upstream/main @0123456, 214개, 겹치는 파일 3개, 동기화 작업 진행 중 #136"},
		{domain.LadoNoticeUpstreamSyncIn("", "up`x", "main", sha, 1, 0, "#1\n`"),
			"LADO 알림: upstream 새 커밋 — up x/main @0123456, 1개, 겹치는 파일 0개, 동기화 작업 진행 중 #1"},
		{domain.LadoNoticeUpstreamSyncIn(en, "upstream", "main", sha, 214, 3, "#136"),
			"LADO 알림: new upstream commits — upstream/main @0123456, 214 new, 3 overlapping files, sync task open #136"},
	} {
		if tc.got != tc.want {
			t.Errorf("notice = %q\nwant     %q", tc.got, tc.want)
		}
	}
	for _, lang := range ladoNoticeNonKorean {
		checkLadoNoticeEnglish(t, domain.LadoNoticeUpstreamSyncIn(lang, "upstream", "main", sha, 5, 1, "#2"))
	}
	checkLadoNoticeShape(t, domain.LadoNoticeUpstreamSyncIn(ko, "upstream", strings.Repeat("b", 200), sha, 5, 1, strings.Repeat("x", 200)))
}

func TestLadoUpstreamSyncIssueText(t *testing.T) {
	files := make([]string, 53)
	for i := range files {
		files[i] = fmt.Sprintf("backend/f%02d.go", i)
	}
	files[0] = "a`b|c.go"
	in := domain.LadoUpstreamSyncIssue{
		Remote:       "upstream",
		RemoteURL:    "https://user:ghp_secret@github.com/acme/upstream.git",
		Branch:       "main",
		BaseRef:      "origin/main",
		UpstreamSHA:  strings.Repeat("c", 40),
		BaseSHA:      strings.Repeat("b", 40),
		MergeBase:    strings.Repeat("a", 40),
		NewCommits:   214,
		OverlapFiles: files,
	}
	ko, en := domain.LadoResponseLanguageKorean, domain.LadoResponseLanguageEnglish
	if got, want := domain.LadoUpstreamSyncIssueTitleIn(ko, in), "upstream 동기화 — upstream/main 새 커밋 214개 (@ccccccc)"; got != want {
		t.Errorf("Korean title = %q, want %q", got, want)
	}
	if got, want := domain.LadoUpstreamSyncIssueTitleIn(domain.LadoResponseLanguageJapanese, in), "upstream sync — 214 new commits from upstream/main (@ccccccc)"; got != want {
		t.Errorf("English title = %q, want %q", got, want)
	}
	for _, lang := range []domain.LadoResponseLanguage{ko, en} {
		body := domain.LadoUpstreamSyncIssueBodyIn(lang, in)
		for _, part := range []string{
			"`" + in.UpstreamSHA + "`", "`" + in.BaseSHA + "`", "`" + in.MergeBase + "`", "`origin/main`",
			"`https://github.com/acme/upstream.git`", "| 214 |", "| 53 |", "`a b c.go`", "`backend/f49.go`",
			"docs/LJY-PRD/upstream-sync.md", "TDD.md` §1.4",
		} {
			if !strings.Contains(body, part) {
				t.Errorf("%s body has no %q:\n%s", lang, part, body)
			}
		}
		for _, part := range []string{"ghp_secret", "user:", "backend/f50.go"} {
			if strings.Contains(body, part) {
				t.Errorf("%s body has %q:\n%s", lang, part, body)
			}
		}
	}
	koBody, enBody := domain.LadoUpstreamSyncIssueBodyIn(ko, in), domain.LadoUpstreamSyncIssueBodyIn(en, in)
	if !strings.Contains(koBody, "- 외 3개") || !strings.Contains(koBody, "병합 커밋(merge commit)") {
		t.Errorf("Korean body misses the rest count or the merge commit rule:\n%s", koBody)
	}
	if !strings.Contains(enBody, "- and 3 more") || !strings.Contains(enBody, "merge commit") {
		t.Errorf("English body misses the rest count or the merge commit rule:\n%s", enBody)
	}
	in.MergeBase, in.OverlapFiles = "", nil
	if body := domain.LadoUpstreamSyncIssueBodyIn(ko, in); strings.Contains(body, "merge-base") || strings.Contains(body, "### 겹치는 파일") {
		t.Errorf("body without a merge-base or overlaps lists them:\n%s", body)
	}
}
