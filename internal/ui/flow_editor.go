package coveui

import (
	"fmt"
	"slices"
	"strings"

	"cove/internal/agent"
	"cove/internal/components"
	"cove/internal/config"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func flowTextArea(p components.Palette, key string, value *ui.Signal[string], hint string) *ui.TextAreaElement {
	el := ui.TextAreaBase(value).Placeholder(hint).Lines(3, 8)
	el.Key(key).Label(hint).Style(
		s.Width(s.Fill), s.Padding(12), s.FontSize(13),
		s.TextColor(p.Text), s.PlaceholderColor(p.TextMuted),
		s.Background(p.Background), s.BorderWidth(1), s.BorderColor(p.Border),
		s.Radius(components.RadiusControl),
		s.Hover(s.BorderColor(p.BorderStrong)),
		s.Focused(s.BorderColor(p.BorderStrong)),
		components.HoverTransition,
	)
	return el
}

func flowLabel(p components.Palette, text string) {
	ui.Text(text).Style(s.FontSize(13), s.FontWeight(components.WeightMedium), s.TextColor(p.Text))
}

func (a *App) defaultRole() config.AgentRole {
	opt := a.preferredAgent(a.selectableAgents())
	return config.AgentRole{Provider: string(opt.Provider), Model: a.DefaultModels[opt.Provider]}
}

type roleForm struct {
	role                        config.AgentRole
	name, prompt, model, effort *ui.Signal[string]
}

func newRoleForm(role config.AgentRole) roleForm {
	return roleForm{
		role:   role.Clone(),
		name:   ui.NewSignal(role.Name),
		prompt: ui.NewSignal(role.Prompt),
		model:  ui.NewSignal(role.Model),
		effort: ui.NewSignal(role.Effort),
	}
}

func parseFlowCheckCommands(raw string) (string, []string) {
	var cmds []string
	for line := range strings.SplitSeq(raw, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			cmds = append(cmds, trimmed)
		}
	}
	if len(cmds) == 0 {
		return "", nil
	}
	if len(cmds) == 1 {
		return cmds[0], nil
	}
	return cmds[0], cmds
}

func (a *App) editRole(role config.AgentRole) {
	w := &a.flow
	if role.Provider == "" {
		role = a.presetRole()
	}
	w.inlineRole = w.page == "new"
	if w.inlineRole {
		w.draft.Goal = w.prompt.Peek()
	}
	w.roleForm = newRoleForm(role)
	a.goFlow("role")
}

