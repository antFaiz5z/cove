package coveui

import (
	"slices"
	"strconv"

	"cove/internal/components"
	"cove/internal/config"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	agentsMine = iota
	agentsRoles
	agentsTeam
)

// Keep the selection when returning from a role editor, workflow or Settings.
// IDs survive reordering and deletion of library entries.
type agentLibrary struct {
	tab            *ui.Signal[int]
	provider       Provider
	roleID, teamID string
}

func (a *App) renderAgents(p components.Palette) {
	editTeam := a.teamManager(p)
	lib := &a.flow.library
	if lib.tab == nil {
		lib.tab = ui.NewSignal(agentsMine)
		if lib.provider == "" {
			lib.provider = a.preferredAgent(a.selectableAgents()).Provider
		}
	}
	if a.flow.agentsCollapsed == nil {
		a.flow.agentsCollapsed = ui.NewSignal(false)
	}
	collapsed := a.flow.agentsCollapsed
	toggle := func() {
		label := a.t("tab.toggleSidebarLabel")
		components.IconButton(p, label, icons.panelLeft, false).Key("agents-toggle").Tooltip(label).OnClick(func() { collapsed.Set(!collapsed.Peek()) })
	}
	sidebarHeader, contentHeader := flowPanelHeaders(p, collapsed)
	labels := []string{a.t("agents.mine"), a.t("flow.roles"), a.t("agents.team")}
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Show(func() bool { return !collapsed.Get() }, func() {
			ui.Column().Key("agents-sidebar").Style(
				s.Width(272), s.Height(s.Fill), s.Background(p.Stage), s.NoShrink(true),
				s.BorderWidth(0, 1, 0, 0), s.BorderColor(p.BorderSubtle),
				components.SidePanelLeftTransition,
			).Children(func() {
				ui.Row().DragWindow().Style(sidebarHeader).Children(func() {
					ui.Text(a.t("agents.title")).Style(s.TextColor(p.Text), s.FontSize(15), s.FontWeight(components.WeightMedium), s.LetterSpacing(components.TrackingHeading), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
					toggle()
				})
				ui.Box().Style(s.Width(s.Fill), s.Padding(14, 10, 8, 10), s.Align(s.Center)).Children(func() {
					components.Segmented(p, lib.tab, true, labels...)
				})
				ui.DynamicOn(lib.tab.Get, func(tab int) {
					ui.ScrollView().Key("agents-nav-"+strconv.Itoa(tab)).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(4, 10, 16, 10), s.Gap(3)).Children(func() {
						ui.Dynamic(func() {
							a.sig.flowRev.Get()
							a.renderAgentList(p, tab, editTeam)
						})
					})
				})
			})
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
			ui.Row().DragWindow().Style(contentHeader).Children(func() {
				ui.Show(collapsed.Get, toggle)
				ui.Dynamic(func() {
					ui.Text(labels[lib.tab.Get()]).Style(s.FontSize(14), s.FontWeight(components.WeightMedium), s.TextColor(p.Text))
				})
				ui.Box().Style(s.Grow(1))
				components.GhostButton(p, a.t("inbox.workspace"), icons.arrowLeft, p.TextSecondary, false).OnClick(func() { a.goFlow("") })
			})
			ui.DynamicOn(lib.tab.Get, func(tab int) {
				ui.ScrollView().Key("agents-page-"+strconv.Itoa(tab)).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(32, 24), s.Align(s.Center)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.MaxWidth(720), s.Gap(16)).Children(func() {
						switch tab {
						case agentsMine:
							ui.Dynamic(func() {
								a.sig.flowRev.Get()
								a.sig.settingsRev.Get()
								a.renderAgentProfile(p)
							})
						case agentsRoles:
							ui.Dynamic(func() {
								a.sig.flowRev.Get()
								a.renderRoleProfile(p)
							})
						case agentsTeam:
							// Keep the editor open across assignment changes, but reset it for a different team.
							ui.DynamicOn(func() string { a.sig.flowRev.Get(); return lib.teamID }, func(_ string) {
								editing := ui.NewSignal(false)
								ui.Dynamic(func() {
									a.sig.flowRev.Get()
									if team := a.selectedSavedTeam(); team != nil {
										a.renderSavedTeam(p, *team, editTeam)
										return
									}
									ui.DynamicOn(a.flowStatusKey, func(_ uint64) { a.renderTeam(p, a.libraryTeam(), editing) })
								})
							})
						}
					})
				})
			})
		})
	})
}

func agentCaption(p components.Palette, text string) {
	ui.Text(text).Style(s.FontSize(12), s.TextColor(p.TextSecondary), s.SingleLine(true), s.MinWidth(0))
}

