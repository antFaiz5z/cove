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

// Editing operates on a separate draft so cancelling never changes the saved graph.
type planRow struct {
	id           string
	title        *ui.Signal[string]
	role         config.AgentRole
	deps         []string
	scopePaths   *ui.Signal[string]
	checkCommand *ui.Signal[string]
}

func parseScopePaths(raw string) []string {
	var out []string
	for part := range strings.FieldsFuncSeq(raw, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		if s := strings.TrimSpace(part); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

func pausedPlan(f *config.Flow) bool {
	return f.State == "paused" && f.Phase == "build" && len(f.Tasks) > 0
}

func (a *App) canEditPlan(f *config.Flow) bool {
	return !f.Archived && !pendingHelp(f) && !a.flowBusy(f) && (pausedPlan(f) || f.State == "confirm" || f.State == "draft" || f.State == "pending")
}

// Worktree names include the original task position. Keep the prepared
// prefix stable, including gaps when the graph was not topologically sorted.
func preparedPrefix(f *config.Flow) int {
	for i := len(f.Tasks) - 1; i >= 0; i-- {
		task := f.Tasks[i]
		if task.Integrated || workerFinished(&task.Step) || task.Step.ThreadID != "" {
			return i + 1
		}
	}
	return 0
}

func (a *App) editPlan(f *config.Flow) {
	if a.canEditPlan(f) {
		a.preparePlan(f)
		a.goFlow("editPlan")
	}
}

func (a *App) preparePlan(f *config.Flow) {
	a.flow.plan = nil
	for _, task := range f.Tasks {
		a.flow.plan = append(a.flow.plan, planRow{
			id:           task.ID,
			title:        ui.NewSignal(task.Title),
			role:         task.Role,
			deps:         slices.Clone(task.DependsOn),
			scopePaths:   ui.NewSignal(strings.Join(task.ScopePaths, ", ")),
			checkCommand: ui.NewSignal(task.CheckCommand),
		})
	}
	if len(a.flow.plan) == 0 {
		a.addPlanTask(f)
	}
}

func (a *App) addPlanTask(f *config.Flow) {
	a.flow.addTask(f)
	if n := len(a.flow.plan); n > 0 && a.flow.plan[n-1].role.Provider == "" {
		a.flow.plan[n-1].role = a.defaultRole()
	}
}

func (w *flowWorkspace) addTask(f *config.Flow) {
	if len(w.plan) >= 12 {
		return
	}
	for i := 1; ; i++ {
		id := fmt.Sprintf("task%d", i)
		if !slices.ContainsFunc(w.plan, func(row planRow) bool { return row.id == id }) {
			role := f.Roles[1]
			if workers := confirmedWorkers(f); len(workers) > 0 {
				role = workers[0].Role
			}
			w.plan = append(w.plan, planRow{
				id:           id,
				title:        ui.NewSignal(""),
				role:         role,
				scopePaths:   ui.NewSignal(""),
				checkCommand: ui.NewSignal(""),
			})
			return
		}
	}
}

func (w *flowWorkspace) moveTask(i, dir int) {
	j := i + dir
	if j >= 0 && j < len(w.plan) {
		w.plan[i], w.plan[j] = w.plan[j], w.plan[i]
	}
}

func (w *flowWorkspace) removeTask(i int) {
	id := w.plan[i].id
	w.plan = slices.Delete(w.plan, i, i+1)
	for i := range w.plan {
		w.plan[i].deps = slices.DeleteFunc(w.plan[i].deps, func(dep string) bool { return dep == id })
	}
}

func (a *App) savePlan(f *config.Flow) bool {
	if !a.canEditPlan(f) {
		return false
	}
	locked := preparedPrefix(f)
	if len(a.flow.plan) < locked {
		return false
	}
	var tasks []config.FlowTask
	workers := confirmedWorkers(f)
	paused := pausedPlan(f)
	for i, row := range a.flow.plan {
		if i >= locked {
			if row.role.Provider == "" || !a.canSelectAgent(Provider(row.role.Provider)) {
				a.toast(a.t("flow.agentRequired"))
				return false
			}
			if len(workers) > 0 && !slices.ContainsFunc(workers, func(w config.TeamWorker) bool { return w.Role.Equal(row.role) }) {
				a.toast(a.t("flow.invalidPlan"))
				return false
			}
		}
		if i < locked && row.id != f.Tasks[i].ID {
			return false
		}
		for _, dep := range row.deps {
			if idx := ownerIndex(f, dep); idx >= firstTask && stepAt(f, idx).Skipped {
				a.toast(a.t("flow.invalidPlan"))
				return false
			}
		}
		var step config.FlowStep
		if paused && i >= len(f.Tasks) {
			// Newly added tasks start paused so resuming a sibling does not auto-launch them unexpectedly.
			step.Hold = "paused"
		}
		tasks = append(tasks, config.FlowTask{ID: row.id, Title: strings.TrimSpace(row.title.Peek()), Role: row.role.Clone(), DependsOn: slices.Clone(row.deps), Step: step})
		if row.scopePaths != nil {
			tasks[i].ScopePaths = parseScopePaths(row.scopePaths.Peek())
		} else if j := ownerIndex(f, row.id); j >= firstTask {
			tasks[i].ScopePaths = slices.Clone(f.Tasks[j-firstTask].ScopePaths)
		}
		if row.checkCommand != nil {
			tasks[i].CheckCommand = strings.TrimSpace(row.checkCommand.Peek())
		} else if j := ownerIndex(f, row.id); j >= firstTask {
			tasks[i].CheckCommand = f.Tasks[j-firstTask].CheckCommand
		}
	}
	if !validPlan(tasks) {
		a.toast(a.t("flow.invalidPlan"))
		return false
	}
	copy(tasks[:locked], f.Tasks[:locked])
	if paused && !slices.ContainsFunc(tasks, func(t config.FlowTask) bool { return !t.Integrated }) {
		a.toast(a.t("flow.invalidPlan"))
		return false
	}
	if !paused {
		f.State = "confirm"
	}
	f.Tasks, f.Error = tasks, ""
	recordFlow(f, f.State, "", "")
	a.flow.plan = nil
	a.flowChanged()
	return true
}

func (a *App) renderPlanEditor(p components.Palette, f *config.Flow) {
	a.renderPlanRows(p, f)
	a.renderPlanActions(p, f, func() { a.showFlow(f) })
}

func (a *App) renderPlanDialog(p components.Palette, f *config.Flow, open *ui.Signal[bool]) {
	components.Modal(p, open, 590, a.t("flow.editPlan"), func() {
		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(310)).Children(func() {
			ui.Dynamic(func() {
				a.sig.flowRev.Get()
				ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() { a.renderPlanRows(p, f) })
			})
		})
		ui.Dynamic(func() {
			a.sig.flowRev.Get()
			a.renderPlanActions(p, f, func() { open.Set(false) })
		})
	})
}

