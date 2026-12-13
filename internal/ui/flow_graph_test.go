package coveui

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cove/internal/components"
	"cove/internal/config"
	"cove/internal/git"
	"github.com/egoist/mygo/style"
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

func TestFlowLevelsFallbackAndCrossingOrder(t *testing.T) {
	// 1. Cyclic and dangling dependencies must never silently disappear from levels.
	cyclic := &config.Flow{Tasks: []config.FlowTask{
		{ID: "ok", Title: "OK"},
		{ID: "cycA", Title: "Cycle A", DependsOn: []string{"cycB"}},
		{ID: "cycB", Title: "Cycle B", DependsOn: []string{"cycA"}},
		{ID: "missing", Title: "Missing dep", DependsOn: []string{"does-not-exist"}},
	}}
	levels := flowLevels(cyclic)
	seen := map[int]bool{}
	for _, lv := range levels {
		for _, idx := range lv {
			seen[idx] = true
		}
	}
	for i := range cyclic.Tasks {
		if !seen[firstTask+i] {
			t.Fatalf("task %q (index %d) dropped from flowLevels: %v", cyclic.Tasks[i].ID, firstTask+i, levels)
		}
	}

	// Missing dependency must not leave a task with zero incoming wires.
	var pts []flowPoint
	for c, lv := range levels {
		for r, idx := range lv {
			pts = append(pts, flowPoint{index: idx, x: float32(c * 200), y: float32(r * 120)})
		}
	}
	edges := flowWires(cyclic, pts)
	hasIncoming := false
	missingIdx := firstTask + 3
	for _, e := range edges {
		if e.to.index == missingIdx {
			hasIncoming = true
		}
	}
	if !hasIncoming {
		t.Fatalf("task with missing dependency has no incoming wire: %v", edges)
	}

	// 2. Barycenter ordering should align level-2 tasks with their level-1 predecessors to avoid edge crossings.
	crossed := &config.Flow{Tasks: []config.FlowTask{
		{ID: "top"},
		{ID: "bot"},
		{ID: "forBot", DependsOn: []string{"bot"}},
		{ID: "forTop", DependsOn: []string{"top"}},
	}}
	ordered := flowLevels(crossed)
	if len(ordered) != 4 || len(ordered[2]) != 2 {
		t.Fatalf("unexpected levels: %v", ordered)
	}
	if ordered[2][0] != firstTask+3 || ordered[2][1] != firstTask+2 {
		t.Fatalf("level 2 not ordered to minimize crossings: got %v, want [%d %d]", ordered[2], firstTask+3, firstTask+2)
	}
}

