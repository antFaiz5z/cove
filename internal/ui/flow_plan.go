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
	id    string
	title *ui.Signal[string]
	role  config.AgentRole
	deps  []string
}

func (a *App) editPlan(f *config.Flow) {
	if f.Archived || a.flowBusy(f) || (f.State != "confirm" && f.State != "draft" && f.State != "pending") {
		return
	}
	a.flow.plan = nil
	for _, task := range f.Tasks {
		a.flow.plan = append(a.flow.plan, planRow{task.ID, ui.NewSignal(task.Title), task.Role, slices.Clone(task.DependsOn)})
	}
	if len(a.flow.plan) == 0 {
		a.flow.addTask(f)
	}
	a.goFlow("editPlan")
}

func (w *flowWorkspace) addTask(f *config.Flow) {
	if len(w.plan) >= 12 {
		return
	}
	for i := 1; ; i++ {
		id := fmt.Sprintf("task%d", i)
		if !slices.ContainsFunc(w.plan, func(row planRow) bool { return row.id == id }) {
			w.plan = append(w.plan, planRow{id, ui.NewSignal(""), f.Roles[1], nil})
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

func (a *App) savePlan(f *config.Flow) {
	var tasks []config.FlowTask
	for _, row := range a.flow.plan {
		tasks = append(tasks, config.FlowTask{ID: row.id, Title: strings.TrimSpace(row.title.Peek()), Role: row.role, DependsOn: slices.Clone(row.deps)})
	}
	if !validPlan(tasks) {
		a.toast(a.t("flow.invalidPlan"))
		return
	}
	f.Tasks, f.State, f.Error = tasks, "confirm", ""
	a.flow.plan = nil
	a.savePreferences()
	a.showFlow(f)
}

func (a *App) renderPlanEditor(p components.Palette, f *config.Flow) {
	w := &a.flow
	refresh := func() { bumpSig(a.sig.flowRev) }
	ui.Text(f.Goal).Style(s.TextColor(p.Text), s.FontSize(16), s.Width(s.Fill))
	ui.Text(a.t("flow.planHelp")).Style(s.TextColor(p.TextSecondary), s.FontSize(13), s.Width(s.Fill))
	for i := range w.plan {
		row := &w.plan[i]
		key := "plan-" + row.id
		components.Card(p).Key(key).Style(s.Padding(14), s.Gap(10)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
				flowLabel(p, row.id)
				ui.Box().Style(s.Grow(1))
				components.IconButton(p, a.t("flow.up"), icons.arrowUp, false).Key(key + "-up").Disabled(i == 0).OnClick(func() { w.moveTask(i, -1); refresh() })
				components.IconButton(p, a.t("flow.down"), icons.arrowDown, false).Key(key + "-down").Disabled(i+1 == len(w.plan)).OnClick(func() { w.moveTask(i, 1); refresh() })
				components.IconButton(p, a.t("approval.delete"), icons.trash, false).Key(key + "-remove").Disabled(len(w.plan) == 1).OnClick(func() { w.removeTask(i); refresh() })
			})
			components.TextField(p, key+"-title", row.title, a.t("flow.taskTitle"))
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				a.pickFlowRole(p, key+"-role", &row.role, nil)
				ui.Box().Style(s.Grow(1))
				ui.Dynamic(func() {
					var deps []flowOption
					for _, other := range w.plan {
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
					flowPicker(p, key+"-deps", a.t("flow.dependencies"), deps, func(id string) {
						if j := slices.Index(row.deps, id); j >= 0 {
							row.deps = slices.Delete(row.deps, j, j+1)
						} else {
							row.deps = append(row.deps, id)
						}
						refresh()
					})
				})
			})
		})
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		components.SecondaryButton(p, a.t("flow.addTask"), icons.plus).Key("plan-add").Disabled(len(w.plan) >= 12).OnClick(func() { w.addTask(f); refresh() })
		ui.Box().Style(s.Grow(1))
		components.GhostButton(p, a.t("rename.cancel"), nil, p.TextSecondary, false).Key("plan-cancel").OnClick(func() { w.plan = nil; a.showFlow(f) })
		components.PrimaryButton(p, a.t("flow.savePlan"), icons.check).Key("plan-save").OnClick(func() { a.savePlan(f) })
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
		flowPicker(p, "flow-parallel", fmt.Sprint(workerLimit(f)), limits, func(v string) { fmt.Sscan(v, &f.Parallel); changed() })
		ui.Box().Style(s.Grow(1))
		flowLabel(p, a.t("flow.backup"))
		opts := []flowOption{{"", a.t("flow.off")}}
		for _, agent := range a.selectableAgents() {
			opts = append(opts, flowOption{string(agent.Provider), agent.Label})
		}
		flowPicker(p, "flow-backup", f.Fallback, opts, func(v string) { f.Fallback = v; changed() })
	})
	if f.Fallback != "" {
		ui.Text(a.t("flow.backupHint")).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(p.TextSecondary))
	}
}
