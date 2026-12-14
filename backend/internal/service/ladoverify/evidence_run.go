package ladoverify

// LADO fork (#123): the reads the run evidence of a head is checked against,
// the verify skill in the head's tree and AO's versions of the files the
// run section names. A read that fails is neither the evidence item's error,
// which would make the item wait, nor part of the record: the record keeps
// what the head's previous record had, else a fixed class, and the error
// goes to the log only, as the protection item keeps only an error's class.

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// runReads reads whether the head's tree holds the verify skill and what AO
// holds of each file run names (nil for none). A failed read takes the
// value of the head's previous record, read once and only then; without
// one the skill is unread and a file's state unread.
func (s *Service) runReads(ctx context.Context, in headInputs, run *EvidenceRun) (VerifySkillLookup, map[string]domain.LadoRunArtifact) {
	var previous *domain.LadoRunEvidence
	loaded := false
	previousRun := func() *domain.LadoRunEvidence {
		if !loaded {
			loaded, previous = true, s.previousRun(ctx, in)
		}
		return previous
	}
	skill, err := s.headVerifySkill(ctx, in)
	if err != nil {
		s.deps.Log.Warn("LADO could not read whether the head holds the verify skill", "session", in.exec.SessionID,
			"head", in.head, "err", redactedErrorLine(err))
		skill = VerifySkillLookup{Unread: true}
		if p := previousRun(); p != nil {
			skill = VerifySkillLookup{Path: p.VerifySkill, Unread: p.VerifySkillUnread}
		}
	}
	if run == nil || len(run.Artifacts) == 0 {
		return skill, nil
	}
	artifacts := make(map[string]domain.LadoRunArtifact, len(run.Artifacts))
	for _, name := range run.Artifacts {
		artifact, err := s.runArtifact(ctx, in.exec.SessionID, name)
		if err != nil {
			s.deps.Log.Warn("LADO could not read AO's versions of a file the run evidence names", "session", in.exec.SessionID,
				"head", in.head, "path", name, "err", redactedErrorLine(err))
			artifact = domain.LadoRunArtifact{Path: name, State: domain.LadoRunArtifactUnread}
			if p := previousRun(); p != nil {
				if i := slices.IndexFunc(p.Artifacts, func(a domain.LadoRunArtifact) bool { return a.Path == name }); i >= 0 {
					artifact = p.Artifacts[i]
				}
			}
		}
		artifacts[name] = artifact
	}
	return skill, artifacts
}

// headVerifySkill reads the first verify skill path the head's tree holds in
// the repository verified. A git that cannot list a tree's paths, or no
// head, is unread for good and not an error; a head the repository lacks
// is an error, for a later pass may read it.
func (s *Service) headVerifySkill(ctx context.Context, in headInputs) (VerifySkillLookup, error) {
	tree, ok := s.deps.Git.(treePather)
	if !ok || in.head == "" {
		return VerifySkillLookup{Unread: true}, nil
	}
	if in.headMissing {
		return VerifySkillLookup{}, errHeadUnavailable
	}
	held, err := tree.TreePaths(ctx, in.dir, in.head, domain.LadoVerifySkillPaths())
	if err != nil {
		return VerifySkillLookup{}, err
	}
	if len(held) == 0 {
		return VerifySkillLookup{}, nil
	}
	return VerifySkillLookup{Path: held[0]}, nil
}

// runArtifact is what AO holds of one file of the session's artifact
// folder: its newest version, or missing.
func (s *Service) runArtifact(ctx context.Context, session domain.SessionID, name string) (domain.LadoRunArtifact, error) {
	if s.deps.Artifacts == nil {
		return domain.LadoRunArtifact{}, errors.New("LADO reads no artifact versions")
	}
	versions, err := s.deps.Artifacts.Versions(ctx, session, name)
	if err != nil {
		return domain.LadoRunArtifact{}, errors.Errorf("list the versions of %s: %w", name, err)
	}
	if len(versions) == 0 {
		return domain.LadoRunArtifact{Path: name, State: domain.LadoRunArtifactMissing}, nil
	}
	newest := versions[0]
	for _, version := range versions[1:] {
		if version.Version > newest.Version {
			newest = version
		}
	}
	return domain.LadoRunArtifact{Path: name, State: domain.LadoRunArtifactFound, Version: int(newest.Version), SHA256: newest.SHA256}, nil
}

// previousRun is the run evidence of the head's stored record, nil when
// there is none or LADO cannot read it.
func (s *Service) previousRun(ctx context.Context, in headInputs) *domain.LadoRunEvidence {
	record, found, err := s.deps.Store.GetLadoVerification(ctx, in.exec.SessionID, in.head)
	if err != nil {
		s.deps.Log.Warn("LADO could not read the head's previous record for its run evidence", "session", in.exec.SessionID,
			"head", in.head, "err", redactedErrorLine(err))
		return nil
	}
	if !found {
		return nil
	}
	i := slices.IndexFunc(record.Items, func(item domain.LadoVerifyItem) bool { return item.Kind == domain.LadoVerifyEvidence })
	if i < 0 || len(record.Items[i].Details) == 0 {
		return nil
	}
	var details domain.LadoEvidenceDetails
	if err := json.Unmarshal(record.Items[i].Details, &details); err != nil {
		return nil
	}
	return details.Run
}
