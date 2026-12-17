package domain

import "testing"

// #186: the orchestrator auto clear defaults on with 60 minutes and 80,000
// tokens, and Valid checks both limits whether the setting is on or off.
func TestLadoOrchestratorAutoClearValid(t *testing.T) {
	def := DefaultLadoOrchestratorAutoClear()
	if !def.Enabled || def.IdleMinutes != 60 || def.ContextTokens != 80000 || !def.Valid() {
		t.Fatalf("default = %+v (valid %v), want on, 60 minutes, 80000 tokens", def, def.Valid())
	}
	for _, tc := range []struct {
		name  string
		value LadoOrchestratorAutoClear
		want  bool
	}{
		{"the lowest limits", LadoOrchestratorAutoClear{Enabled: true, IdleMinutes: 5, ContextTokens: 10000}, true},
		{"the highest limits", LadoOrchestratorAutoClear{Enabled: true, IdleMinutes: 1440, ContextTokens: 2000000}, true},
		{"off with valid limits", LadoOrchestratorAutoClear{IdleMinutes: 60, ContextTokens: 80000}, true},
		{"too short", LadoOrchestratorAutoClear{Enabled: true, IdleMinutes: 4, ContextTokens: 80000}, false},
		{"too long", LadoOrchestratorAutoClear{Enabled: true, IdleMinutes: 1441, ContextTokens: 80000}, false},
		{"too small", LadoOrchestratorAutoClear{Enabled: true, IdleMinutes: 60, ContextTokens: 9999}, false},
		{"too large", LadoOrchestratorAutoClear{Enabled: true, IdleMinutes: 60, ContextTokens: 2000001}, false},
		{"off with zero limits", LadoOrchestratorAutoClear{}, false},
	} {
		if got := tc.value.Valid(); got != tc.want {
			t.Errorf("%s: Valid(%+v) = %v, want %v", tc.name, tc.value, got, tc.want)
		}
	}
}