func agentHintText(p components.Palette, text string) {
	ui.Text(text).Style(s.FontSize(12), s.TextColor(p.TextSecondary), s.MinWidth(0))
}

func agentHeading(p components.Palette, title, subtitle string, provider Provider, actions func()) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(14), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(48), s.Height(48), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Background(p.Surface), s.Radius(14), s.BorderWidth(1), s.BorderColor(p.Border)).Children(func() {
			if provider != "" {
				renderProviderIcon(provider, 24, p)
			} else {
				ui.Icon(icons.split).Style(s.FontSize(22), s.TextColor(p.TextSecondary))
			}
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Text(title).Tooltip(title).Style(s.Width(s.Fill), s.FontSize(18), s.FontWeight(components.WeightMedium), s.TextColor(p.Text), s.SingleLine(true))
			agentCaption(p, subtitle)
		})
		actions()
	})
}

func (a *App) renderAgentList(p components.Palette, tab int, editTeam func(config.SavedTeam)) {
	lib := &a.flow.library
	section := func(text string) {
		ui.Text(text).Style(s.FontSize(12), s.TextColor(p.TextMuted), s.Padding(12, 10, 6, 10))
	}
	item := func(key, title string, prov Provider, active bool, selectItem func()) {
		btn := ui.ButtonBase().Key(key).Label(title).Tooltip(title).Style(
			s.Width(s.Fill), s.Height(36), s.Padding(0, 11), s.Align(s.Center), s.Gap(10), s.Radius(9),
			s.Cursor(s.CursorPointer), s.Focused(s.Background(p.SurfaceActive)),
			components.PressScale(0.99), components.HoverTransition,
		).OnClick(func() { selectItem(); bumpSig(a.sig.flowRev) })
		if active {
			btn.Style(s.Background(p.SurfaceActive), s.Hover(s.Background(p.SurfaceActive)))
		} else {
			btn.Style(s.Hover(s.Background(p.SurfaceHover)))
		}
		btn.Children(func() {
			if prov != "" {
				renderProviderIcon(prov, 16, p)
			} else {
				ui.Icon(icons.split).Style(s.FontSize(16), s.TextColor(p.TextSecondary), s.NoShrink(true))
			}
			w := components.WeightRegular
			if active {
				w = components.WeightMedium
			}
			ui.Text(title).Style(s.TextColor(p.Text), s.FontSize(13), s.FontWeight(w), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
		})
	}
	switch tab {
	case agentsMine:
		current := a.libraryAgent()
		for _, opt := range availableModels {
			item("agent-"+string(opt.Provider), opt.Label, opt.Provider, current.Provider == opt.Provider, func() { lib.provider = opt.Provider })
		}
	case agentsRoles:
		components.SecondaryButton(p, a.t("flow.newRole"), icons.plus).Key("flow-role-new").Style(s.Width(s.Fill), s.Justify(s.Center)).OnClick(func() { a.editRole(config.AgentRole{}) })
		selected := a.libraryRole()
		if len(a.flow.roles) > 0 {
			section(a.t("agents.custom"))
			for _, role := range a.flow.roles {
				item("role-"+role.ID, role.Name, Provider(role.Provider), selected.ID == role.ID, func() { lib.roleID = role.ID })
			}
		}
		section(a.t("agents.presets"))
		for _, key := range rolePresets {
			item("preset-"+key, a.t("flow."+key), Provider(a.presetRole().Provider), selected.ID == key, func() { lib.roleID = key })
		}
	case agentsTeam:
		components.SecondaryButton(p, a.t("team.new"), icons.plus).Key("team-new").Style(s.Width(s.Fill), s.Justify(s.Center)).OnClick(func() { editTeam(config.SavedTeam{}) })
		saved := a.selectedSavedTeam()
		if len(a.flow.teams) > 0 {
			section(a.t("team.saved"))
			for _, team := range a.flow.teams {
				item("saved-"+team.ID, team.Name, "", saved != nil && saved.ID == team.ID, func() { lib.teamID = team.ID })
			}
		}
		if len(a.flow.runs) == 0 && saved != nil {
			return
		}
		if len(a.flow.runs) == 0 {
			ui.Column().Style(s.Width(s.Fill), s.Padding(28, 12), s.Align(s.Center)).Children(func() {
				ui.Text(a.t("flow.empty")).Style(s.FontSize(12), s.TextColor(p.TextMuted), s.TextAlign(s.Center))
			})
			return
		}
		section(a.t("agents.byFlow"))
		current := a.libraryTeam()
		for _, f := range a.flow.runs {
			item("team-"+f.ID, f.Goal, "", saved == nil && current == f, func() { lib.teamID = f.ID })
		}
	}
}

func (a *App) libraryAgent() modelOption {
	for _, opt := range availableModels {
		if opt.Provider == a.flow.library.provider {
			return opt
		}
	}
	return availableModels[0]
}

func (a *App) renderAgentProfile(p components.Palette) {
	opt := a.libraryAgent()
	prov := opt.Provider
	known, installed := a.isCLIInstalled(prov)
	agentHeading(p, opt.Label, a.t(opt.DescKey), prov, func() {
		components.PrimaryButton(p, a.t("chat.tuiNewSession"), icons.plus).Disabled(!a.canSelectAgent(prov)).OnClick(func() {
			tab := a.openBlankTabInMode(a.focusedPane(), NewSessionQuick)
			tab.NewProvider = prov
			tab.NewModelID = a.defaultModelIDFor(prov)
			tab.NewEffort = a.defaultEffortFor(prov)
			tab.NewMode = a.defaultModeFor(prov)
			a.Sync()
		})
	})
	components.Divider(p)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
		ui.Text(opt.CLI).Style(s.Font(p.EffectiveMonoFont()), s.FontSize(13), s.TextColor(p.Text))
		if known && installed {
			components.Badge(p.SuccessBg, p.Success, a.t("cli.installed"))
		} else if known {
			components.Badge(p.WarningBg, p.Warning, a.t("cli.missing"))
		}
		ui.Box().Style(s.Grow(1))
		components.GhostButton(p, a.t("settings.agents.redetect"), icons.refresh, p.TextSecondary, false).OnClick(a.RefreshCLIStatus)
		a.renderAgentToggle(p, opt)
	})
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
		flowLabel(p, a.t("settings.agents.defaultModel"))
		model, _, _ := a.settingsDefaultModelDisplay(p, prov)
		ui.Text(model).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(13), s.TextColor(p.TextSecondary))
		components.GhostButton(p, a.t("cli.openAgentSettings"), icons.sliders, p.TextSecondary, false).OnClick(func() {
			a.SettingsSearch = ""
			a.SettingsSection = settingsSecAgents
			a.OpenSettings()
		})
	})
	components.Divider(p)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
		flowLabel(p, a.t("agents.custom"))
		ui.Box().Style(s.Grow(1))
		components.SecondaryButton(p, a.t("flow.newRole"), icons.plus).OnClick(func() { a.editRole(config.AgentRole{Provider: string(prov), Model: a.defaultModelIDFor(prov)}) })
	})
	found := false
	for _, role := range a.flow.roles {
		if role.Provider != string(prov) {
			continue
		}
		found = true
		ui.Row().Key("agent-role-"+role.ID).Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(role.Name).Style(s.FontSize(13), s.TextColor(p.Text), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			agentCaption(p, role.Model)
			components.GhostButton(p, a.t("approval.edit"), icons.edit, p.TextSecondary, false).OnClick(func() { a.editRole(role) })
		})
	}
	if !found {
		agentCaption(p, a.t("agents.noRoles"))
	}
}

