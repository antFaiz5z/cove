package coveui

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"cove/internal/components"
	"cove/internal/config"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var flowDot = mustSVG(`<svg viewBox="0 0 24 24" fill="currentColor"><circle cx="12" cy="12" r="5"/></svg>`)
var graphIcon = mustSVG(`<svg viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8" fill="none" stroke-linejoin="round"><rect x="2" y="9" width="6" height="6" rx="1"/><rect x="16" y="2" width="6" height="6" rx="1"/><rect x="16" y="16" width="6" height="6" rx="1"/><path d="M8 12h4V5h4M12 12v7h4"/></svg>`)
var pauseIcon = mustSVG(`<svg viewBox="0 0 24 24" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M8 5v14M16 5v14"/></svg>`)
var fitIcon = mustSVG(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M8 3H5a2 2 0 0 0-2 2v3M21 8V5a2 2 0 0 0-2-2h-3M3 16v3a2 2 0 0 0 2 2h3M16 21h3a2 2 0 0 0 2-2v-3"/></svg>`)

// The summary counts assignments, not attempts. Test and fix turns share the
// review and owner nodes, while their individual sessions remain accessible.
func nodeState(f *config.Flow, i int) string {
	if f.State == "failed" || f.State == "paused" || f.State == "quota" {
		switch f.Phase {
		case "plan", "split", "assist":
			if i == flowPlan {
				return f.State
			}
		case "test", "review", "verify":
			if i == flowReview || (i == flowTest && f.Phase == "test") {
				return f.State
			}
		case "fix":
			if i == flowReview || i == flowFix || i == ownerIndex(f, f.RepairOwner) {
				return f.State
			}
		}
	}
	if i == flowPlan && stepAt(f, i).Running {
		return f.Phase
	}
	if i == flowPlan && (f.State == "confirm" || f.Steps[flowPlan].Done || f.BaseSHA != "" || f.Phase == "build" || f.Phase == "review") {
		return "done"
	}
	if i == flowReview || i == ownerIndex(f, f.RepairOwner) {
		if f.State == "paused" && f.PausedFinding {
			return "paused"
		}
	}
	if i == flowReview {
		switch f.State {
		case "revise", "ciFail":
			return "revise"
		case "test", "verify", "checking", "fix", "checkpoint", "conflict":
			return f.State
		case "accept", "merge", "merged", "done", "ciPass", "ciNone", "ciWait":
			return "done"
		}
	}
	if i == ownerIndex(f, f.RepairOwner) && !stepAt(f, i).Skipped {
		switch f.State {
		case "revise", "ciFail":
			return "revise"
		case "fix", "checkpoint":
			return "fix"
		}
	}
	if f.State == "cancelled" && !workerFinished(stepAt(f, i)) {
		return "cancelled"
	}

	if stepAt(f, i).Running && i == flowReview {
		return "review"
	}
	state := flowStepState(f, i)
	if state == "queued" {
		return "queuedTask"
	}
	return state
}

// liveNodeState enriches nodeState with live thread approval/input gates so a
// blocked worker highlights immediately in the DAG and member inspector.
func (a *App) liveNodeState(f *config.Flow, i int) string {
	step := stepAt(f, i)
	if step.Running {
		if th := a.threadByID(step.ThreadID); th != nil {
			if action := th.actionState(); action != "" {
				return action
			}
		}
	}
	return nodeState(f, i)
}

func nodeProgress(f *config.Flow) string {
	total, done := 0, 0
	for _, i := range append(append([]int{flowPlan}, workerIndexes(f)...), flowReview) {
		state := nodeState(f, i)
		if state == "skipped" {
			continue
		}
		total++
		if state == "done" {
			done++
		}
	}
	return fmt.Sprintf("%d / %d", done, total)
}

type flowPoint struct {
	index int
	x, y  float32
}

type flowWire struct {
	from, to flowPoint
	// lane routes long-span edges through dedicated margin corridors so static
	// wires and animated pulses share the exact same path: 0 = direct cubic,
	// >0 = top margin lane (1..N), <0 = bottom margin lane (-1..-N).
	lane int
}

type flowGraphLayout struct {
	width, height float32
	nodeW, gap    float32
	points        []flowPoint
	edges         []flowWire
}

func flowWires(f *config.Flow, points []flowPoint) []flowWire {
	positions := map[int]flowPoint{}
	terminal := map[int]bool{}
	for _, pt := range points {
		positions[pt.index] = pt
		terminal[pt.index] = true
	}
	var edges []flowWire
	for _, to := range points {
		if to.index == flowPlan || to.index == flowReview {
			continue
		}
		if to.index < firstTask || len(f.Tasks[to.index-firstTask].DependsOn) == 0 {
			edges = append(edges, flowWire{from: positions[flowPlan], to: to})
			continue
		}
		linked := false
		for _, dep := range f.Tasks[to.index-firstTask].DependsOn {
			j := ownerIndex(f, dep)
			if from, ok := positions[j]; ok {
				edges = append(edges, flowWire{from: from, to: to})
				terminal[j] = false
				linked = true
			}
		}
		// Never leave a task with a dangling DependsOn completely disconnected.
		if !linked {
			edges = append(edges, flowWire{from: positions[flowPlan], to: to})
		}
	}
	for _, pt := range points {
		if pt.index != flowReview && pt.index != flowPlan && terminal[pt.index] {
			edges = append(edges, flowWire{from: pt, to: positions[flowReview]})
		}
	}
	return edges
}

const (
	nodeHeight    float32 = 98
	nodeRowGap    float32 = 26
	baseMarginPad float32 = 20
	laneStep      float32 = 8
)

// computeFlowGraphLayout computes node positions, edge list, and symmetric top/
// bottom margin lanes for long-span edges so both static edges and moving pulse
// overlays share one exact geometry without colliding with card borders.
func computeFlowGraphLayout(f *config.Flow, levels [][]int, width float32) flowGraphLayout {
	rows := 1
	for _, level := range levels {
		rows = max(rows, len(level))
	}
	gap := min(float32(58), width*.065)
	w := (width - 32 - gap*float32(len(levels)-1)) / float32(len(levels))
	coreH := float32(rows)*nodeHeight + float32(rows-1)*nodeRowGap

	// First pass with base padding to discover long-span edges and assign lanes.
	prelim := placeFlowPoints(levels, w, gap, coreH+2*baseMarginPad)
	edges := flowWires(f, prelim)
	midY := (coreH + 2*baseMarginPad) / 2
	topLanes, botLanes := 0, 0
	for i := range edges {
		if edges[i].to.x-(edges[i].from.x+w) > gap+2 {
			edgeMid := (edges[i].from.y + edges[i].to.y + nodeHeight) / 2
			if edgeMid <= midY {
				topLanes++
				edges[i].lane = topLanes
			} else {
				botLanes++
				edges[i].lane = -botLanes
			}
		}
	}

	// Reserve one extra lane when an active reverse repair wire spans levels.
	maxLanes := max(topLanes, botLanes)
	if f != nil && (f.State == "revise" || f.State == "ciFail" || f.State == "fix") {
		if owner := ownerIndex(f, f.RepairOwner); owner >= 0 && !stepAt(f, owner).Skipped {
			if link, ok := reverseRepairLink(prelim, owner, edges); ok && link.lane != 0 {
				if link.lane > 0 {
					maxLanes = max(maxLanes, link.lane)
				} else {
					maxLanes = max(maxLanes, -link.lane)
				}
			}
		}
	}

	// Keep compact height when no margin lanes are needed; expand symmetrically
	// so ui.Column(JustifyCenter) stays aligned with computed flowPoints.
	pad := baseMarginPad
	if maxLanes > 0 {
		pad = max(baseMarginPad, 14+float32(maxLanes)*laneStep)
	}
	height := coreH + 2*pad
	points := prelim
	if pad != baseMarginPad {
		points = placeFlowPoints(levels, w, gap, height)
		byIdx := make(map[int]flowPoint, len(points))
		for _, pt := range points {
			byIdx[pt.index] = pt
		}
		for i := range edges {
			edges[i].from = byIdx[edges[i].from.index]
			edges[i].to = byIdx[edges[i].to.index]
		}
	}
	return flowGraphLayout{
		width:  width,
		height: height,
		nodeW:  w,
		gap:    gap,
		points: points,
		edges:  edges,
	}
}

func placeFlowPoints(levels [][]int, w, gap, height float32) []flowPoint {
	var points []flowPoint
	for n, level := range levels {
		for row, idx := range level {
			y := height/2 + (float32(row)-float32(len(level)-1)/2)*(nodeHeight+nodeRowGap) - nodeHeight/2
			points = append(points, flowPoint{index: idx, x: 16 + float32(n)*(w+gap), y: y})
		}
	}
	return points
}

func hasIntermediateColumn(points []flowPoint, fromX, toX float32) bool {
	for _, pt := range points {
		if pt.x > fromX+1 && pt.x < toX-1 {
			return true
		}
	}
	return false
}

func reverseRepairLink(points []flowPoint, owner int, edges []flowWire) (flowWire, bool) {
	var link flowWire
	hasFrom, hasTo := false, false
	for _, pt := range points {
		switch pt.index {
		case owner:
			link.from, hasFrom = pt, true
		case flowReview:
			link.to, hasTo = pt, true
		}
	}
	if !hasFrom || !hasTo {
		return flowWire{}, false
	}
	if hasIntermediateColumn(points, link.from.x, link.to.x) {
		maxTop, maxBot := 0, 0
		for _, e := range edges {
			if e.lane > maxTop {
				maxTop = e.lane
			} else if -e.lane > maxBot {
				maxBot = -e.lane
			}
		}
		if maxBot <= maxTop {
			link.lane = -(maxBot + 1)
		} else {
			link.lane = maxTop + 1
		}
	}
	return link, true
}

func (edge flowWire) path(r ui.Rect, w, gap float32) *ui.Path {
	x, y := r.X+edge.from.x+w, r.Y+edge.from.y+nodeHeight/2
	x2, y2 := r.X+edge.to.x, r.Y+edge.to.y+nodeHeight/2
	line := new(ui.Path).MoveTo(x, y)
	if edge.lane > 0 {
		my := r.Y + laneStep + float32(edge.lane-1)*laneStep
		return line.CubeTo(x+gap/2, y, x+gap/2, my, x+gap, my).
			LineTo(x2-gap, my).CubeTo(x2-gap/2, my, x2-gap/2, y2, x2, y2)
	}
	if edge.lane < 0 {
		my := r.Y + r.H - laneStep - float32(-edge.lane-1)*laneStep
		return line.CubeTo(x+gap/2, y, x+gap/2, my, x+gap, my).
			LineTo(x2-gap, my).CubeTo(x2-gap/2, my, x2-gap/2, y2, x2, y2)
	}
	if x2-x > gap+2 {
		my := r.Y + laneStep
		return line.CubeTo(x+gap/2, y, x+gap/2, my, x+gap, my).
			LineTo(x2-gap, my).CubeTo(x2-gap/2, my, x2-gap/2, y2, x2, y2)
	}
	return line.CubeTo(x+gap*.64, y, x2-gap*.64, y2, x2, y2)
}

func drawArrowHead(pen *ui.Painter, x, y, dir, scale float32, ink s.Color) {
	tipX := x
	baseX := x - dir*6*scale
	halfH := 3.2 * scale
	tri := new(ui.Path).MoveTo(tipX, y).LineTo(baseX, y-halfH).LineTo(baseX, y+halfH).Close()
	pen.FillPath(tri, ink)
}

func (a *App) flowPulses(f *config.Flow, points []flowPoint, edges []flowWire) (active []flowWire, reverse bool) {
	switch a.flowStatus(f) {
	case "revise", "ciFail", "fix":
		// A finding can target an intermediate worker with no direct review edge.
		// A temporary return path keeps it separate from the dependency graph.
		owner := ownerIndex(f, f.RepairOwner)
		if owner < 0 || stepAt(f, owner).Skipped {
			return nil, false
		}
		if link, ok := reverseRepairLink(points, owner, edges); ok {
			return []flowWire{link}, true
		}
	case "build", "test", "checking", "review":
		testing := f.Steps[flowTest].Running || f.State == "checking"
		for _, edge := range edges {
			if stepAt(f, edge.from.index).Skipped || stepAt(f, edge.to.index).Skipped {
				continue
			}
			if stepAt(f, edge.to.index).Running || (edge.to.index == flowReview && testing) {
				active = append(active, edge)
			}
		}
	}
	return active, false
}

func (edge flowWire) drawPulse(pen *ui.Painter, r ui.Rect, w, gap float32, ink s.Color, phase float32, reverse bool) {
	line := edge.path(r, w, gap)
	pen.StrokePath(line, 1.8, ink.Alpha(.55))
	x, y := r.X+edge.to.x, r.Y+edge.to.y+nodeHeight/2
	dir := float32(1)
	if reverse {
		x, y = r.X+edge.from.x+w, r.Y+edge.from.y+nodeHeight/2
		dir = -1
	}
	arrowScale := float32(1.05)
	if phase > 0 {
		// Trim by arc length so the highlight follows bends without cutting corners.
		head := phase * 1.35
		tail := head - .26
		if reverse {
			tail, head = 1-head, 1-tail
		}
		pen.StrokePath(line.Trim(tail, head), 3.4, ink)
		if phase > .7 {
			arrowScale += 0.25 * float32(math.Sin(math.Pi*float64(phase-.7)/.3))
		}
	}
	drawArrowHead(pen, x, y, dir, arrowScale, ink)
}

const (
	minGraphZoom = 0.5
	maxGraphZoom = 2
)

func (c *flowConsole) setGraphZoom(zoom float32) {
	c.zoom.Set(max(minGraphZoom, min(maxGraphZoom, zoom)))
}

func (a *App) renderGraphZoom(p components.Palette, c *flowConsole) {
	ui.Row().Key(c.scope+"-zoom").Style(s.Align(s.Center), s.NoShrink(true)).Children(func() {
		out, reset, in, fit := a.t("flow.zoomOut"), a.t("flow.zoomReset"), a.t("flow.zoomIn"), a.t("flow.zoomFit")
		components.IconButton(p, out, icons.minus, false).Key(c.scope + "-zoom-out").Tooltip(out).
			Disabled(func() bool { return c.zoom.Get() <= minGraphZoom }).
			OnClick(func() { c.setGraphZoom(c.zoom.Peek() - .1) })
		pct := components.GhostButton(p, "", nil, p.TextSecondary, false).Key(c.scope+"-zoom-reset").Label(reset).Tooltip(reset).
			Style(s.Width(48), s.Padding(5, 0), s.Justify(s.Center)).
			OnClick(func() { c.setGraphZoom(1) })
		pct.Children(func() {
			ui.Text(func() string { return fmt.Sprintf("%.0f%%", c.zoom.Get()*100) }).Style(s.FontSize(12), s.FontFeatures(components.TabularNums))
		})
		components.IconButton(p, in, icons.plus, false).Key(c.scope + "-zoom-in").Tooltip(in).
			Disabled(func() bool { return c.zoom.Get() >= maxGraphZoom }).
			OnClick(func() { c.setGraphZoom(c.zoom.Peek() + .1) })
		components.IconButton(p, fit, fitIcon, false).Key(c.scope + "-zoom-fit").Tooltip(fit).
			OnClick(func() {
				if c.fitGraph != nil {
					c.fitGraph()
				}
			})
	})
}

func focusedGraphNode(f *config.Flow, panel *flowConsole) int {
	if h := panel.ensureHoveredNode().Peek(); h >= 0 {
		return h
	}
	if panel.inline || !panel.open.Peek() {
		return -1
	}
	m := panel.member.Peek()
	switch m {
	case flowTest:
		return flowReview
	case flowFix:
		if owner := ownerIndex(f, f.RepairOwner); owner >= 0 {
			return owner
		}
		return flowReview
	default:
		return m
	}
}

func flowGraphScope(f *config.Flow, panel *flowConsole) string {
	if panel != nil && panel.scope != "" {
		return panel.scope
	}
	if f != nil && f.ID != "" {
		return "flow-" + f.ID
	}
	return "flow"
}

func isParallelWorkerNode(i int) bool {
	return i == flowFront || i == flowBack || i >= firstTask
}

type flowNodeOverlap struct {
	files   []string
	warning string
}

type flowFileOverlap struct {
	path         string
	workers      []int
	lines        int
	primaryIndex int
	warning      string
}

type flowGraphOverlaps struct {
	byNode map[int]flowNodeOverlap
	files  []flowFileOverlap
}

func threadHasDiffPath(th *Thread, path string) bool {
	if th == nil || path == "" {
		return false
	}
	for _, f := range th.Files {
		if f.Path == path {
			return true
		}
	}
	for j := len(th.Messages) - 1; j >= 0; j-- {
		if diff := th.Messages[j].InlineDiff; diff != nil && len(diff.Files) > 0 {
			for _, f := range diff.Files {
				if f.Path == path {
					return true
				}
			}
			break
		}
	}
	return false
}

// flowNodeOverlapFor reads overlap matches for one flow worker directly from
// the cached overlap.go state without triggering any git scan.
func (a *App) flowNodeOverlapFor(f *config.Flow, i int) flowNodeOverlap {
	if f == nil || f.Archived || !isParallelWorkerNode(i) {
		return flowNodeOverlap{}
	}
	step := stepAt(f, i)
	if step.Skipped {
		return flowNodeOverlap{}
	}
	th := a.threadByID(step.ThreadID)
	if th == nil {
		return flowNodeOverlap{}
	}
	warning := a.overlapWarning(th, "")
	if warning == "" {
		return flowNodeOverlap{}
	}
	dir := filepath.Clean(expandHome(th.WorktreePath))
	var files []string
	seen := make(map[string]bool)
	for _, m := range a.overlaps.byRepo[th.RepoID] {
		other := m.Left
		if dir == m.Left {
			other = m.Right
		} else if dir != m.Right {
			continue
		}
		if a.overlapTask(th.RepoID, other) == "" || seen[m.Path] {
			continue
		}
		seen[m.Path] = true
		files = append(files, m.Path)
	}
	return flowNodeOverlap{files: files, warning: warning}
}

func (a *App) collectFlowOverlaps(f *config.Flow) flowGraphOverlaps {
	if f == nil || f.Archived {
		return flowGraphOverlaps{}
	}
	var out flowGraphOverlaps
	fileMap := make(map[string]*flowFileOverlap)
	for _, i := range workerIndexes(f) {
		step := stepAt(f, i)
		if step.Skipped {
			continue
		}
		th := a.threadByID(step.ThreadID)
		if th == nil {
			continue
		}
		warning := a.overlapWarning(th, "")
		if warning == "" {
			continue
		}
		dir := filepath.Clean(expandHome(th.WorktreePath))
		var nodeFiles []string
		seenNodeFile := make(map[string]bool)
		for _, m := range a.overlaps.byRepo[th.RepoID] {
			other := m.Left
			if dir == m.Left {
				other = m.Right
			} else if dir != m.Right {
				continue
			}
			if a.overlapTask(th.RepoID, other) == "" {
				continue
			}
			if !seenNodeFile[m.Path] {
				seenNodeFile[m.Path] = true
				nodeFiles = append(nodeFiles, m.Path)
			}
			entry := fileMap[m.Path]
			if entry == nil {
				entry = &flowFileOverlap{
					path:         m.Path,
					primaryIndex: i,
					warning:      a.overlapWarning(th, m.Path),
				}
				fileMap[m.Path] = entry
			}
			if !slices.Contains(entry.workers, i) {
				entry.workers = append(entry.workers, i)
			}
			if m.Lines > entry.lines {
				entry.lines = m.Lines
			}
			// Prefer a worker whose loaded diff list already contains the file so
			// clicking a banner chip immediately expands the diff view when available.
			if primaryTh := a.threadByID(stepAt(f, entry.primaryIndex).ThreadID); !threadHasDiffPath(primaryTh, m.Path) && threadHasDiffPath(th, m.Path) {
				entry.primaryIndex = i
				entry.warning = a.overlapWarning(th, m.Path)
			}
		}
		if len(nodeFiles) > 0 {
			if out.byNode == nil {
				out.byNode = make(map[int]flowNodeOverlap)
			}
			out.byNode[i] = flowNodeOverlap{files: nodeFiles, warning: warning}
		}
	}
	if len(fileMap) == 0 {
		return out
	}
	out.files = make([]flowFileOverlap, 0, len(fileMap))
	for _, entry := range fileMap {
		out.files = append(out.files, *entry)
	}
	slices.SortFunc(out.files, func(a, b flowFileOverlap) int {
		return strings.Compare(a.path, b.path)
	})
	return out
}

func (a *App) locateFlowOverlap(f *config.Flow, panel *flowConsole, member int, path string) {
	if f == nil || panel == nil {
		return
	}
	target := panel.run
	if target == nil {
		target = f
	}
	if path != "" {
		a.flowDiffSelected("inspector-" + stepSlug(target, member)).Set(path)
	}
	if panel.inline {
		a.showFlowMemberFile(target, member, path)
		return
	}
	panel.member.Set(member)
	panel.open.Set(true)
	panel.tab.Set(1)
}

func (a *App) renderFlowOverlapBanner(p components.Palette, f *config.Flow, panel *flowConsole, scope string) {
	ui.Dynamic(func() {
		// Standalone graph tests may invoke renderFlowGraph without mounting a.View
		// (which initializes a.sig), so guard overlapRev before subscribing.
		if a.sig.overlapRev != nil {
			a.sig.overlapRev.Get()
		}
		ov := a.collectFlowOverlaps(f)
		if len(ov.files) == 0 {
			return
		}
		headline := a.t("flow.overlapBannerOne")
		if len(ov.files) > 1 {
			headline = a.tf("flow.overlapBanner", map[string]any{"count": len(ov.files)})
		}
		ui.Row().Key(scope+"-overlap-banner-"+f.ID).Style(
			s.Width(s.Fill), s.Padding(8, 12), s.Gap(8), s.Align(s.Center), s.Wrap(true),
			s.Background(p.WarningBg), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.BorderSubtle),
			s.Overflow(s.Clip),
		).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6), s.MinWidth(0), s.Shrink(1)).Children(func() {
				ui.Icon(icons.alertCircle).Style(s.FontSize(13), s.TextColor(p.Warning), s.NoShrink(true))
				ui.Text(headline).Tooltip(headline).Style(
					s.FontSize(12), s.FontWeight(components.WeightMedium), s.TextColor(p.Warning),
					s.SingleLine(true), s.MinWidth(0),
				)
			})
			const maxChips = 3
			shown := ov.files
			extra := 0
			if len(shown) > maxChips {
				extra = len(shown) - maxChips
				shown = shown[:maxChips]
			}
			for _, item := range shown {
				file := item
				tip := file.warning
				if tip == "" {
					tip = file.path
				}
				chipLabel := a.tf("flow.overlapOpenFile", map[string]any{"file": file.path})
				btn := ui.ButtonBase().Key(scope+"-overlap-file-"+f.ID+"-"+file.path).
					Label(chipLabel).Tooltip(truncateTooltip(tip, 280, 6)).
					Style(
						s.Padding(2, 8), s.Radius(components.RadiusPill), s.Gap(4), s.Align(s.Center),
						s.MaxWidth(220), s.MinWidth(0), s.Shrink(1), s.Overflow(s.Clip),
						s.Background(p.Surface), s.BorderWidth(1), s.BorderColor(p.Warning.Alpha(0.35)),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(p.SurfaceMuted), s.BorderColor(p.Warning)),
						components.PressScale(0.97), components.HoverTransition,
					).OnClick(func() {
					target := file.primaryIndex
					if !panel.inline && panel.open.Peek() && panel.tab.Peek() == 1 && len(file.workers) > 1 {
						cur := panel.member.Peek()
						if pos := slices.Index(file.workers, cur); pos >= 0 {
							if a.flowDiffSelected("inspector-"+stepSlug(f, cur)).Peek() == file.path {
								target = file.workers[(pos+1)%len(file.workers)]
							}
						}
					}
					a.locateFlowOverlap(f, panel, target, file.path)
				})
				btn.Children(func() {
					ui.Text(file.path).Style(
						s.Font(p.EffectiveMonoFont()), s.FontSize(11), s.TextColor(p.Text),
						s.SingleLine(true), s.MinWidth(0), s.Shrink(1),
					)
					if file.lines > 0 {
						ui.Textf("·%d", file.lines).Style(
							s.Font(p.EffectiveMonoFont()), s.FontSize(11), s.FontFeatures(components.TabularNums),
							s.TextColor(p.Warning), s.NoShrink(true),
						)
					}
				})
			}
			if extra > 0 {
				moreTip := make([]string, 0, extra)
				for _, hidden := range ov.files[maxChips:] {
					moreTip = append(moreTip, hidden.path)
				}
				moreLabel := a.tf("flow.overlapMore", map[string]any{"count": extra})
				ui.Text(moreLabel).Tooltip(truncateTooltip(strings.Join(moreTip, "\n"), 280, 6)).Style(
					s.FontSize(11), s.FontWeight(components.WeightMedium), s.TextColor(p.Warning),
					s.SingleLine(true), s.NoShrink(true),
				)
			}
		})
	})
}

