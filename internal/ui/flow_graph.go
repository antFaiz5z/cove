package coveui

import (
	"fmt"
	"math"
	"strings"

	"cove/internal/components"
	"cove/internal/config"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var flowDot = mustSVG(`<svg viewBox="0 0 24 24" fill="currentColor"><circle cx="12" cy="12" r="5"/></svg>`)
var graphIcon = mustSVG(`<svg viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8" fill="none" stroke-linejoin="round"><rect x="2" y="9" width="6" height="6" rx="1"/><rect x="16" y="2" width="6" height="6" rx="1"/><rect x="16" y="16" width="6" height="6" rx="1"/><path d="M8 12h4V5h4M12 12v7h4"/></svg>`)
var pauseIcon = mustSVG(`<svg viewBox="0 0 24 24" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M8 5v14M16 5v14"/></svg>`)

// The summary counts assignments, not attempts. Test and fix turns share the
// review and owner nodes, while their individual sessions remain accessible.
func nodeState(f *config.Flow, i int) string {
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
		if f.Phase == "fix" && (f.State == "paused" || f.State == "failed" || f.State == "quota") {
			return f.State
		}
	}
	if i == flowReview {
		switch f.State {
		case "revise", "ciFail":
			return "revise"
		case "test", "verify", "checking", "fix", "checkpoint":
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
type flowWire struct{ from, to flowPoint }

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
			edges = append(edges, flowWire{positions[flowPlan], to})
			continue
		}
		for _, dep := range f.Tasks[to.index-firstTask].DependsOn {
			j := ownerIndex(f, dep)
			if from, ok := positions[j]; ok {
				edges = append(edges, flowWire{from, to})
				terminal[j] = false
			}
		}
	}
	for _, pt := range points {
		if pt.index != flowReview && pt.index != flowPlan && terminal[pt.index] {
			edges = append(edges, flowWire{pt, positions[flowReview]})
		}
	}
	return edges
}

const nodeHeight float32 = 98

