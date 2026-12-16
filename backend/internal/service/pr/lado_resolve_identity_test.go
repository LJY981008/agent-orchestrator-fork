package pr

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/caller"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// ladoIdentityStore is a resolve store with the active PRs of number 42 and
// each PR's locally observed threads and comments, keyed by URL (#175).
type ladoIdentityStore struct {
	fakeActionStore
	active   []domain.PullRequest
	threads  map[string][]domain.PullRequestReviewThread
	comments map[string][]domain.PullRequestComment
}

func (f *ladoIdentityStore) ListActivePRsByNumber(_ context.Context, number int) ([]domain.PullRequest, error) {
	var out []domain.PullRequest
	for _, pr := range f.active {
		if pr.Number == number {
			out = append(out, pr)
		}
	}
	return out, nil
}

func (f *ladoIdentityStore) ListPRReviewThreads(_ context.Context, prURL string) ([]domain.PullRequestReviewThread, error) {
	return f.threads[prURL], nil
}

func (f *ladoIdentityStore) ListPRComments(_ context.Context, prURL string) ([]domain.PullRequestComment, error) {
	return f.comments[prURL], nil
}

// ladoIdentityReader answers the provider thread listing of each PR by URL.
type ladoIdentityReader struct {
	*fakeSCMAction
	reviews map[string]ports.SCMReviewObservation
}

func (f *ladoIdentityReader) FetchReviewThreads(_ context.Context, ref ports.SCMPRRef) (ports.SCMReviewObservation, error) {
	return f.reviews[ref.URL], nil
}

const (
	ladoGitHubURL = "https://github.com/acme/widgets/pull/42"
	ladoGitLabURL = "https://gitlab.example.com/group/app/-/merge_requests/42"
)

// ladoIdentityFixture tracks #42 in acme/widgets (owned by w-1) and !42 in
// group/app (owned by w-2), each with one thread and one comment.
func ladoIdentityFixture() (*ladoIdentityStore, *ladoIdentityReader, *fakeActionWriter, *ActionService) {
	github := domain.PullRequest{URL: ladoGitHubURL, SessionID: "w-1", Number: 42, Provider: "github", Host: "github.com", Repo: "acme/widgets"}
	gitlab := domain.PullRequest{URL: ladoGitLabURL, SessionID: "w-2", Number: 42, Provider: "gitlab", Host: "gitlab.example.com", Repo: "group/app"}
	store := &ladoIdentityStore{
		// GetPRByNumber prefers the newest row: the other session's MR.
		fakeActionStore: fakeActionStore{pr: gitlab, ok: true, activeCount: 2},
		active:          []domain.PullRequest{gitlab, github},
		threads: map[string][]domain.PullRequestReviewThread{
			ladoGitHubURL: {{ThreadID: "PRRT_gh"}},
			ladoGitLabURL: {{ThreadID: "disc-gl"}},
		},
		comments: map[string][]domain.PullRequestComment{
			ladoGitHubURL: {{ID: "c-gh", ThreadID: "PRRT_gh"}},
			ladoGitLabURL: {{ID: "c-gl", ThreadID: "disc-gl"}},
		},
	}
	_, scm := mergeableActionFixture()
	reader := &ladoIdentityReader{fakeSCMAction: scm, reviews: map[string]ports.SCMReviewObservation{
		ladoGitHubURL: {Threads: []ports.SCMReviewThreadObservation{{ID: "PRRT_gh", Comments: []ports.SCMReviewCommentObservation{{ID: "c-gh"}}}}},
		ladoGitLabURL: {Threads: []ports.SCMReviewThreadObservation{{ID: "disc-gl", Comments: []ports.SCMReviewCommentObservation{{ID: "c-gl"}}}}},
	}}
	writer := &fakeActionWriter{}
	svc := NewActionService(ActionDeps{Store: store, Reader: reader, Resolver: scm, Writer: writer})
	return store, reader, writer, svc
}

func assertLadoResolved(t *testing.T, reader *ladoIdentityReader, writer *fakeActionWriter, url, repo, thread string) {
	t.Helper()
	if len(reader.resolveRequests) != 1 {
		t.Fatalf("resolve requests = %+v, want one", reader.resolveRequests)
	}
	got := reader.resolveRequests[0]
	if got.PR.URL != url || got.PR.Repo.Name == "" || !strings.HasSuffix(repo, got.PR.Repo.Name) || got.ThreadID != thread {
		t.Fatalf("resolve request = %+v, want %s %s %s", got, url, repo, thread)
	}
	if len(writer.resolvedThreads) != 1 || writer.resolvedThreads[0] != thread {
		t.Fatalf("local writes = %v, want [%s]", writer.resolvedThreads, thread)
	}
}

func assertLadoNothingChanged(t *testing.T, reader *ladoIdentityReader, writer *fakeActionWriter) {
	t.Helper()
	if reader.resolveCalls != 0 || writer.threadWriteCalls != 0 {
		t.Fatalf("remote resolves=%d local writes=%d, want 0", reader.resolveCalls, writer.threadWriteCalls)
	}
}