func (a *App) renderFlowGraph(p components.Palette, f *config.Flow, panel *flowConsole) {
	scope := flowGraphScope(f, panel)
	levels := flowLevels(f)
	minimum := float32(160)
	if len(levels) == 3 {
		minimum = 148
	}
	minWidth := float32(len(levels))*minimum + float32(len(levels)-1)*28 + 32
	baseLayout := computeFlowGraphLayout(f, levels, minWidth)
	height := baseLayout.height
	maxH := float32(360)
	if panel.inline {
		maxH = 280
	}
	viewHeight := min(height, maxH)
	scroll := panel.ensureGraphScroll()
	panning := ui.NewSignal(false)
	var panStartWin, panStartScroll ui.Point

	scaledHeight := func() float32 { return height * panel.zoom.Get() }
	ui.Column().Key(scope + "-graph-wrap").Style(s.Width(s.Fill)).Children(func() {
		a.renderFlowOverlapBanner(p, f, panel, scope)
		frame := ui.Row().Key(scope + "-graph-scroll").TrackScroll(scroll)
		size := frame.Size()
		// Remember the last measured viewport width across Dynamic rebuilds so frame 1
		// lays out at the real width and TrackScroll does not clamp horizontal scroll to 0.
		viewWidth := func() float32 {
			if w := size.Get().Width; w > 0 {
				panel.graphViewWidth = w
				return w
			}
			return panel.graphViewWidth
		}
		width := func() float32 { return max(viewWidth(), minWidth) }
		scaledWidth := func() float32 { return width() * panel.zoom.Get() }
		insetX := func() float32 { return max(0, (viewWidth()-scaledWidth())/2) }
		insetY := func() float32 {
			vh := size.Get().Height
			if vh <= 0 {
				vh = viewHeight
			}
			return max(0, (vh-scaledHeight())/2)
		}
		canPan := func() bool {
			vw := viewWidth()
			vh := size.Get().Height
			if vh <= 0 {
				vh = viewHeight
			}
			return scaledWidth() > vw+1 || scaledHeight() > vh+1
		}

		// Keep the graph viewport height stable across zoom changes so content below
		// the card never shifts while zooming out.
		frame.Style(
			s.Width(s.Fill), s.Height(viewHeight), s.Overflow(s.ScrollBoth), s.Background(p.Background),
			s.Cursor(func() s.CursorShape {
				if panning.Get() {
					return s.CursorGrabbing
				}
				if canPan() {
					return s.CursorGrab
				}
				return s.CursorDefault
			}),
		)

		zoomAt := func(x, y, factor float32) {
			// Keep the graph point under the pointer stationary, accounting for
			// the centered canvas when zooming from smaller than the viewport.
			left, top := scroll.X()+x-insetX(), scroll.Y()+y-insetY()
			old := panel.zoom.Peek()
			panel.setGraphZoom(old * factor)
			ratio := panel.zoom.Peek() / old
			scroll.ScrollTo(left*ratio-x+insetX(), top*ratio-y+insetY())
		}

		panel.fitGraph = func() {
			sz := size.Peek()
			viewW, viewH := sz.Width, sz.Height
			if viewW <= 0 {
				viewW = minWidth
			}
			if viewH <= 0 {
				viewH = viewHeight
			}
			w := max(viewW, minWidth)
			fitZoom := min(float32(1), min(viewW/w, viewH/height))
			panel.setGraphZoom(fitZoom)
			scroll.ScrollTo(0, 0)
		}

		frame.OnPinch(func(ev ui.Pinch) {
			zoomAt(ev.X, ev.Y, ev.Scale)
		}).OnScroll(func(ev ui.ScrollEvent) bool {
			if ev.Mods&(ui.Cmd|ui.Ctrl) == 0 || ev.DY == 0 {
				return false
			}
			if !ev.Momentum {
				zoomAt(ev.X, ev.Y, wheelZoomFactor(ev.DY, .004))
			}
			return true
		}).OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button == 0 || ev.Button == 2 {
					sz := size.Peek()
					curW := max(sz.Width, minWidth) * panel.zoom.Peek()
					curH := height * panel.zoom.Peek()
					if curW > sz.Width+1 || curH > sz.Height+1 {
						panning.Set(true)
						panStartWin = ev.Window
						panStartScroll = ui.Point{X: scroll.X(), Y: scroll.Y()}
					}
				}
			case ui.PointerMove:
				if panning.Peek() {
					scroll.ScrollTo(
						max(0, panStartScroll.X-(ev.Window.X-panStartWin.X)),
						max(0, panStartScroll.Y-(ev.Window.Y-panStartWin.Y)),
					)
				}
			case ui.PointerRelease, ui.PointerCancel:
				if panning.Peek() {
					panning.Set(false)
				}
			}
		})
		frame.Children(func() {
			// Scale changes paint and hit testing only. Give the scroller the
			// scaled bounds while keeping nodes and wires in one coordinate space.
			ui.Box().Style(s.Width(scaledWidth), s.Height(scaledHeight), s.NoShrink(true), s.Overflow(s.Clip), s.X(insetX), s.Y(insetY)).Children(func() {
				ui.Dynamic(func() {
					a.renderFlowCanvas(p, f, panel, levels, width())
				})
			})
		})
	})
}

