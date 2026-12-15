package domain_test

import (
	"slices"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

func bundleItem(pos int, task string, stage int) domain.LadoApprovalBundleItem {
	return domain.LadoApprovalBundleItem{
		Position: pos, TaskID: domain.LadoTaskID(task), RevisionID: domain.LadoPlanRevisionID("rev-" + task), Stage: stage,
	}
}

func TestValidateLadoApprovalBundleItems(t *testing.T) {
	many := make([]domain.LadoApprovalBundleItem, 0, domain.LadoApprovalBundleMaxItems+1)
	for i := range domain.LadoApprovalBundleMaxItems + 1 {
		many = append(many, bundleItem(i, "t"+string(rune('a'+i)), 1))
	}
	for _, tc := range []struct {
		name  string
		items []domain.LadoApprovalBundleItem
		code  string
	}{
		{"one stage", []domain.LadoApprovalBundleItem{bundleItem(0, "a", 1), bundleItem(1, "b", 1)}, ""},
		{"two stages", []domain.LadoApprovalBundleItem{bundleItem(0, "a", 1), bundleItem(1, "d", 2)}, ""},
		{"empty", nil, domain.LadoBundleEmpty},
		{"too many", many, domain.LadoBundleTooMany},
		{"stage zero", []domain.LadoApprovalBundleItem{bundleItem(0, "a", 0)}, domain.LadoBundleStageInvalid},
		{"gap", []domain.LadoApprovalBundleItem{bundleItem(0, "a", 1), bundleItem(1, "d", 3)}, domain.LadoBundleStageInvalid},
		{"starts at two", []domain.LadoApprovalBundleItem{bundleItem(0, "a", 2)}, domain.LadoBundleStageInvalid},
		{"duplicate", []domain.LadoApprovalBundleItem{bundleItem(0, "a", 1), bundleItem(1, "a", 2)}, domain.LadoBundleDuplicateTask},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := domain.ValidateLadoApprovalBundleItems(tc.items)
			if tc.code == "" {
				if err != nil {
					t.Fatalf("err = %v", err)
				}
				return
			}
			var itemsErr *domain.LadoApprovalBundleItemsError
			if !errors.As(err, &itemsErr) || itemsErr.Code != tc.code {
				t.Fatalf("err = %v, want code %s", err, tc.code)
			}
		})
	}
}

func TestLadoApprovalBundleWaits(t *testing.T) {
	// 1단계 #A·#B·#C, 2단계 #D·#E, after #X.
	items := []domain.LadoApprovalBundleItem{
		bundleItem(0, "A", 1), bundleItem(1, "B", 1), bundleItem(2, "C", 1),
		bundleItem(3, "D", 2), bundleItem(4, "E", 2),
	}
	after := []domain.LadoTaskID{"X"}
	choice := func(task string, stage int) domain.LadoApprovalBundleChoice {
		return domain.LadoApprovalBundleChoice{RevisionID: domain.LadoPlanRevisionID("rev-" + task), Stage: stage}
	}
	ids := func(s ...string) []domain.LadoTaskID {
		out := make([]domain.LadoTaskID, 0, len(s))
		for _, v := range s {
			out = append(out, domain.LadoTaskID(v))
		}
		return out
	}
	for _, tc := range []struct {
		name    string
		approve []domain.LadoApprovalBundleChoice
		drop    []domain.LadoTaskID
		want    [][]domain.LadoTaskID
	}{
		{
			name:    "every item as proposed",
			approve: []domain.LadoApprovalBundleChoice{choice("A", 1), choice("B", 1), choice("C", 1), choice("D", 2), choice("E", 2)},
			want:    [][]domain.LadoTaskID{ids("X"), ids("X"), ids("X"), ids("X", "A", "B", "C"), ids("X", "A", "B", "C")},
		},
		{
			// 1단계 항목을 빼도 2단계는 그 작업을 기다린다.
			name:    "a stage 1 item left out still holds stage 2",
			approve: []domain.LadoApprovalBundleChoice{choice("D", 2)},
			want:    [][]domain.LadoTaskID{ids("X", "A", "B", "C")},
		},
		{
			// dropWaits 로만 풀린다.
			name:    "only dropWaits lets a wait go",
			approve: []domain.LadoApprovalBundleChoice{choice("D", 2)},
			drop:    ids("A", "X"),
			want:    [][]domain.LadoTaskID{ids("B", "C")},
		},
		{
			name:    "moving an item to stage 1 drops its waits on stage 1",
			approve: []domain.LadoApprovalBundleChoice{choice("A", 1), choice("D", 1)},
			want:    [][]domain.LadoTaskID{ids("X"), ids("X")},
		},
		{
			name:    "moving an item to a later stage waits for the stage it left",
			approve: []domain.LadoApprovalBundleChoice{choice("A", 3), choice("D", 2)},
			want:    [][]domain.LadoTaskID{ids("X", "B", "C", "D", "E"), ids("X", "B", "C")},
		},
		{
			name:    "an unknown revision waits for nothing",
			approve: []domain.LadoApprovalBundleChoice{{RevisionID: "rev-zzz", Stage: 2}},
			want:    [][]domain.LadoTaskID{{}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := domain.LadoApprovalBundleWaits(items, after, tc.approve, tc.drop)
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for i := range got {
				if !slices.Equal(got[i], tc.want[i]) {
					t.Errorf("item %d waits %v, want %v", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestLadoBundleWaitReaches(t *testing.T) {
	graph := map[domain.LadoTaskID][]domain.LadoTaskID{
		"T1": {"T2"},
		"T2": {"T3"},
		"T3": {"T1"},
		"U":  {"V"},
	}
	waitsOf := func(task domain.LadoTaskID) ([]domain.LadoTaskID, error) { return graph[task], nil }
	path, err := domain.LadoBundleWaitReaches([]domain.LadoTaskID{"T2"}, map[domain.LadoTaskID]bool{"T1": true}, waitsOf)
	if err != nil || !slices.Equal(path, []domain.LadoTaskID{"T2", "T3", "T1"}) {
		t.Fatalf("path = %v, err = %v", path, err)
	}
	path, err = domain.LadoBundleWaitReaches([]domain.LadoTaskID{"U"}, map[domain.LadoTaskID]bool{"T1": true}, waitsOf)
	if err != nil || path != nil {
		t.Fatalf("no cycle: path = %v, err = %v", path, err)
	}
	// A loop that never reaches a target ends.
	path, err = domain.LadoBundleWaitReaches([]domain.LadoTaskID{"T1"}, map[domain.LadoTaskID]bool{"Z": true}, waitsOf)
	if err != nil || path != nil {
		t.Fatalf("loop without target: path = %v, err = %v", path, err)
	}
	boom := errors.New("boom")
	if _, err := domain.LadoBundleWaitReaches([]domain.LadoTaskID{"T1"}, map[domain.LadoTaskID]bool{"Z": true},
		func(domain.LadoTaskID) ([]domain.LadoTaskID, error) { return nil, boom }); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}
