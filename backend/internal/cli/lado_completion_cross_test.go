package cli

// LADO fork (#122): the completion judge's standing instructions against the
// hook that judges its tool calls. Every command block a judge reads,
// rendered by ladotask as the judge's session gets it, must pass the judge's
// hook decision, the read commands its instructions teach must pass too, and
// the write commands those instructions forbid must not, so no instruction
// teaches a command its hook refuses or lets through one it forbids.

import (
	"context"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

func TestLadoCompletionJudgeInstructionsPassTheJudgeHook(t *testing.T) {
	ctx := context.Background()
	check := domain.LadoCompletionCheckID(domain.LadoCompletionCheckIDPrefix + "0f3c9a")
	judgeID := domain.LadoJudgeClientRequestID(check, 1)
	sessions := crossSessions{
		"judge": {ID: "judge", ProjectID: "demo", Kind: domain.KindWorker, ClientRequestID: judgeID},
	}
	src := ladotask.PromptSource{Settings: crossLadoSettings{}, Sessions: sessions, Knowledge: crossKnowledge{}}
	standing, err := src.Standing(ctx, domain.KindWorker, "demo", "judge", domain.HarnessClaudeCode)
	if err != nil {
		t.Fatalf("judge's standing instructions: %v", err)
	}
	text := standing.Text
	if !strings.Contains(text, "## LADO completion judge") {
		t.Fatalf("the judge's standing instructions have no judge section:\n%s", text)
	}

	blocks := crossShellBlocks(text)
	submits := 0
	for _, block := range blocks {
		if !ladoJudgeCommand(block) {
			t.Errorf("the judge's hook refuses a command its instructions show:\n%s", block)
		}
		if got, ok := domain.LadoCompletionSubmitMatches(block); ok {
			submits++
			if got != check {
				t.Errorf("an instruction submits check %q, want %q", got, check)
			}
		}
	}
	if submits != 2 {
		t.Errorf("the judge's instructions show %d submit commands, want the complete and the incomplete example", submits)
	}
	// No block teaches a command a judge must not run.
	for _, block := range blocks {
		for _, forbidden := range []string{"ao report", "ao lado knowledge write", "ao lado plan submit", "git commit", "git push", "gh pr create"} {
			if strings.Contains(block, forbidden) {
				t.Errorf("a judge's command block runs %q:\n%s", forbidden, block)
			}
		}
	}

	// The read commands the instructions and the judge's first message teach
	// (ladotask judgeSection, judgeMessage) pass the hook.
	head, base := strings.Repeat("a", 40), strings.Repeat("b", 40)
	for _, cmd := range []string{
		"git diff " + base + " " + head,
		"git diff --stat " + base + " " + head,
		"git log " + base + ".." + head,
		"git show " + head + ":backend/internal/domain/lado_completion.go",
		"git diff origin/main..." + head,
		"git -C backend diff " + base + " " + head,
		"git -C frontend show " + head + ":src/main.ts | head -50",
		"git diff " + base + " " + head + " | grep -n Completion",
		"gh pr view 12",
	} {
		if !ladoJudgeCommand(cmd) {
			t.Errorf("the judge's hook refuses a read command its instructions teach: %s", cmd)
		}
	}
	// The commands the instructions forbid stay refused.
	for _, cmd := range []string{
		"git commit -am done",
		"git push origin HEAD",
		"ls -la",
		"cat go.mod",
		"git diff " + base + " " + head + " 2>&1",
		"git status && git log",
		"go test ./...",
		"ao report --done --note judged",
		"ao lado knowledge write --note area-map",
		"ao lado plan submit --request req-1",
		"gh pr create --fill",
	} {
		if ladoJudgeCommand(cmd) {
			t.Errorf("the judge's hook allows a command its instructions forbid: %s", cmd)
		}
	}
}
