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

func flowTextArea(p components.Palette, key string, value *ui.Signal[string], hint string) {
	ui.TextAreaBase(value).Placeholder(hint).Lines(3, 8).Key(key).Style(s.Width(s.Fill), s.Padding(12), s.FontSize(13), s.TextColor(p.Text), s.PlaceholderColor(p.TextMuted), s.Background(p.Background), s.BorderWidth(1), s.BorderColor(p.Border), s.Radius(components.RadiusControl))
}

func flowLabel(p components.Palette, text string) {
	ui.Text(text).Style(s.FontSize(13), s.FontWeight(components.WeightMedium), s.TextColor(p.Text))
}

func (a *App) defaultRole() config.AgentRole {
	opt := a.preferredAgent(a.selectableAgents())
	return config.AgentRole{Provider: string(opt.Provider), Model: a.DefaultModels[opt.Provider]}
}

func (a *App) editRole(role config.AgentRole) {
	w := &a.flow
	if role.Provider == "" {
		role = a.defaultRole()
		if role.Provider == "" {
			role.Provider = string(availableModels[0].Provider)
		}
	}
	w.inlineRole = w.page == "new"
	if w.inlineRole {
		w.draft.Goal = w.prompt.Peek()
	}
	w.role = role
	w.name = ui.NewSignal(role.Name)
	w.prompt = ui.NewSignal(role.Prompt)
	w.model = ui.NewSignal(role.Model)
	a.goFlow("role")
}

func (a *App) renderFlowRoles(p components.Palette) {
	ui.Text(a.t("flow.roleHint")).Style(s.TextColor(p.TextSecondary), s.FontSize(13), s.Width(s.Fill))
	for _, role := range a.flow.roles {
		components.Card(p).Key("role-"+role.ID).Style(s.Padding(16), s.Gap(9)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				renderProviderIcon(Provider(role.Provider), 18, p)
				flowLabel(p, role.Name)
				ui.Text(modelLabelFor(Provider(role.Provider))+"  "+role.Model).Style(s.FontSize(12), s.TextColor(p.TextMuted), s.Grow(1), s.SingleLine(true))
				components.IconButton(p, a.t("approval.edit"), icons.edit, false).Key("edit-" + role.ID).OnClick(func() { a.editRole(role) })
				a.flowConfirm(p, "delete-"+role.ID, a.t("approval.delete"), func() {
					a.flow.roles = slices.DeleteFunc(a.flow.roles, func(r config.AgentRole) bool { return r.ID == role.ID })
					a.flowChanged()
				})
			})
			ui.Text(role.Prompt).Style(s.FontSize(13), s.TextColor(p.TextSecondary), s.Width(s.Fill))
		})
	}
	for _, key := range []string{"lead", "front", "back", "review"} {
		ui.Row().Key("preset-"+key).Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			flowLabel(p, a.t("flow."+key))
			ui.Box().Style(s.Grow(1))
			components.SecondaryButton(p, a.t("flow.copyRole"), icons.copyIcon).Key("copy-" + key).OnClick(func() {
				role := a.defaultRole()
				role.Name = a.t("flow." + key)
				instruction := key
				if instruction == "lead" {
					instruction = "plan"
				}
				role.Prompt = a.t("flow.instruction." + instruction)
				a.editRole(role)
			})
		})
	}
}

func (a *App) closeRoleEditor() {
	if a.flow.inlineRole {
		a.flow.inlineRole = false
		a.flow.prompt = ui.NewSignal(a.flow.draft.Goal)
		a.goFlow("new")
		return
	}
	a.goFlow("roles")
}

const roleAgentWidth = 304

func (a *App) renderRoleAgentOption(p components.Palette, opt modelOption, selected bool, pick func(Provider)) {
	row := ui.ButtonBase().Key("role-provider-"+string(opt.Provider)).Label(opt.Label).Style(
		s.Width(s.Fill), s.Height(34), s.Padding(0, 10), s.Align(s.Center), s.Gap(10), s.Radius(8),
		s.Cursor(s.CursorPointer), s.Hover(s.Background(p.SurfaceHover)), s.Focused(s.Background(p.SurfaceHover)),
		components.HoverTransition,
	).OnClick(func() { pick(opt.Provider) })
	if selected {
		row.Style(s.Background(p.SurfaceActive))
	}
	row.Children(func() {
		renderProviderIcon(opt.Provider, 16, p)
		ui.Text(opt.Label).Style(s.Grow(1), s.TextColor(p.Text), s.FontSize(13), s.SingleLine(true))
		if known, installed := a.isCLIInstalled(opt.Provider); known && !installed {
			ui.Text(a.t("cli.missing")).Style(s.TextColor(p.TextMuted), s.FontSize(11))
		} else if !a.EnabledAgents[opt.Provider] {
			ui.Text(a.t("flow.disabledAgent")).Style(s.TextColor(p.TextMuted), s.FontSize(11))
		}
		if selected {
			ui.Icon(icons.check).Style(s.FontSize(14), s.TextColor(p.Text))
		}
	})
}

