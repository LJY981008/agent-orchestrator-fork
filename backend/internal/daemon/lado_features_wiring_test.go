package daemon

// LADO fork (#278): the feature status through the daemon's wiring and the
// HTTP route, on a real store: an unknown project is 404, a project without
// LADO mode has no features, and a LADO project's pending skill proposal is
// counted while its draft text stays out of the answer.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

func TestLadoFeaturesWiring(t *testing.T) {
	ctx := context.Background()
	store := sqlitetest.MustOpen(t)
	at := time.Now().UTC().Truncate(time.Second)
	for _, id := range []string{"mer", "plain"} {
		if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: id, Path: t.TempDir(), RegisteredAt: at}); err != nil {
			t.Fatalf("seed project %s: %v", id, err)
		}
	}
	if _, err := store.SetLadoMode(ctx, "mer", true, at); err != nil {
		t.Fatalf("turn LADO mode on: %v", err)
	}
	const draft = "draft text that must stay out"
	if ok, err := store.CreateLadoSkillProposal(ctx, domain.LadoSkillProposal{
		ID: "sp-1", ProjectID: "mer", RunID: "run-1", Kind: domain.LadoSkillProposalUpdate, TargetKey: "update:verify",
		Skill: "verify", Title: "Fix verify", Feature: "verify", Reason: draft, Outline: []string{draft},
		Evidence:  []domain.LadoSkillSignal{{Kind: domain.LadoSkillSignalNote, Ref: "12", Title: draft}},
		Signals:   []domain.LadoSkillSignal{{Kind: domain.LadoSkillSignalNote, Ref: "12", Title: draft}},
		CreatedAt: at,
	}); err != nil || !ok {
		t.Fatalf("CreateLadoSkillProposal = %v, %v", ok, err)
	}
	log := slog.New(slog.DiscardHandler)
	svc := wireLadoFeatures(store, nil, nil, log)
	api := httptest.NewServer(httpd.NewRouterWithControl(config.Config{}, log, nil, httpd.APIDeps{LadoFeatures: svc}, httpd.ControlDeps{}))
	defer api.Close()

	get := func(project string) (int, string) {
		t.Helper()
		resp, err := http.Get(api.URL + "/api/v1/lado/projects/" + project + "/features")
		if err != nil {
			t.Fatalf("GET features of %s: %v", project, err)
		}
		defer func() { _ = resp.Body.Close() }()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}

	if status, body := get("nobody"); status != http.StatusNotFound || !strings.Contains(body, "PROJECT_NOT_FOUND") {
		t.Fatalf("unknown project = %d %s, want 404 PROJECT_NOT_FOUND", status, body)
	}
	var plain struct {
		LadoMode bool              `json:"ladoMode"`
		Features []json.RawMessage `json:"features"`
	}
	status, body := get("plain")
	if err := json.Unmarshal([]byte(body), &plain); status != http.StatusOK || err != nil || plain.LadoMode || plain.Features == nil || len(plain.Features) != 0 {
		t.Fatalf("plain project = %d %s, want LADO mode off and an empty list", status, body)
	}

	status, body = get("mer")
	if status != http.StatusOK {
		t.Fatalf("LADO project = %d %s", status, body)
	}
	if strings.Contains(body, draft) {
		t.Fatalf("the answer holds the draft's text: %s", body)
	}
	var mer struct {
		LadoMode bool `json:"ladoMode"`
		Features []struct {
			ID      string `json:"id"`
			State   string `json:"state"`
			Waiting int    `json:"waiting"`
			Error   string `json:"error"`
		} `json:"features"`
	}
	if err := json.Unmarshal([]byte(body), &mer); err != nil || !mer.LadoMode || len(mer.Features) != 14 {
		t.Fatalf("LADO project = %s (%v), want LADO mode on and 14 features", body, err)
	}
	for _, f := range mer.Features {
		switch f.ID {
		case "skill_proposals":
			if f.Waiting != 1 {
				t.Fatalf("skill_proposals = %+v, want one waiting proposal", f)
			}
		case "knowledge_garden", "asks":
			if f.State != "unknown" || f.Error == "" {
				t.Fatalf("%s without its reader = %+v, want unknown with an error", f.ID, f)
			}
		default:
			if f.State == "unknown" {
				t.Fatalf("%s = %+v, want it read from the store", f.ID, f)
			}
		}
	}
}