func TestFlowGraphLongEdgeLaneAlignment(t *testing.T) {
	a := NewApp()
	a.DisableLiveTerminal()
	defer a.Close()
	f := &config.Flow{
		State: "build",
		Tasks: []config.FlowTask{
			{ID: "a", Step: config.FlowStep{Done: true}},
			{ID: "b", Step: config.FlowStep{Done: true}},
			{ID: "c", DependsOn: []string{"a"}, Step: config.FlowStep{Done: true}},
			{ID: "d", DependsOn: []string{"c"}, Step: config.FlowStep{Running: true}},
		},
	}
	a.Threads = []*Thread{{ID: "worker", Status: StatusRunning}}
	f.Tasks[3].Step.ThreadID = "worker"

	levels := flowLevels(f)
	layout := computeFlowGraphLayout(f, levels, 900)

	// Task "b" sits in level 1 and connects straight to flowReview (level 4), skipping levels 2 and 3.
	var longStatic *flowWire
	for i := range layout.edges {
		e := &layout.edges[i]
		if e.from.index == firstTask+1 && e.to.index == flowReview {
			longStatic = e
			break
		}
	}
	if longStatic == nil {
		t.Fatalf("expected long-span edge from b to review, got %+v", layout.edges)
	}
	if longStatic.lane == 0 {
		t.Fatalf("expected non-zero routing lane for long-span edge: %+v", longStatic)
	}

	// Verify active forward pulse preserves the exact same lane as its static edge.
	f.Tasks[3].Step = config.FlowStep{Done: true}
	f.State = "test"
	f.Steps[flowTest] = config.FlowStep{ThreadID: "worker", Running: true}
	active, reverse := a.flowPulses(f, layout.points, layout.edges)
	if reverse {
		t.Fatal("expected forward pulse in test state")
	}
	foundPulse := false
	for _, pe := range active {
		if pe.from.index == longStatic.from.index && pe.to.index == longStatic.to.index {
			foundPulse = true
			if pe.lane != longStatic.lane {
				t.Fatalf("pulse lane %d != static lane %d", pe.lane, longStatic.lane)
			}
		}
	}
	if !foundPulse {
		t.Fatalf("expected active pulse on long-span edge, got %+v", active)
	}

	// Reverse repair edge to an intermediate worker ("a") must also receive a dedicated non-colliding lane.
	f.Steps[flowTest].Running = false
	f.State, f.RepairOwner = "revise", "a"
	revEdges, isRev := a.flowPulses(f, layout.points, layout.edges)
	if !isRev || len(revEdges) != 1 {
		t.Fatalf("expected single reverse pulse, got %+v (reverse=%v)", revEdges, isRev)
	}
	if revEdges[0].lane == 0 || revEdges[0].lane == longStatic.lane {
		t.Fatalf("reverse long-span pulse lane %d should be non-zero and distinct from static lane %d", revEdges[0].lane, longStatic.lane)
	}

	// Render the multi-level long-span DAG in Light and Dark themes and verify
	// that changing node focus/hover highlights its connected edges.
	for _, dark := range []bool{false, true} {
		p := components.NewPalette(dark)
		panel := newFlowConsole(f, flowPlan)
		panel.open.Set(false)
		tt := ui.NewTester(func() {
			ui.Current().SetTheme(components.UITheme(p))
			a.renderFlowGraph(p, f, panel)
		}, 920, 340)
		tt.Frame()
		idle := tt.Image()
		panel.ensureHoveredNode().Set(firstTask + 2) // hover task "c"
		tt.Frame()
		focused := tt.Image()
		if bytes.Equal(idle.Pix, focused.Pix) {
			t.Fatalf("dark=%v: hovering a node did not repaint edge highlights", dark)
		}
		if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
			theme := "light"
			if dark {
				theme = "dark"
			}
			savePNG(t, filepath.Join(dir, "graph-long-span-"+theme+".png"), focused)
		}
	}
}