func (a *App) renderRoleAgentPicker(p components.Palette) {
	w := &a.flow
	current := Provider(w.role.Provider)
	open := ui.NewSignal(false)
	label := modelLabelFor(current)
	trigger := ui.ButtonBase().Key("role-provider").Label(label).Style(
		s.Width(roleAgentWidth), s.Height(38), s.Padding(0, 12), s.Gap(10), s.Align(s.Center),
		s.Radius(components.RadiusControl), s.Background(p.Background), s.BorderWidth(1), s.BorderColor(p.Border),
		s.Cursor(s.CursorPointer), s.Hover(s.Background(p.SurfaceHover), s.BorderColor(p.BorderStrong)),
		s.Focused(s.BorderColor(p.BorderStrong)), components.HoverTransition,
	).OnClick(func() { open.Set(!open.Peek()) })
	trigger.Children(func() {
		renderProviderIcon(current, 17, p)
		ui.Text(label).Style(s.Grow(1), s.FontSize(13), s.TextColor(p.Text), s.SingleLine(true))
		ui.Icon(icons.chevronD).Style(s.FontSize(14), s.TextColor(p.TextSecondary))
	})
	pick := func(provider Provider) {
		open.Set(false)
		if current == provider {
			return
		}
		w.role.Provider = string(provider)
		w.model.Set(a.DefaultModels[provider])
		bumpSig(a.sig.flowRev)
	}
	ui.PopoverBase(trigger, open, func(panel ui.Element) {
		query := ui.NewSignal("")
		panel.Key("role-provider-options").Style(components.MenuSurface(p), s.Width(roleAgentWidth), s.Padding(6), s.Gap(6)).Children(func() {
			components.SearchInput(p, query, a.t("flow.findAgent"), icons.search).Key("role-provider-search").AutoFocus()
			ui.Dynamic(func() {
				q := strings.ToLower(strings.TrimSpace(query.Get()))
				// Start each filtered result set at the top, even after scrolling the full list.
				ui.ScrollView().Key("role-provider-list-"+q).Style(s.Width(s.Fill), s.MaxHeight(238)).Children(func() {
					count := 0
					for _, opt := range availableModels {
						if !strings.Contains(strings.ToLower(opt.Label+" "+opt.CLI), q) {
							continue
						}
						count++
						a.renderRoleAgentOption(p, opt, opt.Provider == current, pick)
					}
					if count == 0 {
						ui.Text(a.t("flow.noAgents")).Style(s.Padding(12), s.FontSize(13), s.TextColor(p.TextMuted))
					}
				})
			})
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 6, EdgeMargin: 8})
}

func (a *App) renderRoleEditor(p components.Palette) {
	w := &a.flow
	field := func(label string, content func(), width s.Attr) {
		ui.Column().Style(width, s.MinWidth(0), s.Gap(8)).Children(func() {
			flowLabel(p, a.t(label))
			content()
		})
	}
	field("flow.name", func() {
		components.TextField(p, "flow-name", w.name, a.t("flow.roleExample")).Style(s.Height(38))
	}, s.Width(s.Fill))
	ui.Row().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
		field("newWorktree.agentLabel", func() { a.renderRoleAgentPicker(p) }, s.Width(roleAgentWidth))
		field("model.pickerTitle", func() {
			components.TextField(p, "flow-model", w.model, a.t("flow.model")).Style(s.Height(38))
		}, s.Grow(1))
	})
	field("flow.prompt", func() {
		flowTextArea(p, "flow-prompt", w.prompt, a.t("flow.promptHint"))
	}, s.Width(s.Fill))
	ui.Row().Style(s.Gap(8), s.Width(s.Fill), s.Justify(s.End)).Children(func() {
		components.SecondaryButton(p, a.t("rename.cancel"), nil).OnClick(a.closeRoleEditor)
		components.PrimaryButton(p, a.t("flow.saveRole"), icons.check).Key("save-role").OnClick(func() {
			r := w.role
			r.Name = strings.TrimSpace(w.name.Peek())
			r.Model = strings.TrimSpace(w.model.Peek())
			r.Prompt = strings.TrimSpace(w.prompt.Peek())
			if r.Name == "" || r.Prompt == "" || r.Provider == "" || slices.ContainsFunc(w.roles, func(v config.AgentRole) bool { return v.ID != r.ID && strings.EqualFold(v.Name, r.Name) }) {
				a.toast(a.t("flow.invalidRole"))
				return
			}
			if r.ID == "" {
				r.ID = a.nextID("role")
				w.roles = append(w.roles, r)
			} else {
				for i, v := range w.roles {
					if v.ID == r.ID {
						w.roles[i] = r
					}
				}
			}
			a.savePreferences()
			a.closeRoleEditor()
		})
	})
}

