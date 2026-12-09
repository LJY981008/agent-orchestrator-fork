package ladoverify

// LADO fork: the base branch's remote protection (docs/LJY-PRD/TDD.md §7.1;
// plan decisions d and i; GitLab since #21). The rules that apply to the base branch name the
// checks it requires, and say whether the remote sends every change through
// LADO's integration approval: a pull request, the lado/integration check,
// and no force push or deletion. Reads go through the repository client with
// LADO's stored token and are cached per repository and branch, since the
// loop asks every pass.

import (
	"context"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// RepoClients hands out the client for a repository's host, with the token
// LADO uses there.
type RepoClients interface {
	ForRepo(ctx context.Context, repo domain.TrackerRepo) (ports.LadoRepoClient, error)
}

// ProtectionRead is one read of a branch's rules. When the read failed, Err
// says why and Rules are those of the last read that worked, if any.
type ProtectionRead struct {
	Provider domain.TrackerProvider
	Repo     domain.TrackerRepo
	Branch   string
	Rules    ports.LadoBranchRules
	Err      error
	// ReadAt is when LADO asked the host.
	ReadAt time.Time
	// StatusPostFailed says LADO's last lado/integration post on the
	// repository, of any state, failed on the host (#21). It is kept in the
	// daemon's memory, so it is false after a restart until LADO posts again.
	// GitLab counts it as integration_status missing.
	StatusPostFailed bool
}

// ErrorMessage is the read's error on one line without secrets, empty when
// the read worked or a GitLab client reads no rules (ErrLadoUnsupported,
// unprotected_gitlab).
func (r ProtectionRead) ErrorMessage() string {
	if r.Err == nil || (r.Provider == domain.TrackerProviderGitLab && errors.Is(r.Err, ports.ErrLadoUnsupported)) {
		return ""
	}
	return redactedErrorLine(r.Err)
}

// MissingIntegrationCheck is the missing part when no required_status_checks
// rule names lado/integration.
const MissingIntegrationCheck = ports.LadoBranchRuleRequiredStatusChecks + ":" + domain.LadoIntegrationStatusContext

// MissingIntegrationCheckSource is the missing part, in place of
// MissingIntegrationCheck, when the rules require lado/integration only from
// one app (an integration_id). LADO posts the status with its token, which
// such a rule does not accept, so only the developer's own merge around
// LADO could satisfy it: the check's source must be any (Q3 of #15).
const MissingIntegrationCheckSource = MissingIntegrationCheck + ":any_source"

// Protection reads branch rules through a cache keyed by repository and
// branch.
type Protection struct {
	clients RepoClients
	now     func() time.Time
	ttl     time.Duration

	mu      sync.Mutex
	entries map[protectionKey]*protectionEntry
	// postFailed holds, by repository (statusRepoKey), whether LADO's last
	// lado/integration post there failed.
	postFailed map[string]bool
}

type protectionKey struct {
	repo, branch string
}

// protectionEntry is one branch's reads. mu is held through a read, so a
// branch is read once at a time.
type protectionEntry struct {
	mu     sync.Mutex
	cached bool
	last   ProtectionRead
	// good are the rules of the last read that worked.
	good ports.LadoBranchRules
}

// NewProtection returns a cache that keeps each read for ttl.
func NewProtection(clients RepoClients, now func() time.Time, ttl time.Duration) *Protection {
	if now == nil {
		now = time.Now
	}
	return &Protection{clients: clients, now: now, ttl: ttl, entries: map[protectionKey]*protectionEntry{}, postFailed: map[string]bool{}}
}

// notePost keeps how LADO's last lado/integration post on repo went, which
// every later read of the repository's branches carries
// (ProtectionRead.StatusPostFailed).
func (p *Protection) notePost(repo domain.TrackerRepo, failed bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if failed {
		p.postFailed[statusRepoKey(repo)] = true
	} else {
		delete(p.postFailed, statusRepoKey(repo))
	}
}

// lastPostFailed reports whether LADO's last lado/integration post on repo
// failed.
func (p *Protection) lastPostFailed(repo domain.TrackerRepo) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.postFailed[statusRepoKey(repo)]
}

// statusRepoKey names a repository for its status posts: GitLab and GitHub
// compare paths without case.
func statusRepoKey(repo domain.TrackerRepo) string {
	return strings.ToLower(domain.LadoRepoRef(repo))
}

// Read returns the rules of branch on repo: the last read while it is younger
// than the ttl, else a new one; force always reads again. A caller that finds
// a read of the branch under way waits for it, then takes it from the cache
// unless forced. A failed read keeps the last good rules next to its error
// and is cached like any other; a read its caller cancelled is not kept.
// Every read, cached or new, carries how LADO's last status post on the
// repository went as it stands now.
func (p *Protection) Read(ctx context.Context, repo domain.TrackerRepo, branch string, force bool) ProtectionRead {
	read := p.read(ctx, repo, branch, force)
	read.StatusPostFailed = p.lastPostFailed(repo)
	return read
}

