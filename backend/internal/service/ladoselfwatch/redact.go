package ladoselfwatch

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladologwatch"
)

// The marks the self-watch redaction leaves beside ladologwatch.Redact's.
const (
	redactMarkTerm    = "[REDACTED]"
	redactMarkProject = "[PROJECT]"
	redactMarkPath    = "[PATH]"
	redactMarkOwner   = "[OWNER]"
	redactMarkRepo    = "[REPO]"
	// redactMinRunes is the shortest project name or namespace hidden: a
	// shorter one would hide ordinary words.
	redactMinRunes = 3
)

// redactPair replaces one text. A word pair replaces only where the text is
// not part of a longer word ([A-Za-z0-9_] on either side).
type redactPair struct {
	re   *regexp.Regexp
	to   string
	word bool
}

// redactor hides, in what self-watch sends to a tracker or an analysis
// session, what belongs to the developer and not to the issue: the
// settings' redact terms (a company's name), the other projects' ids, names
// and folders, the other repositories' owners, paths and hosts, the
// self-watch project's own folder (paths become repository-relative), the
// home folder, and all ladologwatch.Redact masks (tokens, emails, IP
// addresses, URL hosts).
type redactor struct {
	hosts []string
	pairs []redactPair
}

// apply redacts text.
func (r redactor) apply(text string) string {
	if text == "" {
		return text
	}
	text = r.replace(text)
	text = ladologwatch.Redact(text, r.hosts)
	return r.replace(text)
}

func (r redactor) replace(text string) string {
	for _, p := range r.pairs {
		if !p.word {
			text = p.re.ReplaceAllLiteralString(text, p.to)
			continue
		}
		text = redactWords(text, p.re, p.to)
	}
	return text
}

// redactWords replaces the matches of re that stand as whole words.
func redactWords(text string, re *regexp.Regexp, to string) string {
	matches := re.FindAllStringIndex(text, -1)
	if matches == nil {
		return text
	}
	var b strings.Builder
	last := 0
	for _, m := range matches {
		if m[0] > 0 && redactWordByte(text[m[0]-1]) || m[1] < len(text) && redactWordByte(text[m[1]]) {
			continue
		}
		b.WriteString(text[last:m[0]])
		b.WriteString(to)
		last = m[1]
	}
	b.WriteString(text[last:])
	return b.String()
}

func redactWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// redactSelf builds the redactor of the self-watch project's settings. A
// list it cannot read is logged and left out; ladologwatch.Redact still
// masks the URL hosts, tokens and addresses.
func (s *Service) redactSelf(ctx context.Context, settings domain.LadoSelfWatchSettings) redactor {
	projects, err := s.deps.Store.ListProjects(ctx)
	if err != nil {
		s.svcWarn(ctx, "lado self-watch: list the projects to redact", err)
	}
	var self domain.ProjectRecord
	for _, p := range projects {
		if domain.ProjectID(p.ID) == settings.ProjectID {
			self = p
		}
	}
	selfRepo, selfOK := redactSelfRepo(settings, self)

	b := redactBuilder{}
	for _, term := range settings.RedactTerms {
		b.add(term, redactMarkTerm, false, true)
	}
	if self.Path != "" {
		path := filepath.Clean(self.Path)
		b.add(path+string(filepath.Separator), "", false, false)
		b.add(path, ".", false, false)
	}
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		b.add(filepath.Clean(home), "~", false, false)
	}
	selfNames := []string{string(settings.ProjectID), self.DisplayName}
	hosts := map[string]bool{}
	for _, p := range projects {
		origins := []string{p.RepoOriginURL}
		if s.deps.Projects != nil {
			repos, err := s.deps.Projects.ListWorkspaceRepos(ctx, p.ID)
			if err != nil {
				s.svcWarn(ctx, "lado self-watch: list a project's repositories to redact", err, "project", p.ID)
			}
			for _, repo := range repos {
				origins = append(origins, repo.RepoOriginURL)
			}
		}
		for _, origin := range origins {
			b.addRepo(origin, selfRepo, selfOK, hosts)
		}
		if domain.ProjectID(p.ID) == settings.ProjectID {
			continue
		}
		for _, name := range []string{p.ID, p.DisplayName} {
			if utf8.RuneCountInString(strings.TrimSpace(name)) >= redactMinRunes && !redactFoldIn(name, selfNames) {
				b.add(strings.TrimSpace(name), redactMarkProject, true, true)
			}
		}
		if p.Path != "" && filepath.Clean(p.Path) != filepath.Clean(self.Path) {
			b.add(filepath.Clean(p.Path), redactMarkPath, false, false)
		}
	}
	r := redactor{pairs: b.sorted()}
	for host := range hosts {
		r.hosts = append(r.hosts, host)
	}
	slices.Sort(r.hosts)
	return r
}