func (a *App) editFlow(original *config.Flow, source *Thread) {
	w := &a.flow
	d := config.Flow{RepoID: w.project}
	if original != nil {
		d = *original
		if d.State != "draft" && d.State != "pending" {
			d.ID = ""
		}
	} else {
		for i := range d.Roles {
			d.Roles[i] = a.defaultRole()
		}
		if source != nil {
			d.RepoID = source.RepoID
			d.Source = source.ID
			for i := len(source.Messages) - 1; i >= 0; i-- {
				if source.Messages[i].IsUser {
					d.Goal = source.Messages[i].Text
					break
				}
			}
		}
	}
	for _, repo := range a.Repos {
		if !repo.NonGit && !repo.IsDemo && (d.RepoID == "" || d.RepoID == repo.ID) {
			d.RepoID = repo.ID
			if d.Base == "" {
				d.Base = a.preferredBaseBranch(repo)
			}
			break
		}
	}
	w.draft = d
	w.prompt = ui.NewSignal(d.Goal)
	w.check = ui.NewSignal(d.CheckCommand)
	a.goFlow("new")
}

func (a *App) pickFlowRole(p components.Palette, key string, slot *config.AgentRole, onPick func()) {
	options := []flowOption{}
	for _, r := range a.flow.roles {
		options = append(options, flowOption{r.ID, r.Name + " · " + modelLabelFor(Provider(r.Provider))})
	}
	for _, opt := range a.selectableAgents() {
		options = append(options, flowOption{string(opt.Provider), opt.Label})
	}
	id := slot.ID
	if id == "" {
		id = slot.Provider
	}
	if strings.HasPrefix(key, "reassign-") {
		id = a.t("flow.reassign")
	}
	if id == "" {
		id = a.t("flow.agentRequired")
	}
	flowPicker(p, key, id, options, func(v string) {
		*slot = config.AgentRole{Provider: v, Model: a.DefaultModels[Provider(v)]}
		for _, r := range a.flow.roles {
			if r.ID == v {
				*slot = r
			}
		}
		if onPick != nil {
			onPick()
		}
		bumpSig(a.sig.flowRev)
	})
}
func (a *App) renderRolePickers(p components.Palette, roles *[4]config.AgentRole, f *config.Flow) {
	type assignment struct {
		label string
		role  *config.AgentRole
	}
	var assignments []assignment
	for i, k := range []string{"lead", "front", "back", "review"} {
		if f != nil && len(f.Tasks) > 0 && (i == flowFront || i == flowBack) {
			continue
		}
		assignments = append(assignments, assignment{a.t("flow." + k), &roles[i]})
	}
	if f != nil {
		for i := range f.Tasks {
			task := &f.Tasks[i]
			if !task.Step.Done || (f.Phase == "fix" && f.RepairOwner == task.ID) {
				assignments = append(assignments, assignment{task.ID, &task.Role})
			}
		}
	}
	for i, item := range assignments {
		slot := item.role
		ui.Row().Key(fmt.Sprint("slot-", i)).Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9)).Children(func() {
			if slot.Provider != "" {
				renderProviderIcon(Provider(slot.Provider), 16, p)
			}
			flowLabel(p, item.label)
			ui.Box().Style(s.Grow(1))
			a.pickFlowRole(p, fmt.Sprint("assign-", i), slot, func() {
				if f == nil {
					return
				}
				for j := range firstTask + len(f.Tasks) {
					step := stepAt(f, j)
					if !step.Running && !step.Done && roleSlot(f, j) == slot {
						step.Backup = ""
					}
				}
				a.savePreferences()
			})
		})
	}
}