func (p *Protection) read(ctx context.Context, repo domain.TrackerRepo, branch string, force bool) ProtectionRead {
	e := p.entry(repo, branch)
	e.mu.Lock()
	defer e.mu.Unlock()
	if !force && e.cached && p.now().Sub(e.last.ReadAt) < p.ttl {
		return e.last
	}
	read := ProtectionRead{Provider: repo.Provider, Repo: repo, Branch: branch, ReadAt: p.now()}
	rules, err := p.fetch(ctx, repo, branch)
	if err != nil {
		read.Rules, read.Err = e.good, err
		if ctx.Err() != nil {
			// The caller gave up; the answer says nothing about the host.
			return read
		}
	} else {
		read.Rules, e.good = rules, rules
	}
	e.cached, e.last = true, read
	return read
}

func (p *Protection) entry(repo domain.TrackerRepo, branch string) *protectionEntry {
	key := protectionKey{repo: domain.LadoRepoRef(repo), branch: branch}
	p.mu.Lock()
	defer p.mu.Unlock()
	e, ok := p.entries[key]
	if !ok {
		e = &protectionEntry{}
		p.entries[key] = e
	}
	return e
}

func (p *Protection) fetch(ctx context.Context, repo domain.TrackerRepo, branch string) (ports.LadoBranchRules, error) {
	client, err := p.clients.ForRepo(ctx, repo)
	if err != nil {
		return ports.LadoBranchRules{}, err
	}
	return client.BranchRules(ctx, repo, branch)
}

// RequiredContexts returns the checks the rules require, in rule order, each
// once, compared without case as GitHub compares contexts. lado/integration
// is left out: LADO posts it after the approval. named reports whether any
// check is left.
func RequiredContexts(rules ports.LadoBranchRules) (contexts []string, named bool) {
	seen := map[string]bool{}
	for _, rule := range rules.Rules {
		if rule.Type != ports.LadoBranchRuleRequiredStatusChecks {
			continue
		}
		for _, check := range rule.RequiredChecks {
			key := strings.ToLower(check.Context)
			if key == "" || strings.EqualFold(check.Context, domain.LadoIntegrationStatusContext) || seen[key] {
				continue
			}
			seen[key] = true
			contexts = append(contexts, check.Context)
		}
	}
	return contexts, len(contexts) > 0
}

// MissingProtection lists what the rules lack for LADO to count the branch
// as protected, in this order: pull_request, MissingIntegrationCheck (or
// MissingIntegrationCheckSource when every rule that requires
// lado/integration takes it from one app only), non_fast_forward and
// deletion.
func MissingProtection(rules ports.LadoBranchRules) []string {
	has := map[string]bool{}
	appBound := false
	for _, rule := range rules.Rules {
		has[rule.Type] = true
		if rule.Type != ports.LadoBranchRuleRequiredStatusChecks {
			continue
		}
		for _, check := range rule.RequiredChecks {
			if !strings.EqualFold(check.Context, domain.LadoIntegrationStatusContext) {
				continue
			}
			if check.IntegrationID != nil {
				appBound = true
				continue
			}
			has[MissingIntegrationCheck] = true
		}
	}
	var missing []string
	for _, part := range []string{ports.LadoBranchRulePullRequest, MissingIntegrationCheck, ports.LadoBranchRuleNonFastForward, ports.LadoBranchRuleDeletion} {
		switch {
		case has[part]:
		case part == MissingIntegrationCheck && appBound:
			missing = append(missing, MissingIntegrationCheckSource)
		default:
			missing = append(missing, part)
		}
	}
	return missing
}

// gitlabDeveloperAccess is GitLab's Developer role, the least that may post
// commit statuses.
const gitlabDeveloperAccess = 30

// gitlabAPIScope is the token scope GitLab's commit status API needs.
const gitlabAPIScope = "api"

