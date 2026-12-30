package cli

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/skillassets"
)

var ladoCommandMention = regexp.MustCompile(`ao lado( [a-z][a-z0-9-]*)+`)

// Every `ao lado …` command the standing instructions and the using-ao guide
// name is in the command tree: a word past a command without subcommands is
// its argument, a word left at a command with subcommands is a wrong name.
func TestLadoInstructionsNameRealCommands(t *testing.T) {
	mentions := map[string]string{domain.LadoFeaturesCommand: "domain.LadoFeaturesCommand"}
	guide, err := skillassets.Files()
	if err != nil {
		t.Fatalf("using-ao files: %v", err)
	}
	if err := fs.WalkDir(guide, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".md") {
			return err
		}
		b, err := fs.ReadFile(guide, path)
		if err != nil {
			return err
		}
		for _, m := range ladoCommandMention.FindAllString(string(b), -1) {
			mentions[m] = path
		}
		return nil
	}); err != nil {
		t.Fatalf("read the using-ao guide: %v", err)
	}
	if _, ok := mentions["ao lado features"]; !ok || len(mentions) < 2 {
		t.Fatalf("the guide names no ao lado command besides the constant: %v", mentions)
	}
	for mention, where := range mentions {
		words := strings.Fields(mention)[1:]
		found, rest, err := NewRootCommand(Deps{}).Find(words)
		if err != nil || found.CommandPath() == "ao lado" || (len(rest) > 0 && found.HasSubCommands()) {
			t.Errorf("%s names %q, which is no command: found %q, left %v, %v", where, mention, found.CommandPath(), rest, err)
		}
	}
}