var rolePresets = []string{"lead", "front", "back", "review"}

func (a *App) presetRole() config.AgentRole {
	role := a.defaultRole()
	if role.Provider == "" {
		role.Provider = string(availableModels[0].Provider)
	}
	return role
}

func (a *App) libraryRole() config.AgentRole {
	id := a.flow.library.roleID
	for _, role := range a.flow.roles {
		if role.ID == id {
			return role
		}
	}
	if !slices.Contains(rolePresets, id) {
		if len(a.flow.roles) > 0 {
			return a.flow.roles[0]
		}
		id = rolePresets[0]
	}
	role := a.presetRole()
	role.Name = a.t("flow." + id)
	role.ID = id
	if id == "lead" {
		id = "plan"
	}
	role.Prompt = a.t("flow.instruction." + id)
	return role
}

func (a *App) renderRoleProfile(p components.Palette) {
	role := a.libraryRole()
	preset := slices.Contains(rolePresets, role.ID)
	subtitle := a.t("agents.custom")
	if preset {
		subtitle = a.t("agents.presets")
	}
	prov := Provider(role.Provider)
	agentHeading(p, role.Name, subtitle, prov, func() {
		if preset {
			components.SecondaryButton(p, a.t("flow.copyRole"), icons.copyIcon).OnClick(func() { role.ID = ""; a.editRole(role) })
			return
		}
		components.SecondaryButton(p, a.t("approval.edit"), icons.edit).OnClick(func() { a.editRole(role) })
		a.flowConfirm(p, "delete-"+role.ID, a.t("approval.delete"), func() {
			a.flow.roles = slices.DeleteFunc(a.flow.roles, func(r config.AgentRole) bool { return r.ID == role.ID })
			a.flow.library.roleID = ""
			a.flowChanged()
		})
	})
	components.Divider(p)
	model := role.Model
	if model == "" {
		model = a.t("model.default")
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
		flowLabel(p, a.t("newWorktree.agentLabel"))
		ui.Box().Style(s.Grow(1))
		renderProviderIcon(prov, 16, p)
		agentCaption(p, modelLabelFor(prov))
	})
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
		flowLabel(p, a.t("model.pickerTitle"))
		ui.Box().Style(s.Grow(1))
		agentCaption(p, model)
	})
	components.Divider(p)
	flowLabel(p, a.t("flow.prompt"))
	components.Inset(p).Style(s.Padding(16)).Children(func() {
		ui.Text(role.Prompt).Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(p.Text))
	})
	agentHintText(p, a.t("flow.roleHint"))
	if preset {
		return
	}
	flowLabel(p, a.t("agents.workflows"))
	found := false
	for _, f := range a.flow.runs {
		if !slices.ContainsFunc(flowParticipants(f), func(r config.AgentRole) bool { return r.ID == role.ID }) {
			continue
		}
		found = true
		components.GhostButton(p, truncateRunes(f.Goal, 32), icons.split, p.Text, false).Key("used-" + f.ID).OnClick(func() { a.showFlow(f) })
	}
	if !found {
		agentCaption(p, a.t("flow.empty"))
	}
}

