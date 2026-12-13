package coveui

import (
	"fmt"
	"slices"
	"strings"

	"cove/internal/components"
	"cove/internal/config"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func findingStep(f *config.Flow) int {
	if f.Phase == "test" || f.Phase == "verify" {
		return flowTest
	}
	return flowReview
}

// Keep the machine-readable verdict in the transcript for the scheduler.
// Only strip it from the report selected by the recorded turn ID.
func reportText(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if last := parseVerdictLine(lines[len(lines)-1]); last != nil {
		lines = slices.DeleteFunc(lines, func(line string) bool { return slices.Equal(parseVerdictLine(line), last) })
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func (a *App) flowReport(f *config.Flow, i int) string {
	step := stepAt(f, i)
	if th := a.threadByID(step.ThreadID); th != nil {
		for j := len(th.Messages) - 1; j >= 0; j-- {
			m := th.Messages[j]
			if !m.IsUser && !m.flowSplit && m.Text != "" && (step.ReportID == "" || step.ReportID == m.ID) {
				if text := reportText(m.Text); text != "" {
					return text
				}
				if step.Done {
					return a.t("flow.done")
				}
				return a.t("flow.revise")
			}
		}
	}
	return ""
}

func (a *App) flowOwnerName(f *config.Flow) string {
	return providerDisplayName(Provider(stepRole(f, flowFix).Provider))
}

func (a *App) planSummary(f *config.Flow) string {
	summary := a.tf("flow.planReady", map[string]any{"count": len(f.Tasks)})
	var unused []string
	for _, w := range planWorkers(f) {
		// A role can fill several slots. Saved tasks carry the role snapshot.
		if w.Role.Provider == "" || slices.ContainsFunc(f.Tasks, func(t config.FlowTask) bool { return t.Role.Equal(w.Role) }) {
			continue
		}
		name := w.Role.Name
		if name == "" {
			name = a.workerName(w)
		}
		if !slices.Contains(unused, name) {
			unused = append(unused, name)
		}
	}
	if len(unused) > 0 {
		summary += "\n" + a.tf("flow.unassigned", map[string]any{"members": strings.Join(unused, ", ")})
	}
	return summary
}

func (a *App) canToggleRunOptions(f *config.Flow, state string) bool {
	return state == "confirm" || state == "pending" || state == "paused" && !a.budgetReached(f)
}

func (a *App) renderFlowCardBody(p components.Palette, f *config.Flow, c *flowConsole) {
	preview := a.rosterPreview(f)
	state := a.flowStatus(f)
	lead := stepRole(f, flowPlan)
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		renderProviderIcon(Provider(lead.Provider), 20, p)
		flowLabel(p, providerDisplayName(Provider(lead.Provider)))
		name := lead.Name
		if name == "" {
			name = a.t("flow.lead")
		}
		components.Badge(p.SurfaceMuted, p.TextSecondary, name)
		ui.Box().Style(s.Grow(1))
		a.renderFlowUsage(p, f)
	})
	summary := ""
	if c.inline {
		summary = a.t("flow." + state)
	}
	if state == "confirm" && len(f.Tasks) > 0 {
		summary = a.planSummary(f)
	} else if state == "revise" && repairable(f, f.RepairOwner) && f.Phase == "review" {
		summary = a.tf("flow.reviewHint", map[string]any{"owner": a.flowOwnerName(f), "reviewer": providerDisplayName(Provider(stepRole(f, flowReview).Provider))})
	} else if _, ok := a.flow.autoFix[f]; ok {
		summary = a.t("flow.autoHint")
	}
	if summary != "" {
		ui.Text(truncateRunes(summary, 220)).Tooltip(tooltipText(summary)).Style(s.Width(s.Fill), s.FontSize(14), s.TextColor(p.Text))
	}
	scope := c.scope
	if scope == "" {
		scope = f.ID
	}
	// Keep the decision above tall graphs so it is reachable on small windows.
	hasAdvice := state == "paused" && f.Advice != ""
	topGate := cleanupAllowed(f) || hasAdvice || len(heldWorkers(f)) > 0 || state == "failed" || state == "quota" || state == "paused" || state == "integrate" || state == "checkpoint" || state == "merge"
	if topGate {
		components.Card(p).Key(scope+"-decision").Style(s.Padding(12, 16), s.Gap(8)).Children(func() {
			if hasAdvice {
				a.renderFlowAdvice(p, f, scope)
				return
			}
			ui.Dynamic(func() { a.renderFlowGate(p, f, c, state) })
		})
	}
	components.Card(p).Key(scope + "-task-card").Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(10, 8), s.Gap(4), s.Wrap(true)).Children(func() {
			ui.Icon(graphIcon).Style(s.FontSize(17), s.TextColor(p.Text), s.NoShrink(true))
			ui.Text(a.t("flow.cardTitle")).Style(s.FontSize(13), s.FontWeight(components.WeightMedium), s.TextColor(p.Text), s.MinWidth(0), s.SingleLine(true))
			ui.Text(nodeProgress(preview)).Style(s.TextColor(p.TextMuted), s.FontSize(12), s.FontFeatures(components.TabularNums), s.NoShrink(true))
			ui.Box().Style(s.Grow(1))
			ui.Show(func() bool { return c.view.Get() == 0 }, func() { a.renderGraphZoom(p, c) })
			ui.Row().Style(s.Align(s.Center), s.Gap(4), s.NoShrink(true)).Children(func() {
				components.SegmentedOptions(p, c.view, false, nil,
					components.SegmentedOption{Key: scope + "-mode-graph", Label: a.t("flow.graph"), Icon: graphIcon, IconOnly: true},
					components.SegmentedOption{Key: scope + "-mode-tasksView", Label: a.t("flow.tasksView"), Icon: icons.listChecks, IconOnly: true},
					components.SegmentedOption{Key: scope + "-mode-results", Label: a.t("flow.results"), Icon: icons.fileCode, IconOnly: true},
				)
				if !f.Archived && (flowRunning(f) || f.State == "build" || f.State == "checking" || f.State == "revise") {
					label := a.t("flow.pause")
					components.IconButton(p, label, pauseIcon, false).Key(scope + "-pause-flow").Tooltip(label).OnClick(func() {
						if f.State == "checking" {
							if stop := a.flow.checks[f]; stop != nil {
								stop()
							}
							return
						}
						c.autoFix.Set(false)
						a.pauseFlow(f, "paused")
					})
				}
				if !f.Archived && f.State != "cancelled" && f.State != "done" && f.State != "merged" && f.State != "queued" && f.State != "merging" && f.State != "delivering" && f.State != "checking" {
					key := scope + "-cancel"
					ui.Dynamic(func() {
						a.sig.sidebarRev.Get()
						label := a.t("flow.cancelRun")
						if a.isConfirmArmed(key) {
							a.flowConfirmDanger(p, key, label, func() { a.pauseFlow(f, "cancelled") })
							return
						}
						components.IconButton(p, label, icons.closeX, false).Key(key).Tooltip(label).OnClick(func() { a.armConfirm(key) })
					})
				}
			})
		})
		components.Divider(p)
		ui.Dynamic(func() {
			switch c.view.Get() {
			case 0:
				a.renderFlowGraph(p, preview, c)
			case 1:
				a.renderFlowList(p, preview, c)
			case 2:
				ui.ScrollView().Key(scope+"-results-scroll").Style(s.Width(s.Fill), s.MaxHeight(320), s.Padding(16), s.Gap(12)).Children(func() { a.renderFlowResults(p, f, c, state) })
			}
		})
		if topGate {
			return
		}
		components.Divider(p)
		ui.Column().Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(8)).Children(func() {
			ui.Dynamic(func() { a.renderFlowGate(p, f, c, state) })
		})
	})
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
		label := fmt.Sprintf("%s · %d", a.t("flow.activity"), len(f.History))
		btn := ui.ButtonBase().Key(scope+"-activity").Label(label).Tooltip(a.t("flow.history")).Style(
			s.Padding(5, 9), s.Radius(components.RadiusControl), s.Gap(5), s.Align(s.Center),
			s.Cursor(s.CursorPointer),
			s.Background(func() s.Color {
				if c.activity.Get() {
					return p.SurfaceActive
				}
				return s.Transparent
			}),
			s.Hover(s.Background(p.SurfaceHover)),
			components.PressScale(0.97), components.HoverTransition,
		).OnClick(func() { c.activity.Set(!c.activity.Peek()) })
		btn.Children(func() {
			components.AnimatedChevron(icons.chevronR, c.activity, 12, p.TextSecondary)
			ui.Text(label).Style(s.FontSize(12), s.FontWeight(components.WeightMedium), s.TextColor(p.TextSecondary), s.SingleLine(true))
		})
		ui.Box().Style(s.Grow(1))
		if !c.inline && a.canToggleRunOptions(f, state) {
			ui.Dynamic(func() {
				components.GhostButton(p, a.t("flow.runOptions"), icons.sliders, p.TextSecondary, c.options.Get()).Key(scope + "-options").OnClick(func() { c.options.Set(!c.options.Peek()) })
			})
		}
		if c.inline {
			components.GhostButton(p, a.t("flow.detail"), icons.external, p.TextSecondary, false).Key(scope + "-open-run").OnClick(func() { a.showFlow(f) })
		}
	})
	ui.Show(c.activity.Get, func() {
		a.renderFlowHistory(p, f, scope)
	})
}

