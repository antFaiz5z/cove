package coveui

import (
	"slices"
	"strings"

	"cove/internal/components"
	"cove/internal/config"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) renderFlowAdvice(p components.Palette, f *config.Flow, scope string) {
	var tasks []config.FlowTask
	problem := f.Error
	if f.ToolPlan != "" {
		var err error
		tasks, err = a.revisedTasks(f)
		if err != nil {
			problem = err.Error()
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Icon(icons.chatIcon).Style(s.FontSize(16), s.TextColor(p.TextSecondary))
		flowLabel(p, a.t("flow.advice"))
	})
	ui.ScrollView().Key(scope+"-advice").Style(s.Width(s.Fill), s.MaxHeight(232), s.Gap(8)).Children(func() {
		agentHintText(p, a.t("flow.helpRequest")+" · "+helpSummary(f))
		ui.Text(f.Advice).Style(s.Width(s.Fill), s.FontSize(14), s.TextColor(p.Text))
		if problem != "" && problem != f.Advice {
			ui.Text(problem).Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(p.Danger))
		}
		for i, task := range tasks {
			// revisedTasks preserves the original order and appends new tasks.
			var before *config.FlowTask
			if i < len(f.Tasks) {
				before = &f.Tasks[i]
				if before.Title == task.Title && before.Role.Equal(task.Role) && slices.Equal(before.ScopePaths, task.ScopePaths) && slices.Equal(before.DependsOn, task.DependsOn) {
					continue
				}
			}
			a.renderTaskChange(p, scope+"-proposal-"+task.ID, before, task)
		}
	})
	components.Divider(p)
	busy := a.flowBusy(f) || f.Archived
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.End), s.Wrap(true), s.Gap(8)).Children(func() {
		components.GhostButton(p, a.t("flow.dismissAdvice"), nil, p.TextSecondary, false).Key(scope + "-dismiss").Disabled(busy).OnClick(func() { a.resolveAssistance(f, false) })
		components.PrimaryButton(p, a.t("flow.applyAdvice"), icons.check).Key(scope + "-apply").Disabled(busy || problem != "").OnClick(func() { a.resolveAssistance(f, true) })
	})
}

func (a *App) renderTaskChange(p components.Palette, key string, before *config.FlowTask, task config.FlowTask) {
	open := ui.NewSignal(false)
	label, color := a.t("flow.newTask"), p.Success
	if before != nil {
		label, color = a.t("flow.updatedTask"), p.Link
	}
	owner := func(role config.AgentRole) string {
		if role.Name != "" {
			return role.Name
		}
		return modelLabelFor(Provider(role.Provider))
	}
	title, _, _ := strings.Cut(task.Title, " — ")
	ui.Column().Key(key).Style(s.Width(s.Fill), s.Background(p.SurfaceMuted), s.Radius(components.RadiusControl)).Children(func() {
		ui.ButtonBase().Key(key+"-toggle").Label(label+" · "+task.ID).Tooltip(tooltipText(task.ID+" · "+task.Title)).Style(
			s.Width(s.Fill), s.Align(s.Center), s.Padding(8, 10), s.Gap(8), s.Radius(components.RadiusControl), s.Cursor(s.CursorPointer),
			s.Hover(s.Background(p.SurfaceHover)), s.Focused(s.Background(p.SurfaceActive)), components.HoverTransition,
		).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
			components.AnimatedChevron(icons.chevronR, open, 12, p.TextSecondary)
			ui.Text(label).Style(s.FontSize(12), s.TextColor(color), s.NoShrink(true))
			ui.Text(title).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(13), s.FontWeight(components.WeightMedium), s.TextColor(p.Text))
			renderProviderIcon(Provider(task.Role.Provider), 14, p)
			agentCaption(p, truncateRunes(owner(task.Role), 18))
		})
		ui.Show(open.Get, func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, 12, 12, 30), s.Gap(6)).Children(func() {
				deps := func(t config.FlowTask) string {
					if len(t.DependsOn) == 0 {
						return "—"
					}
					return strings.Join(t.DependsOn, ", ")
				}
				description := task.Title
				dependencies := deps(task)
				assignee := joinNotificationParts(owner(task.Role), task.Role.Model)
				if before != nil {
					if before.Title != task.Title {
						description = before.Title + " → " + description
					}
					if !before.Role.Equal(task.Role) {
						assignee = joinNotificationParts(owner(before.Role), before.Role.Model) + " → " + assignee
					}
					if !slices.Equal(before.DependsOn, task.DependsOn) {
						dependencies = deps(*before) + " → " + dependencies
					}
				}
				agentHintText(p, task.ID+" · "+description)
				if task.Role.Model != "" || (before != nil && !before.Role.Equal(task.Role)) {
					agentHintText(p, a.t("flow.role")+" · "+assignee)
				}
				ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					agentCaption(p, a.t("flow.dependencies"))
					ui.Text(dependencies).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.Font(p.EffectiveMonoFont()), s.TextColor(p.Text))
				})
			})
		})
	})
}