func (a *App) closeRoleEditor() {
	if a.flow.inlineRole {
		a.flow.inlineRole = false
		a.flow.prompt = ui.NewSignal(a.flow.draft.Goal)
		a.goFlow("new")
		return
	}
	a.goFlow("agents")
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

func (a *App) renderRoleAgentPicker(p components.Palette, w *roleForm, refresh func()) {
	current := Provider(w.role.Provider)
	open := a.flowPickerOpen("role-provider")
	label := modelLabelFor(current)
	trigger := ui.ButtonBase().Key("role-provider").Label(label).Style(
		s.Width(roleAgentWidth), s.Height(38), s.Padding(0, 12), s.Gap(10), s.Align(s.Center),
		s.Radius(components.RadiusControl),
		s.Background(func() s.Color {
			if open.Get() {
				return p.SurfaceMuted
			}
			return p.Background
		}),
		s.BorderWidth(1),
		s.BorderColor(func() s.Color {
			if open.Get() {
				return p.BorderStrong
			}
			return p.Border
		}),
		s.Cursor(s.CursorPointer), s.Hover(s.Background(p.SurfaceHover), s.BorderColor(p.BorderStrong)),
		s.Focused(s.BorderColor(p.BorderStrong)), components.PressScale(0.99), components.HoverTransition,
	).OnClick(func() { open.Set(!open.Peek()) })
	trigger.Children(func() {
		renderProviderIcon(current, 17, p)
		ui.Text(label).Style(s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(p.Text), s.SingleLine(true))
		ui.Icon(icons.chevronD).Style(
			s.FontSize(14), s.TextColor(p.TextSecondary), s.NoShrink(true),
			s.Rotate(func() float32 {
				if open.Get() {
					return 180
				}
				return 0
			}),
			ui.Animate(&ui.Transition{Animation: components.AnimSpring, Pose: true}),
		)
	})
	pick := func(provider Provider) {
		open.Set(false)
		if current == provider {
			return
		}
		w.role.Provider = string(provider)
		w.model.Set(a.DefaultModels[provider])
		if w.effort != nil {
			w.effort.Set("")
		}
		refresh()
	}
	ui.PopoverBase(trigger, open, func(panel ui.Element) {
		query := ui.NewSignal("")
		panel.Key("role-provider-options").Style(components.MenuSurface(p), components.PopoverDownTransition, s.Width(roleAgentWidth), s.Padding(6), s.Gap(6)).Children(func() {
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
	a.roleFields(p, &a.flow.roleForm, func() { bumpSig(a.sig.flowRev) }, a.closeRoleEditor, func(r config.AgentRole) {
		if !a.flow.inlineRole {
			a.flow.library.roleID = r.ID
			a.flow.library.provider = Provider(r.Provider)
		}
		a.closeRoleEditor()
	})
}

func (a *App) roleFields(p components.Palette, w *roleForm, refresh, cancel func(), saved func(config.AgentRole)) {
	field := func(label string, content func(), width s.Attr) {
		ui.Column().Style(width, s.MinWidth(0), s.Gap(8)).Children(func() {
			flowLabel(p, a.t(label))
			content()
		})
	}
	field("flow.name", func() {
		components.TextField(p, "flow-name", w.name, a.t("flow.roleExample")).Label(a.t("flow.roleExample")).Style(s.Height(38))
	}, s.Width(s.Fill))
	ui.Row().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
		field("newWorktree.agentLabel", func() { a.renderRoleAgentPicker(p, w, refresh) }, s.Width(roleAgentWidth))
		field("model.pickerTitle", func() {
			a.renderRoleModel(p, w)
		}, s.Grow(1))
	})
	a.renderRoleEffortRow(p, w)
	field("flow.prompt", func() {
		flowTextArea(p, "flow-prompt", w.prompt, a.t("flow.promptHint"))
	}, s.Width(s.Fill))
	ui.Row().Style(s.Gap(8), s.Width(s.Fill), s.Justify(s.End)).Children(func() {
		components.SecondaryButton(p, a.t("rename.cancel"), nil).OnClick(cancel)
		components.PrimaryButton(p, a.t("flow.saveRole"), icons.check).Key("save-role").OnClick(func() {
			r := w.role.Clone()
			r.Name = strings.TrimSpace(w.name.Peek())
			r.Model = strings.TrimSpace(w.model.Peek())
			if w.effort != nil {
				r.Effort = strings.TrimSpace(w.effort.Peek())
			}
			r.Prompt = strings.TrimSpace(w.prompt.Peek())
			if r.Name == "" || r.Prompt == "" || r.Provider == "" || slices.ContainsFunc(a.flow.roles, func(v config.AgentRole) bool { return v.ID != r.ID && strings.EqualFold(v.Name, r.Name) }) {
				a.toast(a.t("flow.invalidRole"))
				return
			}
			if r.ID == "" {
				r.ID = a.nextID("role")
				a.flow.roles = append(a.flow.roles, r)
			} else {
				for i, v := range a.flow.roles {
					if v.ID == r.ID {
						a.flow.roles[i] = r
					}
				}
			}
			a.savePreferences()
			saved(r)
		})
	})
}

func (a *App) editFlow(original *config.Flow, source *Thread) {
	w := &a.flow
	d := config.Flow{RepoID: w.project, Autonomy: config.AutonomyStrict}
	if original != nil {
		d = cloneFlow(original)
		if d.State != "draft" && d.State != "pending" {
			// Copy the plan and its assignments, never progress, branch or PR identity.
			d = config.Flow{RepoID: d.RepoID, Base: d.Base, Goal: d.Goal, Autonomy: d.Autonomy, Roles: d.Roles, Workers: d.Workers, Tester: d.Tester, TeamName: d.TeamName, TeamInstructions: d.TeamInstructions, Tasks: d.Tasks, CheckCommand: d.CheckCommand, CheckCommands: d.CheckCommands, Parallel: d.Parallel, TokenBudget: d.TokenBudget, Fallback: d.Fallback}
			for i := range d.Tasks {
				d.Tasks[i].Step = config.FlowStep{}
				d.Tasks[i].Integrated = false
			}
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
	w.check = ui.NewSignal(strings.Join(flowCommands(&d), "\n"))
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
	if slot.ID != "" && slot.Name != "" && !slices.ContainsFunc(a.flow.roles, slot.Equal) {
		id = slot.Name + " · " + modelLabelFor(Provider(slot.Provider))
	}
	if strings.HasPrefix(key, "reassign-") {
		id = a.t("flow.reassign")
	}
	if id == "" {
		id = a.t("flow.agentRequired")
	}
	a.flowPicker(p, key, id, options, func(v string) {
		*slot = config.AgentRole{Provider: v, Model: a.DefaultModels[Provider(v)]}
		for _, r := range a.flow.roles {
			if r.ID == v {
				*slot = r.Clone()
			}
		}
		if onPick != nil {
			onPick()
		}
		bumpSig(a.sig.flowRev)
	})
}

func (a *App) pickWorkerRole(p components.Palette, key string, slot *config.AgentRole, f *config.Flow, onPick func()) {
	var workers []config.TeamWorker
	if f != nil {
		workers = confirmedWorkers(f)
	}
	if len(workers) == 0 {
		a.pickFlowRole(p, key, slot, onPick)
		return
	}
	id := a.t("flow.agentRequired")
	var options []flowOption
	for _, w := range workers {
		options = append(options, flowOption{w.ID, a.workerName(w) + " · " + providerDisplayName(Provider(w.Role.Provider))})
		if w.Role.Equal(*slot) {
			id = w.ID
		}
	}
	if strings.HasPrefix(key, "reassign-") {
		id = a.t("flow.reassign")
	}
	a.flowPicker(p, key, id, options, func(v string) {
		for _, w := range workers {
			if w.ID == v {
				*slot = w.Role.Clone()
				if onPick != nil {
					onPick()
				}
				bumpSig(a.sig.flowRev)
				return
			}
		}
	})
}

func (a *App) renderRolePickers(p components.Palette, roles *[4]config.AgentRole, f *config.Flow) {
	type assignment struct {
		label string
		role  *config.AgentRole
		team  *config.Flow
	}
	var assignments []assignment
	for i, k := range []string{"lead", "front", "back", "review"} {
		if f != nil && (len(f.Tasks) > 0 || len(f.Workers) > 0) && (i == flowFront || i == flowBack) {
			continue
		}
		assignments = append(assignments, assignment{a.t("flow." + k), &roles[i], nil})
	}
	if f != nil && len(f.Tasks) == 0 {
		for i, w := range f.Workers {
			assignments = append(assignments, assignment{a.workerTitle(w), &f.Workers[i].Role, nil})
		}
	}
	if f != nil && f.Tester != nil {
		assignments = append(assignments, assignment{a.t("team.tester"), f.Tester, nil})
	}
	if f != nil {
		for i := range f.Tasks {
			task := &f.Tasks[i]
			if !task.Step.Done || (f.Phase == "fix" && f.RepairOwner == task.ID) {
				slot := &task.Role
				if f.Phase == "fix" && f.RepairOwner == task.ID {
					slot = roleSlot(f, flowFix)
				}
				assignments = append(assignments, assignment{truncateRunes(task.ID+" · "+task.Title, 32), slot, f})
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
			a.pickWorkerRole(p, fmt.Sprint("assign-", i), slot, item.team, func() {
				if f == nil || f == &a.flow.draft {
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
	if len(repos) == 0 {
		components.Inset(p).Key("flow-no-repos").Style(s.Padding(12, 14), s.Gap(10)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Wrap(true)).Children(func() {
				ui.Box().Style(
					s.Width(32), s.Height(32), s.Radius(8),
					s.Background(p.WarningBg), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
				).Children(func() {
					ui.Icon(icons.folder).Style(s.FontSize(15), s.TextColor(p.Warning))
				})
				ui.Text(a.t("flow.repoRequired")).Style(s.Grow(1), s.MinWidth(0), s.FontSize(13), s.FontWeight(components.WeightMedium), s.TextColor(p.Text))
				components.SecondaryButton(p, a.t("sidebar.addRepoTitle"), icons.folder).Key("flow-add-repo").OnClick(func() { a.goFlow(""); a.addLocalRepoDialog() })
			})
		})
	} else {
		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
			a.flowPicker(p, "flow-repo", d.RepoID, repos, func(id string) {
				if id != d.RepoID {
					d.Source = ""
					w.check.Set("")
				}
				d.RepoID = id
				if repo := a.repoByID(id); repo != nil {
					d.Base = a.preferredBaseBranch(*repo)
				} else {
					d.Base = ""
				}
				bumpSig(a.sig.flowRev)
			})
			if repo := a.repoByID(d.RepoID); repo != nil {
				var branches []flowOption
				for _, b := range a.repoBranches(*repo) {
					branches = append(branches, flowOption{b, b})
				}
				a.flowPicker(p, "flow-branch", d.Base, branches, func(v string) { d.Base = v; bumpSig(a.sig.flowRev) })
			}
		})
	}
	flowTextArea(p, "flow-goal", w.prompt, a.t("flow.goal")).OnTextKey(func(k ui.TextKey) bool {
		if k.Key == ui.KeyEnter && k.Mods&ui.Cmd != 0 {
			a.submitFlow("build")
			return true
		}
		return false
	})
	flowCheckArea := ui.TextAreaBase(w.check).Placeholder(a.t("flow.commandChainHint")).Lines(1, 4)
	flowCheckArea.Key("flow-check").Label(a.t("flow.commandChainHint")).Style(
		s.Width(s.Fill), s.Padding(10, 12), s.FontSize(13),
		s.TextColor(p.Text), s.PlaceholderColor(p.TextMuted),
		s.Background(p.Background), s.BorderWidth(1), s.BorderColor(p.Border),
		s.Radius(components.RadiusControl),
		s.Hover(s.BorderColor(p.BorderStrong)),
		s.Focused(s.BorderColor(p.BorderStrong)),
		components.HoverTransition,
	)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
		flowLabel(p, a.t("flow.roles"))
		if d.TeamName != "" {
			agentCaption(p, d.TeamName)
		}
		components.SecondaryButton(p, a.t("flow.newRole"), icons.plus).Key("inline-role").OnClick(func() { a.editRole(config.AgentRole{}) })
	})
	components.Card(p).Style(s.Padding(16), s.Gap(10)).Children(func() { a.renderRolePickers(p, &d.Roles, d) })
	if d.TeamInstructions != "" {
		flowLabel(p, a.t("team.instructions"))
		agentHintText(p, d.TeamInstructions)
	}
	a.renderRunOptions(p, d)
	hint := a.t("flow.teamHint")
	if len(d.Tasks) > 0 {
		hint = a.t("flow.savedPlan") + " · " + fmt.Sprint(len(d.Tasks))
	}
	ui.Text(hint).Style(s.FontSize(12), s.TextColor(p.TextMuted), s.Width(s.Fill))
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
		components.GhostButton(p, a.t("rename.cancel"), nil, p.TextSecondary, false).OnClick(func() { a.goFlow("center") })
		ui.Box().Style(s.Grow(1))
		for _, item := range []struct{ key, state string }{{"saveDraft", "draft"}, {"later", "pending"}, {"manual", "manual"}, {"planFirst", "plan"}, {"launch", "build"}} {
			if item.state == "plan" && len(d.Tasks) > 0 {
				continue
			}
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
		for _, r := range flowParticipants(&d) {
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
	f.TokenBudget = d.TokenBudget
	f.Parallel, f.Fallback = d.Parallel, d.Fallback
	if d.Autonomy == config.AutonomyAutoIntegrate {
		f.Autonomy = config.AutonomyAutoIntegrate
	} else {
		f.Autonomy = config.AutonomyStrict
	}
	f.Goal = goal
	f.CheckCommand, f.CheckCommands = parseFlowCheckCommands(w.check.Peek())
	f.RepoID = repo.ID
	f.Base = d.Base
	f.Roles = cloneRoles(d.Roles)
	f.TeamName, f.TeamInstructions = d.TeamName, d.TeamInstructions
	f.Workers = cloneWorkers(d.Workers)
	f.Tester = copyTester(d.Tester)
	f.Tasks = cloneTasks(d.Tasks)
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
		recordFlow(f, state, "", "")
		a.savePreferences()
		a.goFlow("center")
		return
	}
	if state == "build" && len(f.Tasks) > 0 {
		f.State = "confirm"
		recordFlow(f, "confirm", "", "")
		a.savePreferences()
		a.showFlow(f)
		return
	}
	a.showFlow(f)
	a.startFlow(f, state)
}

func (a *App) roleEffortChoice(provider Provider, modelID string) (agent.ModelChoice, bool) {
	choices := a.modelsForProvider(provider)
	target := strings.TrimSpace(modelID)
	if target == "" {
		target = strings.TrimSpace(a.DefaultModels[provider])
	}
	for _, ch := range choices {
		if matched, _ := ch.MatchesModel(target, ""); matched && len(ch.Efforts) > 0 {
			return ch, true
		}
	}
	return agent.ModelChoice{}, false
}

func (a *App) renderRoleEffortRow(p components.Palette, w *roleForm) {
	if w.effort == nil {
		return
	}
	provider := Provider(w.role.Provider)
	ui.Dynamic(func() {
		a.sig.settingsRev.Get()
		modelID := w.model.Get()
		effort := strings.TrimSpace(w.effort.Get())
		ch, hasChoices := a.roleEffortChoice(provider, modelID)
		if !hasChoices && effort == "" {
			return
		}
		active := effort
		if hasChoices && active == "" {
			for _, opt := range ch.Efforts {
				if opt.ModelID != "" && opt.ModelID == modelID {
					active = opt.Level
					break
				}
			}
		}
		opts := []flowOption{{"", a.t("model.default")}}
		seen := map[string]bool{"": true}
		for _, opt := range ch.Efforts {
			if seen[opt.Level] {
				continue
			}
			seen[opt.Level] = true
			opts = append(opts, flowOption{opt.Level, a.localizedEffortLabel(opt.Level, opt.Label)})
		}
		if active != "" && !seen[active] {
			opts = append(opts, flowOption{active, a.localizedEffortLabel(active, active)})
		}
		ui.Row().Key("role-effort-row").Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(10)).Children(func() {
			flowLabel(p, a.t("model.thinkingEffort"))
			a.flowPicker(p, "role-effort", active, opts, func(level string) {
				if level == "" {
					w.effort.Set("")
					if hasChoices {
						for _, opt := range ch.Efforts {
							if opt.ModelID != "" && opt.ModelID == w.model.Peek() {
								w.model.Set(ch.ID)
								break
							}
						}
					}
					return
				}
				if hasChoices {
					for _, opt := range ch.Efforts {
						if opt.Level == level {
							if opt.ModelID != "" {
								// Variant-encoded models (e.g. Antigravity) select via ModelID, not Effort.
								w.model.Set(opt.ModelID)
								w.effort.Set("")
							} else {
								if w.model.Peek() != "" && w.model.Peek() != ch.ID {
									w.model.Set(ch.ID)
								}
								w.effort.Set(level)
							}
							return
						}
					}
				}
				w.effort.Set(level)
			})
		})
	})
}

func (a *App) renderRoleModel(p components.Palette, w *roleForm) {
	provider := Provider(w.role.Provider)
	open := a.flowPickerOpen("role-model")
	ui.Dynamic(func() {
		a.sig.settingsRev.Get()
		choices := a.modelsForProvider(provider)
		current := w.model.Get()
		label := current
		if label == "" {
			label = a.t("model.default")
		}
		for _, ch := range choices {
			if matched, _ := ch.MatchesModel(current, ""); matched && ch.Label != "" {
				label = ch.Label
				break
			}
		}
		trigger := ui.ButtonBase().Key("role-model").Label(label).Tooltip(label).Style(
			s.Width(s.Fill), s.Height(38), s.Padding(0, 12), s.Align(s.Center), s.Gap(8),
			s.Background(func() s.Color {
				if open.Get() {
					return p.SurfaceMuted
				}
				return p.Background
			}),
			s.BorderWidth(1),
			s.BorderColor(func() s.Color {
				if open.Get() {
					return p.BorderStrong
				}
				return p.Border
			}),
			s.Radius(components.RadiusControl), s.Cursor(s.CursorPointer),
			s.Hover(s.Background(p.SurfaceHover), s.BorderColor(p.BorderStrong)),
			s.Focused(s.BorderColor(p.BorderStrong)),
			components.PressScale(0.99), components.HoverTransition,
		).OnClick(func() { open.Set(!open.Peek()) })
		trigger.Children(func() {
			ui.Text(label).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(13), s.TextColor(p.Text))
			ui.Icon(icons.chevronD).Style(
				s.FontSize(14), s.TextColor(p.TextSecondary), s.NoShrink(true),
				s.Rotate(func() float32 {
					if open.Get() {
						return 180
					}
					return 0
				}),
				ui.Animate(&ui.Transition{Animation: components.AnimSpring, Pose: true}),
			)
		})
		ui.PopoverBase(trigger, open, func(panel ui.Element) {
			panel.Key("role-model-menu").Style(components.MenuSurface(p), components.PopoverDownTransition, s.Width(roleAgentWidth), s.Padding(6), s.Gap(6)).Children(func() {
				pick := func(id string) {
					open.Set(false)
					w.model.Set(id)
					if w.effort != nil {
						cur := strings.TrimSpace(w.effort.Peek())
						if cur != "" {
							ch, ok := a.roleEffortChoice(provider, id)
							supported := ok && slices.ContainsFunc(ch.Efforts, func(e agent.EffortOption) bool { return e.Level == cur && e.ModelID == "" })
							if !supported {
								w.effort.Set("")
							}
						}
					}
				}
				a.renderCustomModelRow(p, "role-model-", pick)
				ui.ScrollView().Key("role-model-scroll").Style(s.Width(s.Fill), s.MaxHeight(238)).Children(func() {
					row := func(id, name string) {
						var icon *ui.SVG
						if current == id {
							icon = icons.check
						}
						components.MenuItem(p, "role-model-"+id, icon, name, "", nil).OnClick(func() { pick(id) })
					}
					row("", a.t("model.default"))
					ids := map[string]bool{"": true}
					for _, choice := range choices {
						if ids[choice.ID] {
							continue
						}
						ids[choice.ID] = true
						name := choice.Label
						if name == "" {
							name = choice.ID
						}
						row(choice.ID, name)
					}
				})
			})
		}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 6, EdgeMargin: 8})
	})
}

func (a *App) renderFlowTemplates(p components.Palette) {
	opts := []flowOption{{"parallel", a.t("flow.parallelTeam")}, {"sequence", a.t("flow.apiFirst")}}
	for _, team := range a.flow.teams {
		opts = append(opts, flowOption{team.ID, team.Name})
	}
	for _, run := range a.flow.runs {
		if run.State == "done" || run.State == "merged" {
			opts = append(opts, flowOption{run.ID, a.flowProjectName(run) + " · " + run.Goal})
		}
	}
	a.flowPicker(p, "flow-templates", a.t("flow.templates"), opts, func(id string) {
		for _, run := range a.flow.runs {
			if run.ID == id {
				a.editFlow(run, nil)
				return
			}
		}
		a.editFlow(nil, nil)
		d := &a.flow.draft
		if team := a.savedTeam(id); team != nil {
			var draft teamDraft
			draft.loadTeam(*team)
			d.Roles, d.Workers, d.Tester = draft.roles, draft.workers, draft.tester
			d.TeamName, d.TeamInstructions = draft.teamName, draft.instructions
			bumpSig(a.sig.flowRev)
			return
		}
		d.Tasks = []config.FlowTask{
			{ID: "api", Title: a.t("flow.back"), Role: d.Roles[flowBack]},
			{ID: "ui", Title: a.t("flow.front"), Role: d.Roles[flowFront]},
		}
		if id == "sequence" {
			d.Tasks[1].DependsOn = []string{"api"}
		}
		bumpSig(a.sig.flowRev)
	})
}
