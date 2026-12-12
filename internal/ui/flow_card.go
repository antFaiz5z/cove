package coveui

import (
	"fmt"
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
	fields := strings.Fields(lines[len(lines)-1])
	if len(fields) > 0 {
		switch fields[0] {
		case "COVE_PASS", "COVE_REVISE", "COVE_TEST_FAILED":
			lines = lines[:len(lines)-1]
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func (a *App) flowReport(f *config.Flow, i int) string {
	step := stepAt(f, i)
	if th := a.threadByID(step.ThreadID); th != nil {
		for j := len(th.Messages) - 1; j >= 0; j-- {
			m := th.Messages[j]
			if !m.IsUser && m.Text != "" && (step.ReportID == "" || step.ReportID == m.ID) {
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

func (a *App) renderFlowCardBody(p components.Palette, f *config.Flow, c *flowConsole) {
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
	summary := a.t("flow." + state)
	if state == "revise" && repairable(f, f.RepairOwner) && f.Phase == "review" {
		summary = a.tf("flow.reviewHint", map[string]any{"owner": a.flowOwnerName(f), "reviewer": providerDisplayName(Provider(stepRole(f, flowReview).Provider))})
	} else if _, ok := a.flow.autoFix[f]; ok {
		summary = a.t("flow.autoHint")
	}
	ui.Text(truncateRunes(summary, 220)).Style(s.Width(s.Fill), s.FontSize(14), s.TextColor(p.Text))
	components.Card(p).Key("task-card-" + f.ID).Style(s.BorderColor(p.BorderStrong)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(10, 14), s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Icon(graphIcon).Style(s.FontSize(17), s.TextColor(p.Text))
			flowLabel(p, a.t("flow.cardTitle"))
			ui.Text(nodeProgress(f)).Style(s.TextColor(p.TextMuted), s.FontSize(12), s.FontFeatures(components.TabularNums))
			ui.Box().Style(s.Grow(1))
			ui.Dynamic(func() {
				which := c.view.Get()
				ui.Row().Style(s.Background(p.Stage), s.Padding(3), s.Radius(10), s.Gap(2)).Children(func() {
					for i, key := range []string{"graph", "tasksView", "results"} {
						label := a.t("flow." + key)
						components.IconButton(p, label, []*ui.SVG{graphIcon, icons.listChecks, icons.fileCode}[i], which == i).Key("mode-" + key).Tooltip(label).OnClick(func() { c.view.Set(i) })
					}
				})
			})
			if !f.Archived && (flowRunning(f) || f.State == "build" || f.State == "checking" || f.State == "revise") {
				label := a.t("flow.pause")
				components.IconButton(p, label, pauseIcon, false).Key("pause-flow").Tooltip(label).OnClick(func() {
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
				key := "cancel-" + f.ID
				ui.Dynamic(func() {
					a.sig.sidebarRev.Get()
					label := a.t("flow.cancelRun")
					if a.isConfirmArmed(key) {
						a.flowConfirm(p, key, label, func() { a.pauseFlow(f, "cancelled") })
						return
					}
					components.IconButton(p, label, icons.closeX, false).Key(key).Tooltip(label).OnClick(func() { a.armConfirm(key) })
				})
			}
		})
		components.Divider(p)
		ui.Dynamic(func() {
			switch c.view.Get() {
			case 0:
				a.renderFlowGraph(p, f, c)
			case 1:
				a.renderFlowList(p, f, c)
			case 2:
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(320), s.Padding(16), s.Gap(12)).Children(func() { a.renderFlowResults(p, f, c, state) })
			}
		})
		components.Divider(p)
		ui.Column().Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(8)).Children(func() {
			ui.Dynamic(func() { a.renderFlowGate(p, f, c, state) })
		})
	})
	ui.Dynamic(func() {
		open := c.activity.Get()
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
			icon := icons.chevronR
			if open {
				icon = icons.chevronD
			}
			label := fmt.Sprintf("%s · %d", a.t("flow.activity"), len(f.History))
			components.GhostButton(p, label, icon, p.TextSecondary, open).Key("activity").Tooltip(a.t("flow.history")).OnClick(func() { c.activity.Set(!open) })
			ui.Box().Style(s.Grow(1))
			if c.inline {
				components.GhostButton(p, a.t("flow.detail"), icons.external, p.TextSecondary, false).Key("open-run").OnClick(func() { a.showFlow(f) })
			}
		})
		if open {
			a.renderFlowHistory(p, f)
		}
	})
}

func (a *App) renderFlowDecision(p components.Palette, f *config.Flow, state string) {
	for _, i := range flowOrder(f) {
		step := stepAt(f, i)
		th := a.threadByID(step.ThreadID)
		if !step.Running || th == nil || th.actionState() != state {
			continue
		}
		if msg, ap := th.pendingApprovalMessage(); ap != nil {
			a.renderApprovalCard(p, a.focusedPane(), th, msg, ap)
		} else {
			components.PrimaryButton(p, a.t("flow.input")+" · "+stepTitle(a, f, i), icons.arrowRight).OnClick(func() { a.openFlowThread(th.ID) })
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
	a.renderResultRow(p, flowSteps[i], label, report, false, inspect)
}

// A source card stays with its request. In the separate coordinator chat,
// the latest turn hosts the live card. The lead's checkout may be
// provisioned without a planning turn, so the empty session hosts one too.
func (a *App) renderInlineFlow(p components.Palette, th *Thread, msg *Message, key string) {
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
		c.editing = ui.NewSignal(false)
		a.renderPlanDialog(p, f, c.editing)
		c.inspect = func(i int) { a.showFlowMember(f, i) }
		ui.Column().Key(key+"-flow-"+f.ID).Style(s.Width(s.Fill), s.MaxWidth(740), s.Padding(16, 0), s.Gap(12)).Children(func() {
			ui.Dynamic(func() {
				a.sig.flowRev.Get()
				ui.DynamicOn(a.flowStatusKey, func(_ string) { a.renderFlowCardBody(p, f, c) })
			})
		})
	})
}

func (a *App) coordinatorFlow(id string) *config.Flow {
	for _, f := range a.flow.runs {
		if f.Steps[flowPlan].ThreadID == id {
			return f
		}
	}
	return nil
}