func TestFlowGraphStableHeightScrollPersistenceAndFit(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(a.Repos[0], "Multi-task workflow", [4]config.AgentRole{role, role, role, role})
	f.State = "confirm"
	for i := range 6 {
		f.Tasks = append(f.Tasks, config.FlowTask{
			ID:    fmt.Sprintf("t%d", i+1),
			Title: fmt.Sprintf("Task %d", i+1),
			Role:  role,
		})
	}
	a.showFlow(f)
	tt.Frame()

	approveY := func() float32 {
		t.Helper()
		var r ui.Rect
		frameUntil(t, tt, "approve button", func() bool {
			r, _ = tt.Find(a.t("flow.approve"))
			return r.H > 0
		})
		return r.Y
	}
	nodeRect := func(label string) ui.Rect {
		t.Helper()
		var r ui.Rect
		frameUntil(t, tt, label, func() bool {
			r, _ = tt.Find(label)
			return r.W > 0 && r.H > 0
		})
		return r
	}

	// 1. Zooming out must NOT collapse the graph viewport height and jump the footer below it.
	baseFooterY := approveY()
	for range 4 {
		if err := tt.Click(a.t("flow.zoomOut")); err != nil {
			t.Fatal(err)
		}
	}
	tt.Frame()
	if got := approveY(); math.Abs(float64(got-baseFooterY)) > 1 {
		t.Fatalf("zooming out shifted footer below graph: %v -> %v", baseFooterY, got)
	}

	// 2. Fit-to-view should compute a zoom < 100% for a 6-row tall graph and reset scroll.
	if err := tt.Click(a.t("flow.zoomReset")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(a.t("flow.zoomFit")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("100%") {
		t.Fatal("fit-to-view did not zoom out a 6-row tall graph")
	}

	// 3. Scroll/pan position must persist across flowRev updates and view switches.
	if err := tt.Click(a.t("flow.zoomReset")); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(a.t("flow.zoomIn")); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(a.t("flow.zoomIn")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	beforePan := nodeRect("t1 · Task 1")
	tt.Scroll(beforePan.Center(), 48, 80)
	tt.Frame()
	afterPan := nodeRect("t1 · Task 1")
	if afterPan.X >= beforePan.X && afterPan.Y >= beforePan.Y {
		t.Fatalf("expected scroll pan to move node: %v -> %v", beforePan, afterPan)
	}

	// Trigger a reactive flow revision rebuild.
	bumpSig(a.sig.flowRev)
	tt.Frame()
	afterRev := nodeRect("t1 · Task 1")
	if math.Abs(float64(afterRev.X-afterPan.X)) > 2 || math.Abs(float64(afterRev.Y-afterPan.Y)) > 2 {
		t.Fatalf("flowRev reset graph pan position: %v -> %v", afterPan, afterRev)
	}

	// Switch to Tasks view and back to Graph view.
	if err := tt.Click(a.t("flow.tasksView")); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(a.t("flow.graph")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	afterTab := nodeRect("t1 · Task 1")
	if math.Abs(float64(afterTab.X-afterPan.X)) > 2 || math.Abs(float64(afterTab.Y-afterPan.Y)) > 2 {
		t.Fatalf("switching tabs reset graph pan position: %v -> %v", afterPan, afterTab)
	}
}

func TestFlowGraphDragToPan(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(a.Repos[0], "Drag pan workflow", [4]config.AgentRole{role, role, role, role})
	f.State = "paused"
	for i := range 5 {
		f.Tasks = append(f.Tasks, config.FlowTask{
			ID:    fmt.Sprintf("t%d", i+1),
			Title: fmt.Sprintf("Task %d", i+1),
			Role:  role,
		})
	}
	a.showFlow(f)
	tt.Frame()
	if err := tt.Click(a.t("flow.zoomIn")); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(a.t("flow.zoomIn")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	var planRect, t1Rect ui.Rect
	frameUntil(t, tt, "nodes measured", func() bool {
		planRect, _ = tt.Find(a.t("flow.planNode"))
		t1Rect, _ = tt.Find("t1 · Task 1")
		return planRect.W > 0 && t1Rect.W > 0
	})
	// Drag on the blank gap between the Plan column and Task 1 column.
	start := ui.Point{X: planRect.X + planRect.W + 10, Y: t1Rect.Center().Y}
	end := ui.Point{X: start.X - 60, Y: start.Y - 40}
	tt.Drag(start, end)
	tt.Frame()
	after, _ := tt.Find("t1 · Task 1")
	if after.X >= t1Rect.X-10 && after.Y >= t1Rect.Y-10 {
		t.Fatalf("dragging blank canvas did not pan graph: before=%v after=%v", t1Rect, after)
	}
}

func TestFlowGraphLongTaskTooltipStaysBounded(t *testing.T) {
	var details strings.Builder
	for i := 1; i <= 24; i++ {
		fmt.Fprintf(&details, "%d) Synthetic requirement item %d with enough text to wrap across multiple lines in a narrow tooltip.\n", i, i)
	}
	details.WriteString("SYNTHETIC_TAIL_MARKER")
	longTitle := "Refine workflow roadmap — " + details.String()

	for _, tc := range []struct {
		name   string
		dark   bool
		locale string
	}{
		{"light-en", false, "en"},
		{"dark-zh", true, "zh-Hans"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newHeadlessApp(tc.dark, tc.locale)
			defer a.Close()
			role := config.AgentRole{Provider: "codex", Name: "Backend"}
			f := a.newFlow(a.Repos[0], "Synthetic workflow tooltip test", [4]config.AgentRole{role, role, role, role})
			f.State = "build"
			f.Tasks = []config.FlowTask{
				{ID: "task1", Title: longTitle, Role: role, Step: config.FlowStep{Running: true}},
				{ID: "task2", Title: "Check diagnostics", DependsOn: []string{"task1"}, Role: role},
			}
			a.showFlow(f)
			tt.Frame()

			var nodeRect ui.Rect
			frameUntil(t, tt, "task1 node measured", func() bool {
				nodeRect, _ = tt.Find("task1 · Refine workflow roadmap")
				return nodeRect.W > 0 && nodeRect.H > 0
			})

			tt.MoveTo(nodeRect.Center())
			tt.Advance(time.Second)
			tt.Frame()

			if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
				savePNG(t, filepath.Join(dir, "graph-long-tooltip-"+tc.name+".png"), tt.Image())
			}

			tip, ok := tt.AccessByRole(ui.RoleTooltip, "")
			if !ok {
				t.Fatalf("expected tooltip on hovered task node")
			}
			if tip.Bounds.H > 200 {
				t.Fatalf("tooltip height too tall: got %.1fpx (bounds=%+v), want <= 200px", tip.Bounds.H, tip.Bounds)
			}
			if tt.HasText("SYNTHETIC_TAIL_MARKER") {
				t.Fatalf("tooltip should truncate multi-paragraph details instead of showing full tail")
			}
			if !tt.HasText("…") {
				t.Fatalf("expected truncated tooltip to include ellipsis, texts=%v", tt.Texts())
			}
		})
	}
}

func TestTooltipClipsOverflowWhenHeightClamped(t *testing.T) {
	var tall strings.Builder
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&tall, "Synthetic overflow line %02d XXXXXXXXXXXXXXXX\n", i)
	}
	a := NewApp()
	a.DisableLiveTerminal()
	defer a.Close()

	tt := ui.NewTester(func() {
		c := ui.Current()
		a.applyWindowTheme(c, 1)
		pal := components.NewPalette(false)
		ui.Column().Style(
			style.Width(style.Fill), style.Height(style.Fill),
			style.Background(pal.BorderStrong), style.Padding(116, 20, 20, 20), style.Align(style.Center),
		).Children(func() {
			components.PrimaryButton(pal, "Hover target", nil).Tooltip(tall.String())
		})
	}, 360, 220)

	btnRect, ok := tt.Find("Hover target")
	if !ok {
		t.Fatal("Hover target button not found")
	}
	before := tt.Image()

	tt.MoveTo(btnRect.Center())
	tt.Advance(time.Second)
	tt.Frame()

	tip, ok := tt.AccessByRole(ui.RoleTooltip, "")
	if !ok {
		t.Fatal("expected tooltip to show on hover")
	}
	after := tt.Image()

	// Check the canvas band well below the button and tooltip shadow:
	// unclipped tooltip text paints white glyphs into this neutral band.
	bandTop := max(int(btnRect.Y+btnRect.H)+14, int(tip.Bounds.Y+tip.Bounds.H)+14)
	if bandTop >= after.Bounds().Max.Y-10 {
		t.Fatalf("unexpected layout: btn=%+v tip=%+v", btnRect, tip.Bounds)
	}
	changed := 0
	for y := bandTop; y < after.Bounds().Max.Y-4; y++ {
		for x := int(tip.Bounds.X); x < min(int(tip.Bounds.X+tip.Bounds.W), after.Bounds().Max.X); x++ {
			if before.RGBAAt(x, y) != after.RGBAAt(x, y) {
				changed++
			}
		}
	}
	if changed > 0 {
		t.Fatalf("tooltip overflow bled %d pixels below tooltip bounds %+v (y >= %d)", changed, tip.Bounds, bandTop)
	}
}

func TestTruncateTooltip(t *testing.T) {
	if got := truncateTooltip("  short tip  ", 200, 6); got != "short tip" {
		t.Fatalf("short text mutated: %q", got)
	}
	if got := truncateTooltip("a\r\nb\rc\nd\ne\nf\ng", 200, 3); got != "a\nb\nc…" {
		t.Fatalf("line limit mismatch: %q", got)
	}
	if got := truncateTooltip("alpha beta gamma", 10, 6); got != "alpha beta…" {
		t.Fatalf("rune limit mismatch: %q", got)
	}
	if got := truncateTooltip("hello… extra", 6, 6); got != "hello…" {
		t.Fatalf("double ellipsis produced: %q", got)
	}
}

func TestFlowGraphOverlapWarningsAndNavigation(t *testing.T) {
	const (
		longPath  = "apps/workspace/internal/very/deeply/nested/module/shared_controller.go"
		otherPath = "internal/api/routes.go"
		thirdPath = "internal/api/handler.go"
		extraPath = "zz/internal/api/schema.go"
	)

	for _, tc := range []struct {
		name   string
		dark   bool
		locale string
	}{
		{"light-en", false, "en"},
		{"dark-zh", true, "zh-Hans"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newHeadlessApp(tc.dark, tc.locale)
			defer a.Close()

			repo := a.Repos[0]
			repo.IsDemo = false
			a.Repos[0] = repo

			roleUI := config.AgentRole{Provider: "claude", Name: "Frontend"}
			roleAPI := config.AgentRole{Provider: "codex", Name: "Backend"}
			roleDocs := config.AgentRole{Provider: "codex", Name: "Docs"}

			f := a.newFlow(repo, "Parallel overlap check", [4]config.AgentRole{roleAPI, roleUI, roleAPI, roleUI})
			f.State = "build"
			f.Tasks = []config.FlowTask{
				{ID: "ui", Title: "Build form", Role: roleUI, Step: config.FlowStep{ThreadID: "wt-ui", Running: true}},
				{ID: "api", Title: "Build endpoint", Role: roleAPI, Step: config.FlowStep{ThreadID: "wt-api", Running: true}},
				{ID: "docs", Title: "Write docs", Role: roleDocs, Step: config.FlowStep{ThreadID: "wt-docs", Running: true}},
			}

			uiThread := &Thread{
				ID: "wt-ui", RepoID: repo.ID, WorktreePath: "/synthetic/wt-ui", Branch: "task/ui",
				Title: "ui · Build form", Provider: ProviderClaude, Status: StatusRunning,
				Files: []*DiffFile{
					newDiffFile("shared_controller.go", longPath, "M", "package mod\nvar x = 1\n", "package mod\nvar x = 2\n"),
					newDiffFile("routes.go", otherPath, "M", "package api\n", "package api\n// ui\n"),
				},
			}
			apiThread := &Thread{
				ID: "wt-api", RepoID: repo.ID, WorktreePath: "/synthetic/wt-api", Branch: "task/api",
				Title: "api · Build endpoint", Provider: ProviderCodex, Status: StatusRunning,
				Files: []*DiffFile{
					newDiffFile("shared_controller.go", longPath, "M", "package mod\nvar x = 1\n", "package mod\nvar x = 3\n"),
					newDiffFile("routes.go", otherPath, "M", "package api\n", "package api\n// api\n"),
				},
			}
			docsThread := &Thread{
				ID: "wt-docs", RepoID: repo.ID, WorktreePath: "/synthetic/wt-docs", Branch: "task/docs",
				Title: "docs · Write docs", Provider: ProviderCodex, Status: StatusRunning,
			}
			a.Threads = append(a.Threads, uiThread, apiThread, docsThread)

			a.showFlow(f)
			tt.Frame()

			shot := func(suffix string) {
				if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
					savePNG(t, filepath.Join(dir, "graph-overlap-"+tc.name+"-"+suffix+".png"), tt.Image())
				}
			}

			// 1. Without overlaps: no banner and no node overlap badges.
			if tt.HasText(a.t("flow.overlapBannerOne")) || tt.HasText(a.tf("flow.overlapBanner", map[string]any{"count": 4})) {
				t.Fatalf("unexpected overlap banner before any overlap exists: %v", tt.Texts())
			}
			uiBadgeOne := "ui · Build form · " + a.t("flow.overlapNodeOne")
			if _, ok := tt.Find(uiBadgeOne); ok {
				t.Fatal("unexpected node overlap badge before any overlap exists")
			}
			shot("none")

			// 2. Inject synthetic overlaps (4 files, including a long path) and notify overlapRev.
			a.overlaps.byRepo = map[string][]git.WorktreeOverlap{
				repo.ID: {
					{Left: "/synthetic/wt-api", Right: "/synthetic/wt-ui", Path: longPath, Lines: 7},
					{Left: "/synthetic/wt-api", Right: "/synthetic/wt-ui", Path: thirdPath, Lines: 2},
					{Left: "/synthetic/wt-api", Right: "/synthetic/wt-ui", Path: otherPath, Lines: 1},
					{Left: "/synthetic/wt-api", Right: "/synthetic/wt-ui", Path: extraPath, Lines: 0},
				},
			}
			bumpSig(a.sig.overlapRev)
			tt.Frame()
			shot("active")

			wantBanner := a.tf("flow.overlapBanner", map[string]any{"count": 4})
			if !tt.HasText(wantBanner) {
				t.Fatalf("missing overlap banner %q in %v", wantBanner, tt.Texts())
			}
			wantMore := a.tf("flow.overlapMore", map[string]any{"count": 1})
			if !tt.HasText(wantMore) {
				t.Fatalf("missing overflow counter %q for >3 overlapping files in %v", wantMore, tt.Texts())
			}

			// Verify banner headline & file chips do not overflow the banner/window bounds.
			bannerHeadline, ok := tt.Find(wantBanner)
			if !ok || bannerHeadline.W <= 0 {
				t.Fatalf("banner headline not measured: %+v", bannerHeadline)
			}
			winW := float32(tt.Image().Bounds().Dx())
			if bannerHeadline.X < 0 || bannerHeadline.X+bannerHeadline.W > winW {
				t.Fatalf("banner headline overflowed viewport: rect=%+v winW=%.0f", bannerHeadline, winW)
			}

			longChipLabel := a.tf("flow.overlapOpenFile", map[string]any{"file": longPath})
			longChip, ok := tt.Find(longChipLabel)
			if !ok || longChip.W <= 0 {
				t.Fatalf("long-path file chip not found (%q)", longChipLabel)
			}
			// Default UI scale (14/13) scales the 220 DIP MaxWidth to ~237px; verify
			// the long path is clamped well below its natural ~500px width and inside viewport.
			if longChip.W > 260 || longChip.X < 0 || longChip.X+longChip.W > winW {
				t.Fatalf("long-path file chip overflowed max width or viewport: chip=%+v winW=%.0f", longChip, winW)
			}

			// Verify overlapping parallel nodes render badges inside their card bounds,
			// while the non-overlapping sibling node ("docs") has no badge.
			uiBadgeLabel := "ui · Build form · " + a.tf("flow.overlapNode", map[string]any{"count": 4})
			apiBadgeLabel := "api · Build endpoint · " + a.tf("flow.overlapNode", map[string]any{"count": 4})
			docsBadgeLabel := "docs · Write docs · " + a.t("flow.overlapNodeOne")

			uiNode, ok := tt.Find("ui · Build form")
			if !ok {
				t.Fatal("ui node not found")
			}
			uiBadge, ok := tt.Find(uiBadgeLabel)
			if !ok || uiBadge.W <= 0 || uiBadge.H <= 0 {
				t.Fatalf("ui overlap badge not found (%q)", uiBadgeLabel)
			}
			if uiBadge.X < uiNode.X-0.5 || uiBadge.X+uiBadge.W > uiNode.X+uiNode.W+0.5 ||
				uiBadge.Y < uiNode.Y-0.5 || uiBadge.Y+uiBadge.H > uiNode.Y+uiNode.H+0.5 {
				t.Fatalf("ui overlap badge overflowed node card: badge=%+v node=%+v", uiBadge, uiNode)
			}
			if _, ok := tt.Find(apiBadgeLabel); !ok {
				t.Fatalf("api overlap badge not found (%q)", apiBadgeLabel)
			}
			if _, ok := tt.Find(docsBadgeLabel); ok {
				t.Fatal("non-overlapping sibling node should not show overlap badge")
			}

			// 3. Clicking a banner file chip locates the file in the worker's Changes tab.
			if err := tt.Click(longChipLabel); err != nil {
				t.Fatalf("click overlap file chip: %v", err)
			}
			tt.Frame()
			uiScope := "inspector-" + stepSlug(f, firstTask)
			apiScope := "inspector-" + stepSlug(f, firstTask+1)
			if got := a.flowDiffSelected(uiScope).Peek(); got != longPath {
				t.Fatalf("expected ui inspector to select %q, got %q", longPath, got)
			}
			if !tt.HasText("task/ui") {
				t.Fatalf("expected inspector to open ui worker, texts=%v", tt.Texts())
			}
			shot("located")

			// Clicking the same banner chip again cycles to the second overlapping worker ("api").
			if err := tt.Click(longChipLabel); err != nil {
				t.Fatalf("second click on overlap file chip: %v", err)
			}
			tt.Frame()
			if got := a.flowDiffSelected(apiScope).Peek(); got != longPath {
				t.Fatalf("expected second click to cycle to api inspector with %q, got %q", longPath, got)
			}
			if !tt.HasText("task/api") {
				t.Fatalf("expected inspector to switch to api worker, texts=%v", tt.Texts())
			}

			// 4. Clicking a node's overlap badge opens that worker's Changes tab without bubbling
			// to the outer card's Chat-tab inspect handler.
			if err := tt.Click(uiBadgeLabel); err != nil {
				t.Fatalf("click ui node overlap badge: %v", err)
			}
			tt.Frame()
			if got := a.flowDiffSelected(uiScope).Peek(); got != longPath {
				t.Fatalf("expected ui badge click to select first sorted overlapping file %q, got %q", longPath, got)
			}
			if !tt.HasText("task/ui") || !tt.HasText(otherPath) {
				t.Fatalf("expected ui worker Changes tab to stay open after badge click, texts=%v", tt.Texts())
			}

			// 5. Clearing overlaps removes both banner and node badges reactively.
			delete(a.overlaps.byRepo, repo.ID)
			bumpSig(a.sig.overlapRev)
			tt.Frame()
			if tt.HasText(wantBanner) {
				t.Fatal("overlap banner persisted after overlaps were cleared")
			}
			if _, ok := tt.Find(uiBadgeLabel); ok {
				t.Fatal("node overlap badge persisted after overlaps were cleared")
			}
		})
	}
}