func (a *App) renderFlowCanvas(p components.Palette, f *config.Flow, panel *flowConsole, levels [][]int, width float32) {
	layout := computeFlowGraphLayout(f, levels, width)
	gap, w, height := layout.gap, layout.nodeW, layout.height
	points, edges := layout.points, layout.edges
	box := ui.Row().Style(s.Width(width), s.Padding(0, 16), s.Gap(gap), s.Height(height), s.NoShrink(true), s.Origin(0, 0), s.Scale(panel.zoom))
	// Layer 0: dot grid stays retained across hover, selection, and pulse frames.
	box.Draw(func(pen *ui.Painter, r ui.Rect) {
		vis := r.Intersect(pen.Visible())
		if vis.W <= 0 || vis.H <= 0 {
			return
		}
		startX := r.X + 8
		if vis.X > startX {
			startX += float32(math.Floor(float64((vis.X-startX)/16))) * 16
		}
		startY := r.Y + 8
		if vis.Y > startY {
			startY += float32(math.Floor(float64((vis.Y-startY)/16))) * 16
		}
		endX := min(r.X+r.W, vis.X+vis.W)
		endY := min(r.Y+r.H, vis.Y+vis.H)
		for y := startY; y < endY; y += 16 {
			for x := startX; x < endX; x += 16 {
				pen.Fill(ui.Rect{X: x, Y: y, W: 1.6, H: 1.6}, p.BorderStrong.Alpha(.55), .8)
			}
		}
	}).Children(func() {
		// Layer 1: static and focus-highlighted dependency edges behind node cards.
		var edgeLayer ui.Element
		ui.Box().Ref(&edgeLayer).PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(width), s.Height(height)).Draw(func(pen *ui.Painter, r ui.Rect) {
			focus := focusedGraphNode(f, panel)
			var highlighted []flowWire
			for _, edge := range edges {
				if focus >= 0 && (edge.from.index == focus || edge.to.index == focus) {
					highlighted = append(highlighted, edge)
					continue
				}
				ink := p.TextMuted.Alpha(.55)
				arrowInk := p.TextMuted.Alpha(.65)
				strokeW := float32(1.5)
				if focus >= 0 {
					ink = p.TextMuted.Alpha(.26)
					arrowInk = p.TextMuted.Alpha(.34)
					strokeW = 1.3
				}
				pen.StrokePath(edge.path(r, w, gap), strokeW, ink)
				drawArrowHead(pen, r.X+edge.to.x, r.Y+edge.to.y+nodeHeight/2, 1, 1, arrowInk)
			}
			for _, edge := range highlighted {
				ink := p.Text.Alpha(.72)
				pen.StrokePath(edge.path(r, w, gap), 1.9, ink)
				drawArrowHead(pen, r.X+edge.to.x, r.Y+edge.to.y+nodeHeight/2, 1, 1, ink)
				sx, sy := r.X+edge.from.x+w, r.Y+edge.from.y+nodeHeight/2
				pen.Fill(ui.Rect{X: sx - 2.2, Y: sy - 2.2, W: 4.4, H: 4.4}, ink, 2.2)
			}
		})
		hoveredSig := panel.ensureHoveredNode()
		ui.Effect(func() {
			hoveredSig.Get()
			panel.member.Get()
			panel.open.Get()
			edgeLayer.Repaint()
		})

		// Layer 2: moving pulse wires behind node cards so strokes never clip over card borders.
		active, reverse := a.flowPulses(f, points, edges)
		if len(active) != 0 {
			ink := p.Link
			if reverse && f.State != "fix" {
				ink = p.Warning
			}
			// Subscribe here so switching motion back on wakes a resting graph.
			reduced := ui.Current().Preferences().ReduceMotion
			// Repaint only the moving marks. The grid, static edges, and nodes stay retained.
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(width), s.Height(height)).Draw(func(pen *ui.Painter, r ui.Rect) {
				phase := float32(0)
				if !reduced {
					phase = float32(pen.Now().UnixMilli()%2000) / 2000
					pen.AnimationFrameRate(30)
				}
				for _, edge := range active {
					edge.drawPulse(pen, r, w, gap, ink, phase, reverse)
				}
			})
		}

		// Layer 3: interactive node cards.
		scope := flowGraphScope(f, panel)
		for n, level := range levels {
			ui.Column().Key(fmt.Sprintf("%s-level-%d", scope, n)).Style(s.Width(w), s.Height(s.Fill), s.Justify(s.Center), s.Gap(nodeRowGap)).Children(func() {
				for _, index := range level {
					a.renderGraphNode(p, f, panel, index, w)
				}
			})
		}
	})
}

