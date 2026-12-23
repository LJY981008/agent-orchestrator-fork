package ladoknowledge

// LADO fork: the knowledge notes with their sources, for the skill proposals
// (#237). The proposal service ties a note to the folders a group of merged
// tasks changed by the files the note relies on; Index is a result
// structure without them, so the service reads the folder here.

import (
	"context"
	"slices"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// SourceNote is one active note with the files it relies on.
type SourceNote struct {
	Slug    string
	Title   string
	Sources []string // paths relative to the repository root; in a workspace, to the workspace root, so a child's start with its folder
}

// SourceNotes returns the project's active notes in slug order, each with
// its sources' paths in the order the note lists them. Archived notes are
// not in the folder's notes and are left out, as are the notes LADO cannot
// read; a note whose front matter is not valid has no sources, as in Index.
// A folder of another repository (survey's foreign) gives an empty list.
//
// It reads the folder as Index and survey do: syncLocked first takes the
// notes edited by hand, which may record audit events. It does not compare
// the notes with the base branch: the only git it runs is the folder owner's
// identity check.
func (s *Service) SourceNotes(ctx context.Context, projectID domain.ProjectID) ([]SourceNote, error) {
	p, err := s.project(ctx, projectID)
	if err != nil {
		return nil, err
	}
	f := s.folder(projectID)
	owner, err := readOwner(f)
	if err != nil {
		return nil, apierr.Internal(CodeFailed, "LADO could not read the knowledge folder's owner")
	}
	if owner != nil && foreign(owner, s.identity(ctx, p)) {
		return []SourceNote{}, nil
	}

	unlock := s.lock(projectID)
	snap, events, err := s.syncLocked(projectID, f)
	unlock()
	s.audit(ctx, events...)
	if err != nil {
		return nil, apierr.Internal(CodeFailed, "LADO could not read the knowledge folder")
	}

	out := make([]SourceNote, 0, len(snap.files))
	for slug, data := range snap.files {
		n := readNote(slug, data)
		paths := make([]string, 0, len(n.Sources))
		for _, src := range n.Sources {
			paths = append(paths, src.Path)
		}
		out = append(out, SourceNote{Slug: slug, Title: n.Title, Sources: paths})
	}
	slices.SortFunc(out, func(a, b SourceNote) int { return strings.Compare(a.Slug, b.Slug) })
	return out, nil
}