// MissingGitLabProtection lists what a GitLab branch lacks for LADO to count
// it as protected, in this order (domain.LadoGitLabMissing*):
// protected_branch, push_access when an entry lets anyone push (a role
// above No one, a user, group or deploy key) or names no one, force_push,
// pipeline_must_succeed when off or unsaid, skipped_pipeline when on or
// unsaid, and integration_status when LADO cannot post its status: the
// token's role is below Developer, its scopes are known and lack api, or
// LADO's last post on the repository failed (postFailed). An unprotected
// branch lists no push_access or force_push. A nil protection lacks all it
// can.
func MissingGitLabProtection(protection *ports.LadoGitLabProtection, postFailed bool) []string {
	var p ports.LadoGitLabProtection
	if protection != nil {
		p = *protection
	}
	var missing []string
	if !p.Protected {
		missing = append(missing, domain.LadoGitLabMissingProtectedBranch)
	} else {
		open := len(p.PushAccess) == 0
		for _, access := range p.PushAccess {
			if access.AccessLevel > 0 || access.User || access.Group || access.DeployKey {
				open = true
			}
		}
		if open {
			missing = append(missing, domain.LadoGitLabMissingPushAccess)
		}
		if p.AllowForcePush {
			missing = append(missing, domain.LadoGitLabMissingForcePush)
		}
	}
	if p.PipelineMustSucceed == nil || !*p.PipelineMustSucceed {
		missing = append(missing, domain.LadoGitLabMissingPipelineMustPass)
	}
	if p.SkippedPipelineAllowed == nil || *p.SkippedPipelineAllowed {
		missing = append(missing, domain.LadoGitLabMissingSkippedPipeline)
	}
	scopeMissing := p.ScopesKnown && !slices.ContainsFunc(p.TokenScopes, func(scope string) bool { return strings.EqualFold(scope, gitlabAPIScope) })
	if p.AccessLevel < gitlabDeveloperAccess || scopeMissing || postFailed {
		missing = append(missing, domain.LadoGitLabMissingIntegrationStatus)
	}
	return missing
}

// EvaluateProtection is the protection item for a read. A failed read is
// protection_unknown with the class of its error (ProtectionErrorClass),
// which stays the same from one read to the next where the message may not,
// so a dry run and the approval after it hash alike, except that a GitLab
// client that reads no protection (ErrLadoUnsupported) is
// unprotected_gitlab, as every GitLab project was before #21; a branch
// missing a part (MissingProtection, MissingGitLabProtection on GitLab) is
// unprotected; else the item passes. The details name the required checks,
// from the last good read when this one failed, and on GitLab whether the
// branch requires code owner approval.
func EvaluateProtection(read ProtectionRead) (domain.LadoVerifyItem, error) {
	required, _ := RequiredContexts(read.Rules)
	details := domain.LadoProtectionDetails{
		Provider:       string(read.Provider),
		Repo:           read.Repo.Native,
		Branch:         read.Branch,
		RequiredChecks: required,
	}
	gitlab := read.Provider == domain.TrackerProviderGitLab
	if gitlab && read.Rules.GitLab != nil {
		details.CodeOwnerApproval = read.Rules.GitLab.CodeOwnerApprovalRequired
	}
	outcome, code := domain.LadoVerifyPass, ""
	switch {
	case gitlab && errors.Is(read.Err, ports.ErrLadoUnsupported):
		outcome, code = domain.LadoVerifyConfirm, domain.LadoCodeUnprotectedGitLab
	case read.Err != nil:
		details.ErrorClass = ProtectionErrorClass(read.Err)
		outcome, code = domain.LadoVerifyConfirm, domain.LadoCodeProtectionUnknown
	default:
		if gitlab {
			details.Missing = MissingGitLabProtection(read.Rules.GitLab, read.StatusPostFailed)
		} else {
			details.Missing = MissingProtection(read.Rules)
		}
		if len(details.Missing) > 0 {
			outcome, code = domain.LadoVerifyConfirm, domain.LadoCodeUnprotected
		}
	}
	return domain.NewLadoVerifyItem(domain.LadoVerifyProtection, outcome, code, details)
}

// ProtectionErrorClass is the stable class of a failed read of a branch's
// rules: the host's HTTP status as http_<status>, rate_limited for a 429 or
// a 403 about the rate limit, transport for a request that got no answer,
// and other for the rest, such as a missing token.
func ProtectionErrorClass(err error) string {
	var refused *ports.LadoHTTPError
	var network net.Error
	switch {
	case errors.As(err, &refused) && (refused.Status == http.StatusTooManyRequests ||
		(refused.Status == http.StatusForbidden && strings.Contains(strings.ToLower(refused.Message), "rate limit"))):
		return domain.LadoProtectionErrorRateLimited
	case errors.As(err, &refused):
		return domain.LadoProtectionErrorHTTPPrefix + strconv.Itoa(refused.Status)
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &network):
		return domain.LadoProtectionErrorTransport
	default:
		return domain.LadoProtectionErrorOther
	}
}

// redactedErrorMax caps the characters of an error LADO stores or shows.
const redactedErrorMax = 300

// redactTokenPattern matches a bearer credential and the token shapes of
// GitHub and GitLab.
var redactTokenPattern = regexp.MustCompile(`(?i)\bbearer\s+\S+|\b(?:gh[pousr]_[0-9a-z]{20,}|github_pat_[0-9a-z_]{20,}|glpat-[0-9a-z_-]{20,})`)

// redactedErrorLine is err on one line with anything shaped like a token
// replaced, cut to redactedErrorMax characters.
func redactedErrorLine(err error) string {
	line := redactTokenPattern.ReplaceAllString(strings.Join(strings.Fields(err.Error()), " "), "[redacted]")
	if utf8.RuneCountInString(line) <= redactedErrorMax {
		return line
	}
	return string([]rune(line)[:redactedErrorMax]) + "…"
}
