package config

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestFlowPlanSurvivesIndexUpdates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prefs.json")
	role := AgentRole{ID: "worker", Provider: "codex", Prompt: "sample task"}
	p := DefaultPreferences()
	p.FlowWorkers = 3
	p.Flows = []Flow{
		{ID: "draft", State: "confirm"},
		{ID: "batch", State: "failed", Phase: "build", Parallel: 1, Fallback: "claude",
			Tasks: []FlowTask{
				{ID: "alpha", Title: "Prepare", Role: role, Integrated: true, Step: FlowStep{Done: true}},
				{ID: "beta", Title: "Compile", Role: role, Step: FlowStep{ThreadID: "attempt", Problem: "fixture failure", Hold: "quota"}},
				{ID: "check", Title: "Verify", Role: role, DependsOn: []string{"beta", "alpha"}},
			}},
	}
	if err := Save(path, p); err != nil {
		t.Fatal(err)
	}
	load := func() Preferences {
		t.Helper()
		got, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if got.FlowWorkers != p.FlowWorkers || !reflect.DeepEqual(got.Flows, p.Flows) {
			t.Fatalf("restored worker cap %d, flows %+v, want %d, %+v", got.FlowWorkers, got.Flows, p.FlowWorkers, p.Flows)
		}
		return got
	}
	got := load()
	got.Flows[1].State = "build"
	got.Flows[1].Tasks[1].Step = FlowStep{ThreadID: "retry", Previous: "attempt", Running: true}
	if err := SaveIndex(path, got); err != nil {
		t.Fatal(err)
	}
	p.Flows[1].State = "build"
	p.Flows[1].Tasks[1].Step = got.Flows[1].Tasks[1].Step
	load()
}