func (a *App) renderPlanRows(p components.Palette, f *config.Flow) {
	w := &a.flow
	refresh := func() { bumpSig(a.sig.flowRev) }
	ui.Text(f.Goal).Style(s.TextColor(p.Text), s.FontSize(16), s.Width(s.Fill))
	ui.Text(a.t("flow.planHelp")).Style(s.TextColor(p.TextSecondary), s.FontSize(13), s.Width(s.Fill))
	locked := preparedPrefix(f)
	allLockedIntegrated := pausedPlan(f) && locked > 0 && !slices.ContainsFunc(f.Tasks[:locked], func(t config.FlowTask) bool { return !t.Integrated })
	for i := range w.plan {
		row := &w.plan[i]
		key := "plan-" + row.id
		components.Card(p).Key(key).Style(s.Padding(14), s.Gap(10)).Children(func() {
			if i < locked {
				flowLabel(p, row.id+" · "+row.title.Peek())
				agentCaption(p, a.t("flow.prepared")+" · "+a.t("flow."+flowStepState(f, firstTask+i)))
				if len(f.Tasks[i].ScopePaths) > 0 {
					agentCaption(p, strings.Join(f.Tasks[i].ScopePaths, ", "))
				}
				if f.Tasks[i].CheckCommand != "" {
					agentCaption(p, f.Tasks[i].CheckCommand)
				}
				return
			}
			ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
				flowLabel(p, row.id)
				ui.Box().Style(s.Grow(1))
				components.IconButton(p, a.t("flow.up"), icons.arrowUp, false).Key(key + "-up").Disabled(i == locked).OnClick(func() { w.moveTask(i, -1); refresh() })
				components.IconButton(p, a.t("flow.down"), icons.arrowDown, false).Key(key + "-down").Disabled(i+1 == len(w.plan)).OnClick(func() { w.moveTask(i, 1); refresh() })
				canRemove := len(w.plan) > 1 && !(allLockedIntegrated && len(w.plan)-locked <= 1)
				components.IconButton(p, a.t("approval.delete"), icons.trash, false).Key(key + "-remove").Disabled(!canRemove).OnClick(func() { w.removeTask(i); refresh() })
			})
			components.TextField(p, key+"-title", row.title, a.t("flow.taskTitle"))
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				a.pickWorkerRole(p, key+"-role", &row.role, f, nil)
				ui.Box().Style(s.Grow(1))
				ui.Dynamic(func() {
					var deps []flowOption
					for _, other := range w.plan {
						if idx := ownerIndex(f, other.id); idx >= firstTask && stepAt(f, idx).Skipped {
							continue
						}
						if other.id == row.id {
							continue
						}
						prefix := "＋ "
						if slices.Contains(row.deps, other.id) {
							prefix = "✓ "
						}
						deps = append(deps, flowOption{other.id, prefix + other.id + " · " + other.title.Get()})
					}
					if len(row.deps) > 0 {
						ui.Text(strings.Join(row.deps, ", ")).Style(s.SingleLine(true), s.MinWidth(0), s.TextColor(p.TextSecondary), s.FontSize(12))
					}
					a.flowPicker(p, key+"-deps", a.t("flow.dependencies"), deps, func(id string) {
						if j := slices.Index(row.deps, id); j >= 0 {
							row.deps = slices.Delete(row.deps, j, j+1)
						} else {
							row.deps = append(row.deps, id)
						}
						refresh()
					})
				})
			})
			if row.scopePaths != nil || row.checkCommand != nil {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					if row.scopePaths != nil {
						ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
							components.TextField(p, key+"-scope", row.scopePaths, a.t("flow.scopePaths"))
						})
					}
					if row.checkCommand != nil {
						ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
							components.TextField(p, key+"-check", row.checkCommand, a.t("flow.taskCheck"))
						})
					}
				})
			}
		})
	}
}