func TestFlowGraphOverlapSplitPaneUniqueKeysAndInlineLocate(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()

	repo := a.Repos[0]
	repo.IsDemo = false
	a.Repos[0] = repo

	lead := &Thread{ID: "lead-chat", RepoID: repo.ID, WorktreePath: "/synthetic/lead", Branch: "main", Title: "Coordinator", Provider: ProviderClaude}
	uiTh := &Thread{
		ID: "split-wt-ui", RepoID: repo.ID, WorktreePath: "/synthetic/split-ui", Branch: "task/split-ui",
		Title: "ui · Form", Provider: ProviderClaude, Status: StatusRunning,
		Files: []*DiffFile{newDiffFile("shared.go", "internal/shared.go", "M", "package p\n", "package p\n// ui\n")},
	}
	apiTh := &Thread{
		ID: "split-wt-api", RepoID: repo.ID, WorktreePath: "/synthetic/split-api", Branch: "task/split-api",
		Title: "api · Route", Provider: ProviderCodex, Status: StatusRunning,
		Files: []*DiffFile{newDiffFile("shared.go", "internal/shared.go", "M", "package p\n", "package p\n// api\n")},
	}
	a.Threads = append(a.Threads, lead, uiTh, apiTh)

	role := config.AgentRole{Provider: "codex", Name: "Worker"}
	f := a.newFlow(repo, "Split pane overlap workflow", [4]config.AgentRole{role, role, role, role})
	f.State = "build"
	f.Steps[flowPlan].ThreadID = lead.ID
	f.Tasks = []config.FlowTask{
		{ID: "ui", Title: "Form", Role: role, Step: config.FlowStep{ThreadID: uiTh.ID, Running: true}},
		{ID: "api", Title: "Route", Role: role, Step: config.FlowStep{ThreadID: apiTh.ID, Running: true}},
	}
	a.overlaps.byRepo = map[string][]git.WorktreeOverlap{
		repo.ID: {{Left: "/synthetic/split-ui", Right: "/synthetic/split-api", Path: "internal/shared.go", Lines: 3}},
	}

	// Render the same coordinator thread (hosting the inline flow DAG) in two split panes simultaneously
	// at a narrow viewport width to verify unique keys and non-overflowing badges/banner.
	a.ActiveThreadID = lead.ID
	a.resetChatPanes()
	a.splitPane(a.Panes[0], &ChatPane{ID: "pane-right", Tabs: []*ChatTab{{ID: "tab-right", ThreadID: lead.ID}}}, SplitRight)
	a.flow.page = ""
	a.Sync()
	tt.Resize(900, 620)
	tt.Frame()

	wantBanner := a.t("flow.overlapBannerOne")
	if !tt.HasText(wantBanner) {
		t.Fatalf("expected inline overlap banner in split panes, texts=%v", tt.Texts())
	}
	winW := float32(tt.Image().Bounds().Dx())
	if banner, ok := tt.Find(wantBanner); !ok || banner.X < 0 || banner.X+banner.W > winW {
		t.Fatalf("inline overlap banner overflowed narrow split pane: banner=%+v winW=%.0f", banner, winW)
	}
	uiNode, ok := tt.Find("ui · Form")
	if !ok {
		t.Fatal("inline ui node not found in narrow split pane")
	}
	uiBadgeLabel := "ui · Form · " + a.t("flow.overlapNodeOne")
	uiBadge, ok := tt.Find(uiBadgeLabel)
	if !ok || uiBadge.X < uiNode.X-0.5 || uiBadge.X+uiBadge.W > uiNode.X+uiNode.W+0.5 {
		t.Fatalf("inline overlap badge overflowed node in narrow split pane: badge=%+v node=%+v", uiBadge, uiNode)
	}

	// Clicking an overlapping file chip in an inline split-pane card navigates to Flow Detail
	// directly on the worker's Changes tab with that file selected.
	chipLabel := a.tf("flow.overlapOpenFile", map[string]any{"file": "internal/shared.go"})
	if err := tt.Click(chipLabel); err != nil {
		t.Fatalf("click inline overlap file chip: %v", err)
	}
	tt.Frame()
	if a.flow.page != "detail" || a.flow.selected != f {
		t.Fatalf("expected navigation to flow detail, got page=%q selected=%v", a.flow.page, a.flow.selected)
	}
	scope := "inspector-" + stepSlug(f, firstTask)
	if got := a.flowDiffSelected(scope).Peek(); got != "internal/shared.go" {
		t.Fatalf("expected inline locate to select internal/shared.go, got %q", got)
	}
	if !tt.HasText("task/split-ui") || !tt.HasText("internal/shared.go") {
		t.Fatalf("expected worker Changes tab in flow detail, texts=%v", tt.Texts())
	}
}
