package coveui

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cove/internal/components"
	"cove/internal/config"
	"github.com/egoist/mygo/ui"
)

func TestFlowGraphZoom(t *testing.T) {
	for _, locale := range []string{"en", "zh-Hans"} {
		t.Run(locale, func(t *testing.T) {
			a, tt := newHeadlessApp(locale == "zh-Hans", locale)
			defer a.Close()
			role := config.AgentRole{Provider: "codex"}
			f := a.newFlow(a.Repos[0], "Sample workflow", [4]config.AgentRole{role, role, role, role})
			f.State = "paused"
			f.Tasks = []config.FlowTask{{ID: "ui", Title: "Build form", Role: role}, {ID: "api", Title: "Build endpoint", Role: role}}
			f.Tasks[0].Step.ThreadID = "sample-worker"
			a.Threads = append(a.Threads, &Thread{ID: "sample-worker", Provider: ProviderCodex, Branch: "task/sample-form"})
			a.showFlow(f)
			tt.Frame()
			node := func() ui.Rect {
				t.Helper()
				var r ui.Rect
				frameUntil(t, tt, "measured task node", func() bool {
					r, _ = tt.Find("ui · Build form")
					return r.W > 0 && r.H > 0
				})
				return r
			}
			click := func(key string) {
				t.Helper()
				if err := tt.Click(a.t(key)); err != nil {
					t.Fatal(err)
				}
			}
			shot := func(name string) {
				if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
					savePNG(t, filepath.Join(dir, "graph-"+locale+"-"+name+".png"), tt.Image())
				}
			}
			base := node()
			click("flow.zoomIn")
			if r := node(); r.W <= base.W || r.H <= base.H {
				t.Fatalf("zoom in did not enlarge node: %v -> %v", base, r)
			}
			shot("large")
			click("flow.zoomReset")
			if node().W != base.W {
				t.Fatalf("reset did not restore the original size: %v -> %v", base, node())
			}
			click("flow.zoomOut")
			small := node()
			if small.W >= base.W || small.H >= base.H {
				t.Fatal("zoom out did not shrink node")
			}
			shot("small")
			click("flow.tasksView")
			click("flow.graph")
			if node().W != small.W {
				t.Fatal("switching views reset zoom")
			}
			tt.Pinch(node().Center(), 1.5)
			tt.Frame()
			large := node()
			if large.W <= base.W {
				t.Fatal("pinch did not magnify graph")
			}
			if math.Abs(float64(large.Center().X-small.Center().X)) > 1 {
				t.Errorf("pinch moved the task away from the pointer: %v -> %v", small, large)
			}
			tt.Scroll(large.Center(), 40, 0)
			tt.Frame()
			if r := node(); math.Abs(float64(r.W-large.W)) > .01 || r.X >= large.X {
				t.Fatalf("expected horizontal pan without zoom: %v -> %v", large, r)
			}
			tt.Wheel(node().Center(), 0, 60, false, ui.Ctrl)
			tt.Frame()
			if node().W >= large.W {
				t.Fatal("modified wheel did not shrink graph")
			}
			tt.Pinch(node().Center(), 10)
			if !tt.HasText("200%") {
				t.Fatal("expected maximum zoom")
			}
			tt.Pinch(node().Center(), .01)
			if !tt.HasText("50%") {
				t.Fatal("expected minimum zoom")
			}
			tt.ClickAt(node().Center())
			if !tt.HasText("task/sample-form") {
				t.Fatal("zoomed task not selectable")
			}
		})
	}
}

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
