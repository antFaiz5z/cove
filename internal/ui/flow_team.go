package coveui

import (
	"slices"
	"strings"

	"cove/internal/components"
	"cove/internal/config"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func teamMembers(roles [4]config.AgentRole, workers []config.TeamWorker, tester *config.AgentRole) []config.AgentRole {
	members := []config.AgentRole{roles[0]}
	if len(workers) == 0 {
		members = append(members, roles[1], roles[2])
	}
	for _, w := range workers {
		members = append(members, w.Role)
	}
	if tester != nil {
		members = append(members, *tester)
	}
	return append(members, roles[3])
}

func (a *App) workerName(w config.TeamWorker) string {
	if w.ID == "front" || w.ID == "back" {
		return a.t("flow." + w.ID)
	}
	if w.Role.Name != "" {
		return w.Role.Name
	}
	return modelLabelFor(Provider(w.Role.Provider))
}

func (a *App) renderTeamAssignments(p components.Palette, key string, d *teamDraft, refresh func()) {
	row := func(id, title string, role *config.AgentRole, slot int, remove func()) {
		ui.Row().Key(key+"-"+id).Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(title).Style(s.FontSize(13), s.TextColor(p.Text), s.FontWeight(components.WeightMedium), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			if slot >= 0 && d.missing[slot] != "" {
				ui.Text("@"+truncateRunes(d.missing[slot], 14)).Style(s.TextColor(p.Warning), s.FontSize(12))
			}
			if role.Provider != "" {
				renderProviderIcon(Provider(role.Provider), 16, p)
			}
			a.pickFlowRole(p, key+"-role-"+id, role, func() {
				if slot >= 0 {
					d.missing[slot] = ""
					if slot != testerSlot {
						d.roles[slot] = *role
					}
				}
				refresh()
			})
			if d.custom {
				if remove != nil {
					components.IconButton(p, a.t("team.remove")+" · "+title, icons.closeX, false).Key(key + "-remove-" + id).OnClick(remove)
				} else {
					ui.Box().Style(s.Width(30))
				}
			}
		})
	}
	row("lead", a.t("flow.lead"), &d.roles[0], 0, nil)
	if len(d.workers) == 0 {
		row("front", a.t("flow.front"), &d.roles[1], 1, nil)
		row("back", a.t("flow.back"), &d.roles[2], 2, nil)
	}
	for i, w := range d.workers {
		slot := -1
		switch w.ID {
		case "front":
			slot = 1
		case "back":
			slot = 2
		}
		var remove func()
		if len(d.workers) > 1 {
			remove = func() { d.workers = slices.Delete(d.workers, i, i+1); refresh() }
		}
		row(w.ID, a.workerName(w), &d.workers[i].Role, slot, remove)
	}
	if d.tester != nil {
		row("test", a.t("team.tester"), d.tester, testerSlot, nil)
	}
	row("review", a.t("flow.review"), &d.roles[3], 3, nil)
}

// A role is edited in the shared library. Only the open draft receives the
// new value; accepted teams and previously launched tasks keep their snapshots.
func (a *App) renderTeamSetup(p components.Palette, key string, d *teamDraft, cancel func(), submit func(bool)) {
	page := ui.NewSignal("members")
	query := ui.NewSignal("")
	rev := ui.NewSignal(0)
	refresh := func() { bumpSig(rev) }
	var form roleForm
	edit := func(r config.AgentRole) { form = newRoleForm(r); page.Set("edit") }
	back := func() { page.Set("members") }
	library := func() { page.Set("roles") }
	update := func(r config.AgentRole) {
		for i, v := range d.roles {
			if v.ID == r.ID {
				d.roles[i] = r
			}
		}
		for i, w := range d.workers {
			if w.Role.ID == r.ID {
				d.workers[i].Role = r
			}
		}
		if d.tester != nil && d.tester.ID == r.ID {
			updated := r
			d.tester = &updated
		}
		query.Set("")
		library()
	}
	ui.Dynamic(func() {
		rev.Get()
		switch page.Get() {
		case "members":
			a.renderTeamReview(p, key, d, cancel, submit, library)
		case "edit":
			title := a.t("flow.role")
			if form.role.ID == "" {
				title = a.t("flow.newRole")
			}
			flowLabel(p, title)
			a.roleFields(p, key+"-", &form, refresh, library, update)
		case "roles":
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				components.GhostButton(p, a.t("team.custom"), icons.arrowLeft, p.TextSecondary, false).Key(key + "-back").OnClick(back)
				flowLabel(p, a.t("flow.roles"))
				ui.Box().Style(s.Grow(1))
				components.SecondaryButton(p, a.t("flow.newRole"), icons.plus).Key(key + "-new-role").OnClick(func() { edit(a.defaultRole()) })
			})
			components.SearchInput(p, query, a.t("team.findRole"), icons.search).Key(key + "-find").Label(a.t("team.findRole"))
			ui.Dynamic(func() {
				q := strings.ToLower(strings.TrimSpace(query.Get()))
				ui.ScrollView().Key(key+"-list-"+q).Style(s.Width(s.Fill), s.MaxHeight(280)).Children(func() {
					count := 0
					for _, r := range a.flow.roles {
						if !strings.Contains(strings.ToLower(r.Name+" "+r.Provider+" "+r.Model+" "+r.Prompt), q) {
							continue
						}
						count++
						ui.Row().Key(key+"-saved-"+r.ID).Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(8, 0), s.Gap(8)).Children(func() {
							renderProviderIcon(Provider(r.Provider), 17, p)
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
								ui.Text(r.Name).Style(s.TextColor(p.Text), s.FontSize(13), s.SingleLine(true))
								agentCaption(p, joinNotificationParts(modelLabelFor(Provider(r.Provider)), r.Model))
							})
							components.IconButton(p, a.t("approval.edit"), icons.edit, false).Key(key + "-edit-" + r.ID).OnClick(func() { edit(r) })
							a.flowConfirm(p, key+"-delete-"+r.ID, a.t("approval.delete"), func() {
								a.flow.roles = slices.DeleteFunc(a.flow.roles, func(v config.AgentRole) bool { return v.ID == r.ID })
								if a.flow.library.roleID == r.ID {
									a.flow.library.roleID = ""
								}
								for i, v := range d.roles {
									if v.ID == r.ID {
										d.roles[i] = config.AgentRole{}
									}
								}
								if d.tester != nil && d.tester.ID == r.ID {
									d.tester = &config.AgentRole{}
								}
								d.workers = slices.DeleteFunc(d.workers, func(w config.TeamWorker) bool { return w.Role.ID == r.ID })
								if len(d.workers) == 0 {
									d.workers = []config.TeamWorker{{ID: "front"}}
								}
								a.savePreferences()
								refresh()
							})
							member := slices.ContainsFunc(d.workers, func(w config.TeamWorker) bool { return w.ID == r.ID })
							components.SecondaryButton(p, a.t("team.add"), icons.plus).Key(key + "-add-" + r.ID).Disabled(member || len(d.workers) >= 12).OnClick(func() {
								d.workers = append(d.workers, config.TeamWorker{ID: r.ID, Role: r})
								back()
							})
						})
					}
					if count == 0 {
						ui.Text(a.t("team.noRoles")).Style(s.Padding(18), s.TextColor(p.TextMuted), s.FontSize(13))
					}
				})
			})
			agentCaption(p, a.t("team.libraryHint"))
		}
	})
}