func (a *App) renderPlanActions(p components.Palette, f *config.Flow, done func()) {
	w := &a.flow
	refresh := func() { bumpSig(a.sig.flowRev) }
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		components.SecondaryButton(p, a.t("flow.addTask"), icons.plus).Key("plan-add").Disabled(len(w.plan) >= 12).OnClick(func() { a.addPlanTask(f); refresh() })
		ui.Box().Style(s.Grow(1))
		components.GhostButton(p, a.t("rename.cancel"), nil, p.TextSecondary, false).Key("plan-cancel").OnClick(func() { w.plan = nil; done() })
		components.PrimaryButton(p, a.t("flow.savePlan"), icons.check).Key("plan-save").OnClick(func() {
			if a.savePlan(f) {
				done()
			}
		})
	})
}

func (a *App) renderRunOptions(p components.Palette, f *config.Flow) {
	changed := func() {
		if f != &a.flow.draft {
			a.savePreferences()
		}
		bumpSig(a.sig.flowRev)
	}
	ui.Row().Key("flow-options").Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
		flowLabel(p, a.t("flow.parallel"))
		var limits []flowOption
		for i := 1; i <= 12; i++ {
			n := fmt.Sprint(i)
			limits = append(limits, flowOption{n, n})
		}
		a.flowPicker(p, "flow-parallel", fmt.Sprint(workerLimit(f)), limits, func(v string) { fmt.Sscan(v, &f.Parallel); changed() })
		ui.Box().Style(s.Grow(1))
		flowLabel(p, a.t("flow.backup"))
		opts := []flowOption{{"", a.t("flow.off")}}
		for _, agent := range a.selectableAgents() {
			opts = append(opts, flowOption{string(agent.Provider), agent.Label})
		}
		a.flowPicker(p, "flow-backup", f.Fallback, opts, func(v string) { f.Fallback = v; changed() })
	})
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Wrap(true)).Children(func() {
		flowLabel(p, a.t("flow.budget"))
		budgets := []flowOption{{"0", a.t("flow.unlimited")}}
		for _, n := range []int{10, 50, 100, 500, 1000} {
			budgets = append(budgets, flowOption{fmt.Sprint(n * 1000), fmt.Sprint(n) + "k"})
		}
		a.flowPicker(p, "flow-budget", fmt.Sprint(f.TokenBudget), budgets, func(id string) { fmt.Sscan(id, &f.TokenBudget); changed() })
		ui.Box().Style(s.Grow(1))
		flowLabel(p, a.t("flow.autonomy"))
		autonomy := f.Autonomy
		if autonomy != config.AutonomyAutoIntegrate {
			autonomy = config.AutonomyStrict
		}
		autonomies := []flowOption{
			{config.AutonomyStrict, a.t("flow.autonomyStrict")},
			{config.AutonomyAutoIntegrate, a.t("flow.autonomyAuto")},
		}
		a.flowPicker(p, "flow-autonomy", autonomy, autonomies, func(v string) {
			if v != config.AutonomyAutoIntegrate {
				v = config.AutonomyStrict
			}
			f.Autonomy = v
			changed()
		})
	})
	if f.TokenBudget > 0 {
		ui.Text(a.t("flow.budgetHint")).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(p.TextSecondary))
	}
	if f.Fallback != "" {
		ui.Text(a.t("flow.backupHint")).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(p.TextSecondary))
	}
	if f.Autonomy == config.AutonomyAutoIntegrate {
		ui.Text(a.t("flow.autonomyHint")).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(p.TextSecondary))
	}
}