func (edge flowWire) path(r ui.Rect, w, gap float32) *ui.Path {
	x, y := r.X+edge.from.x+w, r.Y+edge.from.y+nodeHeight/2
	x2, y2 := r.X+edge.to.x, r.Y+edge.to.y+nodeHeight/2
	line := new(ui.Path).MoveTo(x, y)
	if x2-x > gap+2 {
		// Route long edges in the margin, clear of intermediate cards.
		return line.CubeTo(x+gap/2, y, x+gap/2, r.Y+9, x+gap, r.Y+9).
			LineTo(x2-gap, r.Y+9).CubeTo(x2-gap/2, r.Y+9, x2-gap/2, y2, x2, y2)
	}
	return line.CubeTo(x+gap*.64, y, x2-gap*.64, y2, x2, y2)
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
		var link flowWire
		for _, pt := range points {
			switch pt.index {
			case owner:
				link.from = pt
			case flowReview:
				link.to = pt
			}
		}
		if link.from.index == owner && link.to.index == flowReview {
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
	pen.StrokePath(line, 1.6, ink.Alpha(.55))
	x, y := r.X+edge.to.x, r.Y+edge.to.y+nodeHeight/2
	if reverse {
		x, y = r.X+edge.from.x+w, r.Y+edge.from.y+nodeHeight/2
	}
	radius := float32(3)
	if phase > 0 {
		// Trim by arc length so the highlight follows bends without cutting corners.
		head := phase * 1.35
		tail := head - .26
		if reverse {
			tail, head = 1-head, 1-tail
		}
		pen.StrokePath(line.Trim(tail, head), 3.4, ink)
		if phase > .7 {
			radius += 1.5 * float32(math.Sin(math.Pi*float64(phase-.7)/.3))
		}
	}
	pen.Fill(ui.Rect{X: x - radius, Y: y - radius, W: 2 * radius, H: 2 * radius}, ink, radius)
}

func (a *App) renderFlowGraph(p components.Palette, f *config.Flow, panel *flowConsole) {
	levels := flowLevels(f)
	rows := 1
	for _, level := range levels {
		rows = max(rows, len(level))
	}
	height := float32(rows)*nodeHeight + float32(rows-1)*26 + 40
	maxH := float32(360)
	if panel.inline {
		maxH = 280
	}
	frameH := height
	overflow := s.ScrollX
	if frameH > maxH {
		frameH = maxH
		overflow = s.ScrollBoth
	}
	frame := ui.Row().Style(s.Width(s.Fill), s.Height(frameH), s.Overflow(overflow), s.Background(p.Background))
	size := frame.Size()
	frame.Children(func() {
		ui.Dynamic(func() {
			minimum := float32(146)
			if len(levels) == 3 {
				minimum = 119
			}
			width := max(size.Get().Width, float32(len(levels))*minimum+float32(len(levels)-1)*25+24)
			gap := min(float32(58), width*.065)
			w := (width - 32 - gap*float32(len(levels)-1)) / float32(len(levels))
			var points []flowPoint
			for n, level := range levels {
				for row, i := range level {
					y := height/2 + (float32(row)-float32(len(level)-1)/2)*(nodeHeight+26) - nodeHeight/2
					points = append(points, flowPoint{i, 16 + float32(n)*(w+gap), y})
				}
			}
			edges := flowWires(f, points)
			box := ui.Row().Style(s.Width(width), s.Padding(0, 16), s.Gap(gap), s.Height(height), s.NoShrink(true))
			box.Draw(func(pen *ui.Painter, r ui.Rect) {
				for y := r.Y + 8; y < r.Y+r.H; y += 16 {
					for x := r.X + 8; x < r.X+r.W; x += 16 {
						pen.Fill(ui.Rect{X: x, Y: y, W: 1.6, H: 1.6}, p.BorderStrong.Alpha(.6), .8)
					}
				}
				for _, edge := range edges {
					pen.StrokePath(edge.path(r, w, gap), 1.5, p.TextMuted.Alpha(.6))
				}
			}).Children(func() {
				for n, level := range levels {
					ui.Column().Key(fmt.Sprintf("%s-level-%d", panel.scope, n)).Style(s.Width(w), s.Height(s.Fill), s.Justify(s.Center), s.Gap(26)).Children(func() {
						for _, index := range level {
							a.renderGraphNode(p, f, panel, index, w)
						}
					})
				}
				active, reverse := a.flowPulses(f, points, edges)
				if len(active) != 0 {
					ink := p.Link
					if reverse && f.State != "fix" {
						ink = p.Warning
					}
					// Subscribe here so switching motion back on wakes a resting graph.
					reduced := ui.Current().Preferences().ReduceMotion
					// Repaint only the moving marks. The grid and interactive nodes stay retained.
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
			})
		})
	})
}

func (a *App) renderGraphNode(p components.Palette, f *config.Flow, panel *flowConsole, i int, width float32) {
	session := i
	if i == ownerIndex(f, f.RepairOwner) && f.Steps[flowFix].ThreadID != "" && (f.Phase == "fix" || f.State == "checkpoint") {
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
	state := nodeState(f, i)
	color, icon := p.TextMuted, flowDot
	switch state {
	case "done":
		color, icon = p.Success, icons.checkCircle
	case "revise", "paused", "quota", "checkpoint":
		color, icon = p.Warning, icons.refresh
	case "failed", "conflict":
		color, icon = p.Danger, icons.alertCircle
	case "build", "test", "review", "fix", "plan", "split", "checking":
		color, icon = p.Link, icons.refresh
	}
	name := providerDisplayName(Provider(role.Provider))
	if role.Name != "" {
		name = role.Name
	}
	full := title
	if i >= firstTask {
		full = stepTitle(a, f, i)
	}
	ui.ButtonBase().Key(panel.scope+"-node-"+stepSlug(f, i)).Label(title).Tooltip(full).Style(
		s.Width(width), s.Height(nodeHeight), s.Padding(11, 12), s.Direction(s.Vertical), s.Align(s.Start), s.Justify(s.SpaceBetween),
		s.Radius(12), s.Background(p.Surface), s.BorderWidth(1), s.BorderColor(func() s.Color {
			if !panel.inline && panel.open.Get() && (panel.member.Get() == session || panel.member.Get() == i) {
				return p.Text
			}
			return p.BorderStrong
		}), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.SurfaceMuted)), components.HoverTransition,
	).OnClick(func() { panel.inspect(session) }).Children(func() {
		ui.Text(title).Style(s.Width(s.Fill), s.FontSize(13), s.SingleLine(true), s.FontWeight(components.WeightMedium), s.TextColor(p.Text))
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			renderProviderIcon(Provider(role.Provider), 16, p)
			ui.Text(name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(12), s.TextColor(p.TextSecondary))
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(5)).Children(func() {
			// Planning has no incoming edge to show that the coordinator is active.
			if i == flowPlan && (state == "plan" || state == "split") && a.flowStatus(f) == state && !ui.Current().Preferences().ReduceMotion {
				ui.Spinner().Label(a.t("flow."+state)).Style(s.Width(13), s.Height(13), s.TextColor(color))
			} else {
				ui.Icon(icon).Style(s.FontSize(13), s.TextColor(color))
			}
			ui.Text(a.t("flow."+state)).Style(s.FontSize(12), s.TextColor(color), s.SingleLine(true), s.MinWidth(0))
			if i >= firstTask && len(f.Tasks[i-firstTask].DependsOn) > 0 {
				deps := "← " + strings.Join(f.Tasks[i-firstTask].DependsOn, ", ")
				ui.Text(deps).Tooltip(deps).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.TextColor(p.TextMuted), s.FontSize(11))
			}
		})
	})
}
