package coveui

import (
	"slices"
	"strings"

	"cove/internal/components"
	"cove/internal/config"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// During development a later wave may still be based on an earlier commit.
// Allow changes to the integration tree only after the last wave has landed.
func canRerunIntegrated(f *config.Flow, i int) bool {
	if f.Archived || f.Advice != "" || f.PausedFinding || pendingHelp(f) || !slices.Contains(workerIndexes(f), i) {
		return false
	}
	switch f.State {
	case "accept", "merge", "revise", "verify", "ciFail":
	case "failed", "paused", "quota":
		if f.Phase != "test" && f.Phase != "review" && f.Phase != "verify" {
			return false
		}
	default:
		return false
	}
	if !stepAt(f, i).Done || stepAt(f, i).Skipped {
		return false
	}
	for _, j := range workerIndexes(f) {
		if !workerFinished(stepAt(f, j)) || (j >= firstTask && !f.Tasks[j-firstTask].Integrated) {
			return false
		}
	}
	return true
}

// A check may finish before the test agent starts and pins Reviewed.
func rerunHead(f *config.Flow) string {
	if f.Reviewed != "" {
		return f.Reviewed
	}
	return f.CheckedSHA
}

type flowRerunDialog struct {
	open  *ui.Signal[bool]
	index int
	role  config.AgentRole
	note  *ui.Signal[string]
	head  string
}

func (a *App) renderRerunButton(p components.Palette, c *flowConsole, i int, key, label string) {
	f := c.run
	components.SecondaryButton(p, label, icons.refresh).Key(key).OnClick(func() {
		if !canRerunIntegrated(f, i) {
			return
		}
		if a.flowBusy(f) || a.integrationBusy(f) {
			a.toast(a.t("confirm.worktreeBusy"))
			return
		}
		d := &c.rerun
		d.index, d.role, d.head = i, *roleSlot(f, i), rerunHead(f)
		d.note.Set("")
		d.open.Set(true)
	})
}

func (a *App) renderFlowRerunDialog(p components.Palette, c *flowConsole) {
	f, d := c.run, &c.rerun
	d.open, d.note = ui.NewSignal(false), ui.NewSignal("")
	key := c.scope + "-rerun"
	components.Modal(p, d.open, 500, a.t("flow.rerunIntegrated"), func() {
		if !canRerunIntegrated(f, d.index) {
			return
		}
		ui.Text(taskLabel(a, f, d.index)).Tooltip(stepTooltip(a, f, d.index)).Style(s.FontSize(14), s.TextColor(p.Text), s.Width(s.Fill), s.SingleLine(true))
		agentHintText(p, a.t("flow.rerunHint"))
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			flowLabel(p, a.t("flow.reassign"))
			ui.Box().Style(s.Grow(1))
			ui.Dynamic(func() { a.sig.flowRev.Get(); a.pickWorkerRole(p, key+"-role", &d.role, f, nil) })
		})
		flowTextArea(p, key+"-note", d.note, a.t("flow.rerunNote"))
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.End), s.Gap(8)).Children(func() {
			components.SecondaryButton(p, a.t("rename.cancel"), nil).Key(key + "-cancel").OnClick(func() { d.open.Set(false) })
			components.PrimaryButton(p, a.t("flow.rerunStart"), nil).Key(key + "-start").OnClick(func() {
				if d.head != rerunHead(f) || !canRerunIntegrated(f, d.index) {
					d.open.Set(false)
					a.toast(a.t("flow.changed"))
					return
				}
				if a.rerunIntegrated(f, d.index, d.role, strings.TrimSpace(d.note.Peek())) {
					d.open.Set(false)
				}
			})
		})
	})
}

func (a *App) rerunIntegrated(f *config.Flow, i int, role config.AgentRole, note string) bool {
	if !canRerunIntegrated(f, i) {
		return false
	}
	if a.flowBusy(f) || a.integrationBusy(f) {
		a.toast(a.t("confirm.worktreeBusy"))
		return false
	}
	if a.budgetReached(f) {
		a.toast(a.t("flow.budgetHit"))
		return false
	}
	team := confirmedWorkers(f)
	allowed := len(team) == 0 || slices.ContainsFunc(team, func(w config.TeamWorker) bool { return w.Role.Equal(role) })
	if !allowed || a.Runner == nil || !a.canSelectAgent(Provider(role.Provider)) {
		a.toast(a.t("flow.agentRequired"))
		return false
	}
	repo := a.repoByID(f.RepoID)
	target := a.flowCheckout(f, flowPlan)
	if repo == nil || repo.IsDemo || repo.NonGit || target.Path == "" {
		a.toast(a.t("flow.missing"))
		return false
	}
	ctx, root, state, head := a.flowCtx(), repo.Path, f.State, rerunHead(f)
	f.State = "queued"
	a.flowTransition(f)
	go func() {
		err := target.Validate(ctx, root)
		var rev string
		if err == nil {
			rev, err = target.CleanHead(ctx)
		}
		a.runOnUI(func() {
			if a.flow.closed || f.State != "queued" || !slices.Contains(a.flow.runs, f) {
				return
			}
			// Keep the old reports and acceptance decision intact on preflight failure.
			f.State = state
			changed := (head != "" && rev != head) || rerunHead(f) != head || a.flowCheckout(f, flowPlan) != target
			if err != nil || changed || !canRerunIntegrated(f, i) || a.flowBusy(f) || a.integrationBusy(f) {
				if err != nil {
					a.toast(err.Error())
				} else {
					a.toast(a.t("confirm.worktreeRefresh"))
				}
				a.flowTransition(f)
				return
			}
			// A new attempt is a manual repair. Never reuse a worker's old checkout,
			// session or permission to auto-commit a different attempt.
			delete(a.flow.autoFix, f)
			delete(a.flow.deliveryDrafts, f)
			rememberFlowThread(f, f.Steps[flowFix].ThreadID)
			f.Steps[flowFix] = config.FlowStep{RerunRole: copyTester(&role)}
			f.RepairOwner, f.Feedback = workerID(f, i), note
			f.State, f.Phase, f.Error = "fix", "fix", ""
			f.CheckedSHA, f.Reviewed, f.ReviewedFiles = "", "", nil
			for _, j := range []int{flowTest, flowReview} {
				f.Steps[j].Done, f.Steps[j].ReportID = false, ""
			}
			th := a.flowThread(f, flowFix, target)
			f.Steps[flowFix].Running = true
			recordFlow(f, "rerun", taskLabel(a, f, i), role.Provider)
			a.dispatchPromptToThread(nil, th, a.flowPrompt(f, flowFix), nil, nil)
			a.flowTransition(f)
		})
	}()
	return true
}