func (a *App) renderFlowEditor(p components.Palette) {
	w := &a.flow
	d := &w.draft
	var repos []flowOption
	for _, r := range a.Repos {
		if r.isGitRepo() && !r.IsDemo {
			repos = append(repos, flowOption{r.ID, r.Name})
		}
	}
	ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
		if len(repos) == 0 {
			ui.Text(a.t("flow.repoRequired")).Style(s.FontSize(13), s.TextColor(p.Warning))
			components.SecondaryButton(p, a.t("sidebar.addRepoTitle"), icons.folder).OnClick(func() { a.goFlow(""); a.addLocalRepoDialog() })
			return
		}
		flowPicker(p, "flow-repo", d.RepoID, repos, func(id string) {
			if id != d.RepoID {
				d.Source = ""
			}
			d.RepoID = id
			d.Base = a.preferredBaseBranch(*a.repoByID(id))
			bumpSig(a.sig.flowRev)
		})
		if repo := a.repoByID(d.RepoID); repo != nil {
			var branches []flowOption
			for _, b := range a.repoBranches(*repo) {
				branches = append(branches, flowOption{b, b})
			}
			flowPicker(p, "flow-branch", d.Base, branches, func(v string) { d.Base = v; bumpSig(a.sig.flowRev) })
		}
	})
	flowTextArea(p, "flow-goal", w.prompt, a.t("flow.goal"))
	components.TextField(p, "flow-check", w.check, a.t("flow.command"))
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
		flowLabel(p, a.t("flow.roles"))
		components.SecondaryButton(p, a.t("flow.newRole"), icons.plus).Key("inline-role").OnClick(func() { a.editRole(config.AgentRole{}) })
	})
	components.Card(p).Style(s.Padding(16), s.Gap(10)).Children(func() { a.renderRolePickers(p, &d.Roles, nil) })
	a.renderRunOptions(p, d)
	ui.Text(a.t("flow.teamHint")).Style(s.FontSize(12), s.TextColor(p.TextMuted), s.Width(s.Fill))
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		components.GhostButton(p, a.t("rename.cancel"), nil, p.TextSecondary, false).OnClick(func() { a.goFlow("center") })
		ui.Box().Style(s.Grow(1))
		for _, item := range []struct{ key, state string }{{"saveDraft", "draft"}, {"later", "pending"}, {"manual", "manual"}, {"planFirst", "plan"}, {"launch", "build"}} {
			var b ui.Element
			if item.state == "build" {
				b = components.PrimaryButton(p, a.t("flow."+item.key), icons.send)
			} else {
				b = components.SecondaryButton(p, a.t("flow."+item.key), nil)
			}
			b.Key("flow-" + item.key).OnClick(func() { a.submitFlow(item.state) })
		}
	})
}

func (a *App) submitFlow(state string) {
	w := &a.flow
	d := w.draft
	repo := a.repoByID(d.RepoID)
	if repo == nil || repo.IsDemo || repo.NonGit {
		a.toast(a.t("flow.repoRequired"))
		return
	}
	goal := strings.TrimSpace(w.prompt.Peek())
	if goal == "" {
		a.toast(a.t("flow.goal"))
		return
	}
	if state != "draft" {
		for _, r := range d.Roles {
			if !a.canSelectAgent(Provider(r.Provider)) {
				a.toast(a.t("flow.agentRequired"))
				return
			}
		}
	}
	var f *config.Flow
	for _, x := range w.runs {
		if x.ID == d.ID {
			f = x
			break
		}
	}
	if f == nil {
		f = a.newFlow(*repo, goal, d.Roles)
	}
	f.Parallel, f.Fallback = d.Parallel, d.Fallback
	f.Goal = goal
	f.CheckCommand = strings.TrimSpace(w.check.Peek())
	f.RepoID = repo.ID
	f.Base = d.Base
	f.Roles = d.Roles
	f.Source = d.Source
	w.filter = ""
	w.project = ""
	w.search.Set("")
	if state == "manual" {
		f.State = "draft"
		a.savePreferences()
		a.showFlow(f)
		a.editPlan(f)
		return
	}
	if state == "draft" || state == "pending" {
		f.State = state
		a.savePreferences()
		a.goFlow("center")
		return
	}
	a.showFlow(f)
	a.startFlow(f, state)
}
