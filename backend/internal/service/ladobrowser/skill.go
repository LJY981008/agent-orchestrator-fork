package ladobrowser

import (
	_ "embed" // the lado-browser skill
	"os"
	"path/filepath"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

//go:embed skill/SKILL.md
var skillMD []byte

// Skill returns the embedded lado-browser SKILL.md.
func Skill() []byte { return append([]byte(nil), skillMD...) }

// InstallSkill writes the embedded SKILL.md to
// <dataDir>/lado/skills/lado-browser/SKILL.md, replacing what is there. The
// daemon calls it when it starts, so a new build refreshes the copy the
// workers' instructions point at. It writes a temporary file and renames it,
// so a worker reading the skill never sees half of it.
func InstallSkill(dataDir string) error {
	p := domain.LadoBrowserSkillPath(dataDir)
	if p == "" {
		return errors.New("install the LADO browser skill: AO's data folder is empty")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return errors.Errorf("install the LADO browser skill: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".SKILL-*.md")
	if err != nil {
		return errors.Errorf("install the LADO browser skill: %w", err)
	}
	_, werr := tmp.Write(skillMD)
	cerr := tmp.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmp.Name(), 0o644)
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), p)
	}
	if werr != nil {
		_ = os.Remove(tmp.Name())
		return errors.Errorf("install the LADO browser skill: %w", werr)
	}
	return nil
}