// redactSelfRepo is the repository the issues go to: the settings' one, or
// the project's origin.
func redactSelfRepo(settings domain.LadoSelfWatchSettings, self domain.ProjectRecord) (domain.TrackerRepo, bool) {
	if settings.Repository != "" {
		if repo, err := domain.ParseLadoRepoRef(settings.Repository); err == nil {
			return repo, true
		}
	}
	if self.RepoOriginURL != "" {
		if repo, err := domain.LadoTrackerRepoFromOrigin(self.RepoOriginURL); err == nil {
			return repo, true
		}
	}
	return domain.TrackerRepo{}, false
}

// redactFoldIn reports whether name is one of names, without case.
func redactFoldIn(name string, names []string) bool {
	for _, n := range names {
		if n != "" && strings.EqualFold(strings.TrimSpace(n), strings.TrimSpace(name)) {
			return true
		}
	}
	return false
}

// redactBuilder collects the pairs of a redactor.
type redactBuilder struct {
	pairs []redactBuilt
	seen  map[string]bool
}

type redactBuilt struct {
	from string
	pair redactPair
}

// add adds one replacement of from; fold makes it ignore case.
func (b *redactBuilder) add(from, to string, word, fold bool) {
	if from == "" {
		return
	}
	key := from + "\x00" + to
	if fold {
		key = strings.ToLower(key)
	}
	if b.seen == nil {
		b.seen = map[string]bool{}
	}
	if b.seen[key] {
		return
	}
	b.seen[key] = true
	expr := regexp.QuoteMeta(from)
	if fold {
		expr = "(?i)" + expr
	}
	b.pairs = append(b.pairs, redactBuilt{from: from, pair: redactPair{re: regexp.MustCompile(expr), to: to, word: word}})
}

// addRepo hides a repository other than the issues' one: its host (unless
// it is the issues' host or a public one) and its owner and path.
func (b *redactBuilder) addRepo(origin string, self domain.TrackerRepo, selfOK bool, hosts map[string]bool) {
	if origin == "" {
		return
	}
	identity, err := domain.ParseRepositoryIdentity(origin)
	if err != nil {
		return
	}
	host := identity.Host
	if hostname, _, err := net.SplitHostPort(host); err == nil {
		host = hostname
	}
	host = strings.ToLower(host)
	repo, repoErr := domain.LadoTrackerRepoFromOrigin(origin)
	if repoErr == nil && selfOK && domain.LadoSameRepo(repo, self) {
		return
	}
	selfHost := strings.ToLower(self.Host)
	if !redactPublicHost(host) && (!selfOK || host != selfHost) {
		hosts[host] = true
	}
	path := identity.Namespace + "/" + identity.Name
	b.add(path, redactMarkRepo, true, true)
	selfNamespace := ""
	if selfOK {
		if slash := strings.LastIndexByte(self.Native, '/'); slash >= 0 {
			selfNamespace = self.Native[:slash]
		}
	}
	if utf8.RuneCountInString(identity.Namespace) >= redactMinRunes && !strings.EqualFold(identity.Namespace, selfNamespace) {
		b.add(identity.Namespace, redactMarkOwner, true, true)
	}
}

// redactPublicHost reports whether host is a public forge: its name says
// nothing of the developer, and the issues' own links use it.
func redactPublicHost(host string) bool {
	switch host {
	case "github.com", "www.github.com", "gitlab.com", "www.gitlab.com":
		return true
	}
	return false
}

// sorted is the pairs, longest text first, so a path is replaced before the
// folder it is in.
func (b *redactBuilder) sorted() []redactPair {
	built := slices.Clone(b.pairs)
	slices.SortStableFunc(built, func(x, y redactBuilt) int { return len(y.from) - len(x.from) })
	pairs := make([]redactPair, 0, len(built))
	for _, p := range built {
		pairs = append(pairs, p.pair)
	}
	return pairs
}