func (a *App) renderFlowDecision(p components.Palette, f *config.Flow, c *flowConsole, state string) {
	for _, i := range flowOrder(f) {
		step := stepAt(f, i)
		th := a.threadByID(step.ThreadID)
		if !step.Running || th == nil || th.actionState() != state {
			continue
		}
		if msg, ap := th.pendingApprovalMessage(); ap != nil {
			// When rendering inline inside the same coordinator thread, renderMessage
			// already renders this approval card directly above the flow card.
			if c.inline && th.ID == c.hostThreadID {
				return
			}
			pane := c.pane
			if pane == nil {
				pane = a.focusedPane()
			}
			a.renderApprovalCard(p, pane, th, msg, ap)
		} else {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.Start)).Children(func() {
				components.PrimaryButton(p, a.t("flow.input")+" · "+stepTitle(a, f, i), icons.arrowRight).Key(c.scope + "-decision-input-" + stepSlug(f, i)).OnClick(func() { a.openFlowThread(th.ID) })
			})
		}
		return
	}
}

func (a *App) renderFlowFinding(p components.Palette, f *config.Flow, c *flowConsole) {
	i := findingStep(f)
	report := a.flowReport(f, i)
	if f.Phase == "verify" {
		report = f.Error
	}
	label := a.t("flow.finding")
	if i == flowTest {
		label = a.t("flow.revise")
	}
	if c.view.Peek() != 2 {
		report = truncateRunes(report, 200)
	}
	var inspect func()
	if stepAt(f, i).ThreadID != "" {
		inspect = func() { c.inspect(i) }
	}
	a.renderResultRow(p, c.scope+"-"+flowSteps[i], label, report, false, inspect)
}