func TestLadoResolveCommentsPicksTheCallersPR(t *testing.T) {
	_, reader, writer, svc := ladoIdentityFixture()
	ctx := caller.With(context.Background(), "w-1")

	result, err := svc.ResolveComments(ctx, "42", []string{"PRRT_gh"})
	if err != nil || result.Resolved != 1 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	assertLadoResolved(t, reader, writer, ladoGitHubURL, "acme/widgets", "PRRT_gh")
	if reader.resolveRequests[0].PR.Repo.Owner != "acme" || reader.resolveRequests[0].PR.Repo.Name != "widgets" {
		t.Fatalf("repo = %+v, want acme/widgets", reader.resolveRequests[0].PR.Repo)
	}
}

func TestLadoResolveCommentsPicksThePRThatHoldsTheThread(t *testing.T) {
	for _, id := range []string{"PRRT_gh", "c-gh"} {
		t.Run(id, func(t *testing.T) {
			_, reader, writer, svc := ladoIdentityFixture()

			result, err := svc.ResolveComments(context.Background(), "42", []string{id})
			if err != nil || result.Resolved != 1 {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			assertLadoResolved(t, reader, writer, ladoGitHubURL, "acme/widgets", "PRRT_gh")
		})
	}
}

func TestLadoResolveCommentsNarrowsTheCallersOwnPRsByThread(t *testing.T) {
	store, reader, writer, svc := ladoIdentityFixture()
	// One multi-repository workspace session owns both, and a third PR of
	// another session holds the same thread id.
	for i := range store.active {
		store.active[i].SessionID = "w-1"
	}
	other := domain.PullRequest{URL: "https://github.com/acme/other/pull/42", SessionID: "w-3", Number: 42, Provider: "github", Host: "github.com", Repo: "acme/other"}
	store.active = append(store.active, other)
	store.threads[other.URL] = []domain.PullRequestReviewThread{{ThreadID: "disc-gl"}}
	ctx := caller.With(context.Background(), "w-1")

	result, err := svc.ResolveComments(ctx, "42", []string{"disc-gl"})
	if err != nil || result.Resolved != 1 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	assertLadoResolved(t, reader, writer, ladoGitLabURL, "group/app", "disc-gl")
}

func TestLadoResolveCommentsRefusesWhenStillAmbiguous(t *testing.T) {
	cases := map[string]struct {
		session string
		ids     []string
	}{
		"no caller, no ids":        {},
		"no caller, unknown id":    {ids: []string{"PRRT_unknown"}},
		"no caller, ids of both":   {ids: []string{"PRRT_gh", "disc-gl"}},
		"caller owns none of them": {session: "w-9"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, reader, writer, svc := ladoIdentityFixture()
			ctx := context.Background()
			if tc.session != "" {
				ctx = caller.With(ctx, tc.session)
			}

			_, err := svc.ResolveComments(ctx, "42", tc.ids)
			if !errors.Is(err, ErrPRPreconditions) {
				t.Fatalf("err = %v, want ErrPRPreconditions", err)
			}
			var ambiguous *LadoAmbiguousPRNumberError
			if !errors.As(err, &ambiguous) {
				t.Fatalf("err = %v, want LadoAmbiguousPRNumberError", err)
			}
			want := []string{"github.com/acme/widgets", "gitlab.example.com/group/app"}
			if ambiguous.Number != 42 || strings.Join(ambiguous.Repositories, ",") != strings.Join(want, ",") {
				t.Fatalf("ambiguous = %+v, want %v", ambiguous, want)
			}
			for _, repo := range want {
				if !strings.Contains(err.Error(), repo) {
					t.Fatalf("message %q does not name %s", err.Error(), repo)
				}
			}
			assertLadoNothingChanged(t, reader, writer)
		})
	}
}

func TestLadoResolveCommentsCallerOwnsOtherPRsThread(t *testing.T) {
	_, reader, writer, svc := ladoIdentityFixture()
	ctx := caller.With(context.Background(), "w-1")

	_, err := svc.ResolveComments(ctx, "42", []string{"disc-gl"})
	if !errors.Is(err, ErrPRPreconditions) {
		t.Fatalf("err = %v, want ErrPRPreconditions from the provider listing", err)
	}
	var ambiguous *LadoAmbiguousPRNumberError
	if errors.As(err, &ambiguous) {
		t.Fatalf("err = %v, the caller's PR was picked so it is not ambiguous", err)
	}
	assertLadoNothingChanged(t, reader, writer)
}

func TestLadoResolveCommentsNoActiveCandidateKeepsUpstreamRefusal(t *testing.T) {
	store, reader, writer, svc := ladoIdentityFixture()
	store.active = nil

	_, err := svc.ResolveComments(caller.With(context.Background(), "w-1"), "42", []string{"PRRT_gh"})
	if !errors.Is(err, ErrPRPreconditions) {
		t.Fatalf("err = %v, want ErrPRPreconditions", err)
	}
	var ambiguous *LadoAmbiguousPRNumberError
	if errors.As(err, &ambiguous) {
		t.Fatalf("err = %v, want the upstream refusal", err)
	}
	if !strings.Contains(err.Error(), "tracked in multiple active repositories") {
		t.Fatalf("err = %v, want the upstream message", err)
	}
	assertLadoNothingChanged(t, reader, writer)
}
