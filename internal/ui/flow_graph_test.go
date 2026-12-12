package coveui

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cove/internal/components"
	"cove/internal/config"
	"github.com/egoist/mygo/ui"
)

func TestFlowGraphMotion(t *testing.T) {
	for _, tc := range []struct {
		state                string
		dark, reduced, moves bool
	}{
		{"revise", true, false, true},
		{"build", false, false, true},
		{"plan", true, false, true},
		{"plan", false, true, false},
		{"revise", true, true, false},
		{"paused", false, false, false},
		{"done", true, false, false},
	} {
		name := tc.state
		if tc.reduced {
			name += "-reduced"
		}
		t.Run(name, func(t *testing.T) {
			a := NewApp()
			a.DisableLiveTerminal()
			defer a.Close()
			codex, claude := config.AgentRole{Provider: "codex"}, config.AgentRole{Provider: "claude"}
			f := &config.Flow{ID: "example", State: tc.state, Roles: [4]config.AgentRole{codex, claude, codex, claude}, RepairOwner: "api",
				Tasks: []config.FlowTask{
					{ID: "ui", Title: "Search page", Role: claude, Step: config.FlowStep{Done: true}},
					{ID: "api", Title: "Search API", Role: codex, Step: config.FlowStep{Running: tc.state == "build", Done: tc.state != "build"}},
				}}
			a.Threads = []*Thread{{ID: "worker", Status: StatusRunning}}
			f.Tasks[1].Step.ThreadID = "worker"
			f.Steps[flowPlan].Done = true
			if tc.state == "plan" {
				f.Phase = "plan"
				f.Steps[flowPlan] = config.FlowStep{ThreadID: "worker", Running: true}
				f.Tasks = nil
			}
			p := components.NewPalette(tc.dark)
			tt := ui.NewTester(func() {
				ui.Current().SetTheme(components.UITheme(p))
				a.renderFlowGraph(p, f, newFlowConsole(f, flowPlan))
			}, 740, 262)
			tt.SetReduceMotion(tc.reduced)
			tt.Advance(400 * time.Millisecond)
			before := tt.Image()
			tt.Advance(420 * time.Millisecond)
			after := tt.Image()
			if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
				savePNG(t, filepath.Join(dir, "graph-"+name+".png"), after)
			}
			if changed := !bytes.Equal(before.Pix, after.Pix); changed != tc.moves {
				t.Fatalf("moving=%v, want %v (reduced=%v)", changed, tc.moves, tc.reduced)
			}
			if tc.reduced {
				tt.SetReduceMotion(false)
				tt.Advance(200 * time.Millisecond)
				resumed := tt.Image()
				tt.Advance(300 * time.Millisecond)
				if bytes.Equal(resumed.Pix, tt.Image().Pix) {
					t.Fatal("motion did not resume after changing desktop preferences")
				}
			}
		})
	}
}

func TestFlowGraphDirection(t *testing.T) {
	a := NewApp()
	a.DisableLiveTerminal()
	defer a.Close()
	f := &config.Flow{State: "build", Tasks: []config.FlowTask{
		{ID: "a", Step: config.FlowStep{Done: true}},
		{ID: "b", DependsOn: []string{"a"}, Step: config.FlowStep{Running: true}},
	}}
	points := []flowPoint{{index: flowPlan}, {index: firstTask}, {index: firstTask + 1}, {index: flowReview}}
	edges := flowWires(f, points)
	check := func(from, to int, reverse bool) {
		t.Helper()
		active, back := a.flowPulses(f, points, edges)
		if len(active) != 1 || active[0].from.index != from || active[0].to.index != to || back != reverse {
			t.Fatalf("%s: active=%v reverse=%t", f.State, active, back)
		}
	}
	if active, _ := a.flowPulses(f, points, edges); len(active) != 0 {
		t.Fatal("blocked graph still active")
	}
	a.Threads = []*Thread{{ID: "worker", Status: StatusRunning}}
	f.Tasks[1].Step.ThreadID = "worker"
	check(firstTask, firstTask+1, false)
	f.Tasks[1].Step = config.FlowStep{Done: true}
	f.State = "test"
	f.Steps[flowTest] = config.FlowStep{ThreadID: "worker", Running: true}
	check(firstTask+1, flowReview, false)
	f.Steps[flowTest].Running = false
	f.State, f.RepairOwner = "revise", "a"
	check(firstTask, flowReview, true)
	f.RepairOwner = "b"
	check(firstTask+1, flowReview, true)
	f.Archived = true
	if active, _ := a.flowPulses(f, points, edges); len(active) != 0 {
		t.Fatal("archived graph still active")
	}
}