// A source card stays with its request. In the separate coordinator chat,
// the latest turn hosts the live card. The lead's checkout may be
// provisioned without a planning turn, so the empty session hosts one too.
func (a *App) renderInlineFlow(p components.Palette, pane *ChatPane, th *Thread, msg *Message, key string) {
	ui.DynamicOn(func() *config.Flow {
		a.trackChat(&th.outputRev)
		if msg != nil && msg.IsUser {
			a.sig.flowRev.Get()
			for _, f := range a.flow.runs {
				if f.Source == th.ID && f.SourceMessage == msg.ID {
					return f
				}
			}
		}
		if len(th.Messages) > 0 && th.Messages[len(th.Messages)-1] != msg {
			return nil
		}
		a.sig.flowRev.Get()
		return a.coordinatorFlow(th.ID)
	}, func(f *config.Flow) {
		if f == nil {
			return
		}
		selected := flowPlan
		if j := ownerIndex(f, f.RepairOwner); f.State == "revise" && j >= 0 {
			selected = j
		}
		c := newFlowConsole(f, selected)
		c.inline = true
		c.scope = key + "-flow-" + f.ID
		c.hostThreadID = th.ID
		c.pane = pane
		c.editing = ui.NewSignal(false)
		a.renderPlanDialog(p, f, c.editing)
		a.renderFlowRerunDialog(p, c)
		a.renderFlowCleanupDialog(p, c)
		c.inspect = func(i int) { a.showFlowMember(f, i) }
		ui.Column().Key(c.scope).Style(s.Width(s.Fill), s.MaxWidth(740), s.Padding(16, 0), s.Gap(12)).Children(func() {
			ui.Dynamic(func() {
				a.sig.flowRev.Get()
				ui.DynamicOn(a.flowStatusKey, func(_ uint64) { a.renderFlowCardBody(p, f, c) })
			})
		})
	})
}

func (a *App) coordinatorFlow(id string) *config.Flow {
	if id == "" {
		return nil
	}
	for _, f := range a.flow.runs {
		if f.Steps[flowPlan].ThreadID == id {
			return f
		}
	}
	return nil
}
