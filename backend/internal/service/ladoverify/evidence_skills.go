package ladoverify

// LADO fork (#236): the skills section of an evidence file. The worker
// names, under `skills:`, the skills it read beyond the plan, the skills that
// say something wrong and the skills that should exist. LADO reads the
// section apart from the head, the criteria and the run, so a section of the
// wrong shape changes none of them, and hands it to Deps.SkillReports once
// per pinned version. It never enters the evidence item, the record or its
// hash.
//
// In a workspace project (#239) an update and a candidate may name, in repo,
// the repository folder their skill is in ("." for the workspace folder),
// and extra may name a skill as "<repo>/<skill>". A report without repo, the
// form before #239 and a single repository project's, reads as it did.

import (
	"context"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// SkillReports stores what a session's evidence file reported of the
// project's skills (ladoskill): its waiting skill notes, which a newer
// report of the session replaces.
type SkillReports interface {
	RecordSkillReport(ctx context.Context, session domain.SessionID, report domain.LadoSkillReport) error
}

// ParseEvidenceSkills reads the skills section of an evidence file's front
// matter, cleaned by domain.CleanLadoSkillReport. A front matter without
// the section, or with an empty one, is an empty report; ok is false when
// the file has no front matter LADO can read or the section does not have
// the format's shape, such as extra as text or an update that is a list.
// It reads only the section: the rest of the front matter may be of any
// shape.
func ParseEvidenceSkills(data []byte) (report domain.LadoSkillReport, ok bool) {
	if !utf8.Valid(data) {
		return domain.LadoSkillReport{}, false
	}
	front, _, found := domain.SplitLadoFrontMatter(string(data))
	if !found {
		return domain.LadoSkillReport{}, false
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(front), &doc); err != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return domain.LadoSkillReport{}, false
	}
	var node *yaml.Node
	mapping := doc.Content[0]
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if key := mapping.Content[i]; key.Kind == yaml.ScalarNode && key.Value == "skills" {
			node = mapping.Content[i+1]
		}
	}
	for node != nil && node.Kind == yaml.AliasNode {
		node = node.Alias
	}
	if node == nil || (node.Kind == yaml.ScalarNode && node.Tag == "!!null") {
		return domain.CleanLadoSkillReport(domain.LadoSkillReport{}), true
	}
	if node.Kind != yaml.MappingNode {
		return domain.LadoSkillReport{}, false
	}
	var raw struct {
		Extra   []string `yaml:"extra"`
		Updates []struct {
			Repo  string `yaml:"repo"`
			Skill string `yaml:"skill"`
			Wrong string `yaml:"wrong"`
			Right string `yaml:"right"`
		} `yaml:"updates"`
		Candidates []struct {
			Repo   string `yaml:"repo"`
			Name   string `yaml:"name"`
			Covers string `yaml:"covers"`
		} `yaml:"candidates"`
	}
	if err := node.Decode(&raw); err != nil {
		return domain.LadoSkillReport{}, false
	}
	parsed := domain.LadoSkillReport{Extra: raw.Extra}
	for _, u := range raw.Updates {
		parsed.Updates = append(parsed.Updates, domain.LadoSkillUpdate{Repo: u.Repo, Skill: u.Skill, Wrong: u.Wrong, Right: u.Right})
	}
	for _, c := range raw.Candidates {
		parsed.Candidates = append(parsed.Candidates, domain.LadoSkillCandidate{Repo: c.Repo, Name: c.Name, Covers: c.Covers})
	}
	return domain.CleanLadoSkillReport(parsed), true
}

// reportSkills hands the skills section of the session's pinned evidence
// file to Deps.SkillReports, once per version (by its sha256) while this
// daemon runs: a file without the section is an empty report, which clears
// the notes an earlier file left waiting; a section of the wrong shape is
// not handed on. A failed report is logged and tried again on the next
// pass.
func (s *Service) reportSkills(ctx context.Context, session domain.SessionID, ref *EvidenceFileRef, data []byte) {
	if s.deps.SkillReports == nil || ref == nil || data == nil {
		return
	}
	s.mu.Lock()
	done := s.skillsReported[session] == ref.SHA256
	s.mu.Unlock()
	if done {
		return
	}
	report, ok := ParseEvidenceSkills(data)
	if ok {
		if err := s.deps.SkillReports.RecordSkillReport(ctx, session, report); err != nil {
			s.deps.Log.Warn("LADO could not store the skills an evidence file reported; it tries again", "session", session,
				"version", ref.Version, "err", redactedErrorLine(err))
			return
		}
	}
	s.mu.Lock()
	if s.skillsReported == nil {
		s.skillsReported = map[domain.SessionID]string{}
	}
	s.skillsReported[session] = ref.SHA256
	s.mu.Unlock()
}
