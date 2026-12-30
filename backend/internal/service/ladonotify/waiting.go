package ladonotify

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

const (
	waitingCountEvery = time.Hour
	materialFirstStep = 5
)

// collectWaiting reads each project's waiting facts at most once an hour,
// only while it has a live orchestrator, and queues one waiting notice per
// ISO week of the PC's time zone and one material notice each time a
// feature's material passes another doubling step from 5.
func (s *Service) collectWaiting(ctx context.Context, lang domain.LadoResponseLanguage, now time.Time) error {
	if s.deps.Waiting == nil {
		return nil
	}
	projects, err := s.deps.Waiting.Projects(ctx)
	if err != nil {
		return err
	}
	var problems []error
	for _, project := range projects {
		if !s.countDue(project, now) {
			continue
		}
		_, _, live, err := s.deps.Orchestrators.Orchestrator(ctx, project)
		if err != nil {
			problems = append(problems, errors.Errorf("find the orchestrator of %s: %w", project, err))
			continue
		}
		if !live {
			continue
		}
		s.markCounted(project, now)
		facts, err := s.deps.Waiting.WaitingFacts(ctx, project)
		if err != nil {
			problems = append(problems, errors.Errorf("read the waiting results of %s: %w", project, err))
			continue
		}
		if facts.waitingTotal() > 0 {
			s.add(ctx, project, waitingKey(project, now, s.deps.Local), waitingNoticeIn(lang, facts), now, now)
		}
		features := make([]string, 0, len(facts.Material))
		for feature := range facts.Material {
			features = append(features, feature)
		}
		sort.Strings(features)
		for _, feature := range features {
			count := facts.Material[feature]
			step := materialStep(count)
			if step == 0 {
				continue
			}
			key := fmt.Sprintf("material:%s:%s:%d", project, feature, step)
			s.add(ctx, project, key, materialNoticeIn(lang, feature, count), now, now)
		}
	}
	return errors.Join(problems...)
}

func (s *Service) countDue(project domain.ProjectID, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	last, ok := s.counted[project]
	return !ok || now.Sub(last) >= waitingCountEvery
}

func (s *Service) markCounted(project domain.ProjectID, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.counted[project] = now
}

func waitingKey(project domain.ProjectID, now time.Time, local *time.Location) string {
	year, week := now.In(local).ISOWeek()
	return fmt.Sprintf("waiting:%s:%d-W%02d", project, year, week)
}

// materialStep is the largest of 5, 10, 20, 40… that count reaches, 0 below 5.
func materialStep(count int) int {
	step := 0
	for v := materialFirstStep; v <= count; v *= 2 {
		step = v
		if v > count/2 {
			break
		}
	}
	return step
}
