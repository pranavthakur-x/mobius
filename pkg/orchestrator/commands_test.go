package orchestrator

import (
	"sync"
	"testing"
)

func TestParseTellSteerRequiresKnownTeam(t *testing.T) {
	chdirModuleRoot(t)
	ws := newTestWorkspace(t, &recordingProvider{})

	cases := []struct {
		name   string
		input  string
		kind   commandKind
		teamID string
	}{
		{name: "tell me question", input: "Tell me about agentic flow", kind: cmdNone},
		{name: "tell me lowercase", input: "tell me about agentic flow", kind: cmdNone},
		{name: "also tell me", input: "Also tell me about the PI agent", kind: cmdNone},
		{name: "tell known team", input: "tell engineering keep going", kind: cmdTell, teamID: "engineering"},
		{name: "tell team display name", input: "tell Engineering keep going", kind: cmdTell, teamID: "engineering"},
		{name: "tell team with to", input: "tell engineering to focus on tests", kind: cmdTell, teamID: "engineering"},
		{name: "steer known team", input: "steer engineering focus on tests", kind: cmdSteer, teamID: "engineering"},
		{name: "steer unknown token", input: "steer me please", kind: cmdNone},
		{name: "product team", input: "tell product stay on scope", kind: cmdTell, teamID: "product"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseInput(tc.input, ws.manager)
			if got.kind != tc.kind {
				t.Fatalf("kind = %v, want %v", got.kind, tc.kind)
			}
			if got.teamID != tc.teamID {
				t.Fatalf("teamID = %q, want %q", got.teamID, tc.teamID)
			}
		})
	}
}

func TestResolveTeamID(t *testing.T) {
	chdirModuleRoot(t)
	ws := newTestWorkspace(t, &recordingProvider{})

	id, ok := ws.manager.ResolveTeamID("engineering")
	if !ok || id != "engineering" {
		t.Fatalf("id match: got %q %v", id, ok)
	}
	id, ok = ws.manager.ResolveTeamID("Engineering")
	if !ok || id != "engineering" {
		t.Fatalf("name match: got %q %v", id, ok)
	}
	if _, ok := ws.manager.ResolveTeamID("me"); ok {
		t.Fatal("english 'me' must not resolve as a team")
	}
}

func TestConcurrentRunningWorkersAndResolveTeam(t *testing.T) {
	chdirModuleRoot(t)
	ws := newTestWorkspace(t, &recordingProvider{})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 40; j++ {
				_ = ws.manager.RunningWorkers()
				_, _ = ws.manager.ResolveTeamID("engineering")
				_, _ = ws.manager.ResolveTeamID("me")
				_ = ws.manager.TryClaim("engineering", "code_review")
				_ = ws.manager.IsClaimed("engineering", "code_review")
				ws.manager.Release("engineering", "code_review")
			}
		}()
	}
	wg.Wait()
}