func (a *App) libraryTeam() *config.Flow {
	for _, f := range a.flow.runs {
		if f.ID == a.flow.library.teamID {
			return f
		}
	}
	if len(a.flow.runs) > 0 {
		return a.flow.runs[0]
	}
	return nil
}

func (a *App) renderTeam(p components.Palette, f *config.Flow, editing *ui.Signal[bool]) {
	if f == nil {
		components.EmptyState(p, "agents-team-empty", graphIcon, a.t("flow.empty"), a.t("flow.startHint"), func() {
			components.PrimaryButton(p, a.t("flow.new"), icons.plus).Key("agents-team-new").OnClick(func() { a.editFlow(nil, nil) })
		}).Style(s.Padding(96, 24, 48, 24))
		return
	}
	state := a.flowStatus(f)
	agentHeading(p, f.Goal, joinNotificationParts(a.flowProjectName(f), f.Base), "", func() {
		components.PrimaryButton(p, a.t("agents.open"), icons.arrowRight).OnClick(func() { a.showFlow(f) })
	})
	components.Divider(p)
	editable := f.Advice == "" && !a.flowBusy(f) && (state == "draft" || state == "pending" || canEditAssignments(state))
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
		flowLabel(p, a.t("agents.members"))
		color := flowStateColor(p, state)
		components.Badge(flowStateBg(p, state), color, a.t("flow."+state))
		ui.Box().Style(s.Grow(1))
		if editable {
			ui.Dynamic(func() {
				if editing.Get() {
					components.SecondaryButton(p, a.t("agents.done"), icons.check).OnClick(func() { editing.Set(false) })
				} else {
					components.SecondaryButton(p, a.t("agents.edit"), icons.edit).OnClick(func() { editing.Set(true) })
				}
			})
		}
	})
	ui.Show(func() bool { return editable && editing.Get() }, func() {
		components.Inset(p).Style(s.Padding(12), s.Gap(8)).Children(func() { a.renderRolePickers(p, &f.Roles, f) })
	}, func() { a.renderTeamMembers(p, a.rosterPreview(f)) })
}

func (a *App) renderTeamMembers(p components.Palette, f *config.Flow) {
	indexes := append([]int{flowPlan}, workerIndexes(f)...)
	if f.Tester != nil {
		indexes = append(indexes, flowTest)
	}
	for _, i := range append(indexes, flowReview) {
		role := stepRole(f, i)
		prov := Provider(role.Provider)
		name := role.Name
		if name == "" {
			name = modelLabelFor(prov)
		}
		title := stepTitle(a, f, i)
		if i == flowPlan {
			title = a.t("flow.lead")
		}
		ui.Row().Key("member-"+strconv.Itoa(i)).Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.Padding(4, 0)).Children(func() {
			ui.Text(title).Tooltip(title).Style(s.Width(s.Percent(36)), s.MinWidth(0), s.SingleLine(true), s.FontSize(13), s.TextColor(p.Text))
			renderProviderIcon(prov, 17, p)
			ui.Text(name).Tooltip(modelLabelFor(prov)).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(13), s.TextColor(p.TextSecondary))
			if th := a.threadByID(stepAt(f, i).ThreadID); th != nil {
				components.GhostButton(p, a.t("flow.session"), icons.chevronR, p.TextSecondary, false).OnClick(func() { a.openFlowThread(th.ID) })
			}
		})
		components.Divider(p)
	}
}