func (a *App) renderGraphNode(p components.Palette, f *config.Flow, panel *flowConsole, i int, width float32) {
	session := i
	if i == ownerIndex(f, f.RepairOwner) && f.Steps[flowFix].ThreadID != "" && (f.Phase == "fix" || f.Phase == "resolve" || f.State == "conflict" || f.State == "checkpoint") {
		session = flowFix
	} else if i == flowReview && f.Steps[flowTest].Running {
		session = flowTest
	}
	role := stepRole(f, session)
	title := taskLabel(a, f, i)
	if i == flowPlan {
		title = a.t("flow.planNode")
	}
	if i == flowReview {
		title = a.t("flow.reviewNode")
	}
	state := a.liveNodeState(f, i)
	color, icon := p.TextMuted, flowDot
	spinning := false
	switch state {
	case "done":
		color, icon = p.Success, icons.checkCircle
	case "checkpoint":
		color, icon = p.Warning, icons.checkCircle
	case "paused":
		color, icon = p.Warning, pauseIcon
	case "authorize":
		color, icon = p.Warning, icons.hand
	case "revise", "input":
		color, icon = p.Warning, icons.alertCircle
	case "failed", "conflict", "quota":
		color, icon = p.Danger, icons.alertCircle
	case "build", "test", "review", "fix", "plan", "split", "assist", "checking":
		color, icon = p.Link, icons.refresh
		spinning = stepAt(f, session).Running || (i == flowPlan && (state == "plan" || state == "split") && a.flowStatus(f) == state)
	}
	name := providerDisplayName(Provider(role.Provider))
	if role.Name != "" {
		name = role.Name
	}
	full := title
	if i >= firstTask {
		full = stepTooltip(a, f, i)
	}
	scope := flowGraphScope(f, panel)
	hoveredSig := panel.ensureHoveredNode()
	var nodeWarn *ui.Memo[string]
	if !f.Archived && isParallelWorkerNode(i) && !stepAt(f, i).Skipped {
		if th := a.threadByID(stepAt(f, i).ThreadID); th != nil {
			if a.sig.overlapRev != nil {
				nodeWarn = a.watchOverlap(th, "")
			} else {
				nodeWarn = ui.NewMemo(func() string { return a.overlapWarning(th, "") })
			}
		}
	}
	disabled := i >= firstTask && panel.run != f
	cardAttrs := []s.Attr{
		s.Width(width), s.Height(nodeHeight), s.Padding(12), s.Align(s.Start), s.Justify(s.SpaceBetween),
		s.Radius(12), s.Background(p.Surface), s.BorderWidth(1), s.BorderColor(func() s.Color {
			if !panel.inline && panel.open.Get() && (panel.member.Get() == session || panel.member.Get() == i) {
				return p.Text
			}
			if nodeWarn != nil && nodeWarn.Get() != "" {
				return p.Warning.Alpha(0.6)
			}
			return p.Border
		}),
	}
	if !disabled {
		cardAttrs = append(cardAttrs,
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(p.SurfaceMuted), s.BorderColor(p.BorderStrong), s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: p.ShadowSoft})),
			components.PressScale(0.985), components.HoverTransition,
		)
	} else {
		cardAttrs = append(cardAttrs, s.Opacity(0.5))
	}
	// Keep OnClick on the outer ui.Column (without RoleButton) so clicking the
	// card inspects the member session while the inner overlap badge button
	// handles its own click to jump straight to the overlapping file.
	card := ui.Column().Key(scope + "-node-" + stepSlug(f, i)).Label(title).Tooltip(full).Style(cardAttrs...).OnHover(func(in bool) {
		if in {
			hoveredSig.Set(i)
		} else if hoveredSig.Peek() == i {
			hoveredSig.Set(-1)
		}
	})
	if !disabled {
		card.Focusable().OnClick(func() { panel.inspect(session) })
	}
	card.Children(func() {
		ui.Text(title).Style(s.Width(s.Fill), s.MinWidth(0), s.FontSize(13), s.SingleLine(true), s.FontWeight(components.WeightMedium), s.TextColor(p.Text))
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			renderProviderIcon(Provider(role.Provider), 16, p)
			ui.Text(name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(12), s.TextColor(p.TextSecondary))
			if nodeWarn != nil {
				ui.DynamicOn(nodeWarn.Get, func(warning string) {
					if warning == "" {
						return
					}
					ov := a.flowNodeOverlapFor(f, i)
					if len(ov.files) == 0 {
						return
					}
					badgeText := a.t("flow.overlapNodeOne")
					if len(ov.files) > 1 {
						badgeText = a.tf("flow.overlapNode", map[string]any{"count": len(ov.files)})
					}
					badgeKey := scope + "-node-overlap-" + stepSlug(f, i) + "-" + workerID(f, i)
					badge := ui.ButtonBase().Key(badgeKey).Label(title+" · "+badgeText).Tooltip(truncateTooltip(warning, 280, 6)).Style(
						s.Padding(1, 6), s.Radius(components.RadiusPill), s.Gap(3), s.Align(s.Center),
						s.NoShrink(true), s.Overflow(s.Clip),
						s.Background(p.WarningBg), s.BorderWidth(1), s.BorderColor(p.Warning.Alpha(0.35)),
						s.Cursor(s.CursorPointer),
						s.Hover(s.BorderColor(p.Warning)),
						components.PressScale(0.95), components.HoverTransition,
					).OnClick(func() {
						a.locateFlowOverlap(f, panel, i, ov.files[0])
					})
					badge.Children(func() {
						ui.Icon(icons.alertCircle).Style(s.FontSize(10), s.TextColor(p.Warning), s.NoShrink(true))
						ui.Textf("%d", len(ov.files)).Style(
							s.Font(p.EffectiveMonoFont()), s.FontSize(10), s.FontWeight(components.WeightMedium),
							s.FontFeatures(components.TabularNums), s.TextColor(p.Warning), s.SingleLine(true),
						)
					})
				})
			}
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(5)).Children(func() {
			if spinning && !ui.Current().Preferences().ReduceMotion {
				ui.Spinner().Label(a.t("flow."+state)).Style(s.Width(13), s.Height(13), s.TextColor(color), s.NoShrink(true))
			} else {
				ui.Icon(icon).Style(s.FontSize(13), s.TextColor(color), s.NoShrink(true))
			}
			ui.Text(a.t("flow."+state)).Style(s.FontSize(12), s.TextColor(color), s.SingleLine(true), s.MinWidth(0))
			if i >= firstTask && len(f.Tasks[i-firstTask].DependsOn) > 0 {
				deps := "← " + strings.Join(f.Tasks[i-firstTask].DependsOn, ", ")
				ui.Text(deps).Tooltip(deps).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.TextColor(p.TextMuted), s.FontSize(11))
			}
		})
	})
}
