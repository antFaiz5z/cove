package coveui

import (
	"slices"
	"strings"

	"cove/internal/components"
	"cove/internal/config"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func copyTester(role *config.AgentRole) *config.AgentRole {
	if role == nil {
		return nil
	}
	copy := role.Clone()
	return &copy
}

// Worker IDs are used as both UI keys and direct-launch task IDs.
func validSavedTeam(team config.SavedTeam) bool {
	if team.ID == "" || strings.TrimSpace(team.Name) == "" || len(team.Workers) == 0 || len(team.Workers) > 12 {
		return false
	}
	seen := map[string]bool{"lead": true, "test": true, "review": true}
	for _, w := range team.Workers {
		if !taskID.MatchString(w.ID) || seen[w.ID] {
			return false
		}
		seen[w.ID] = true
	}
	return true
}

func cloneTeams(teams []config.SavedTeam) []config.SavedTeam {
	out := slices.Clone(teams)
	for i := range out {
		out[i].Coordinator = teams[i].Coordinator.Clone()
		out[i].Reviewer = teams[i].Reviewer.Clone()
		out[i].Workers = cloneWorkers(teams[i].Workers)
		out[i].Tester = copyTester(teams[i].Tester)
	}
	return out
}

func (a *App) savedTeam(id string) *config.SavedTeam {
	for i := range a.flow.teams {
		if a.flow.teams[i].ID == id {
			return &a.flow.teams[i]
		}
	}
	return nil
}

func (a *App) selectedSavedTeam() *config.SavedTeam {
	id := a.flow.library.teamID
	if id == "" && len(a.flow.teams) > 0 {
		return &a.flow.teams[0]
	}
	return a.savedTeam(id)
}

// A template has no repository or chat identity. Copy the roster so that
// provisional changes and later edits cannot modify another session.
func (d *teamDraft) loadTeam(team config.SavedTeam) {
	d.teamID, d.teamName, d.instructions = team.ID, team.Name, team.Instructions
	d.roles = [4]config.AgentRole{0: team.Coordinator, 3: team.Reviewer}
	d.workers = slices.Clone(team.Workers)
	d.tester = copyTester(team.Tester)
	for _, w := range d.workers {
		switch w.ID {
		case "front":
			d.roles[1] = w.Role
		case "back":
			d.roles[2] = w.Role
		}
	}
}

func (a *App) duplicateTeamName(id, name string) bool {
	return slices.ContainsFunc(a.flow.teams, func(v config.SavedTeam) bool { return v.ID != id && strings.EqualFold(name, v.Name) })
}

func (a *App) saveTeam(d *teamDraft) {
	team := config.SavedTeam{ID: d.teamID, Name: d.teamName, Instructions: d.instructions, Coordinator: d.roles[0], Reviewer: d.roles[3], Tester: copyTester(d.tester), Workers: slices.Clone(d.workers)}
	if existing := a.savedTeam(team.ID); existing != nil {
		*existing = team
	} else {
		team.ID = a.nextID("team")
		a.flow.teams = append(a.flow.teams, team)
	}
	d.teamID = team.ID
	a.flow.library.teamID = team.ID
	a.flowChanged()
}

func (a *App) teamManager(p components.Palette) func(config.SavedTeam) {
	open := ui.NewSignal(false)
	var d teamDraft
	components.Modal(p, open, 602, "", func() {
		closeEditor := func() { open.Set(false) }
		a.renderTeamSetup(p, "team-manager", &d, closeEditor, func(bool) {
			closeEditor()
			a.saveTeam(&d)
		})
	})
	return func(team config.SavedTeam) {
		if team.ID == "" {
			role := a.defaultRole()
			team = config.SavedTeam{Coordinator: role, Reviewer: role, Workers: []config.TeamWorker{{ID: "worker-1", Role: role}}}
		}
		d = teamDraft{custom: true, manage: true}
		d.loadTeam(team)
		open.Set(true)
	}
}

func (a *App) renderSavedTeam(p components.Palette, team config.SavedTeam, edit func(config.SavedTeam)) {
	agentHeading(p, team.Name, a.t("team.saved"), "", func() {
		components.PrimaryButton(p, a.t("team.use"), icons.arrowRight).OnClick(func() {
			var d teamDraft
			d.loadTeam(team)
			tab := a.openBlankTab(a.focusedPane())
			tab.team = &chatTeam{mode: ui.NewSignal("custom"), teamName: d.teamName, instructions: d.instructions, roles: d.roles, workers: d.workers, tester: d.tester}
			a.Sync()
		})
	})
	components.Divider(p)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
		flowLabel(p, a.t("agents.members"))
		ui.Box().Style(s.Grow(1))
		components.SecondaryButton(p, a.t("team.edit"), icons.edit).OnClick(func() { edit(team) })
	})
	member := func(key, title string, role config.AgentRole) {
		open := ui.NewSignal(false)
		id := "saved-member-" + team.ID + "-" + key
		provider := Provider(role.Provider)
		content := func() {
			renderProviderIcon(provider, 18, p)
			ui.Text(title).Style(s.Width(s.Percent(28)), s.MinWidth(0), s.SingleLine(true), s.FontSize(13), s.TextColor(p.TextSecondary))
			if role.Name != "" {
				ui.Text(role.Name).Style(s.MinWidth(0), s.SingleLine(true), s.FontSize(13), s.FontWeight(components.WeightMedium), s.TextColor(p.Text))
			}
			ui.Box().Style(s.Grow(1))
			agentCaption(p, joinNotificationParts(modelLabelFor(provider), role.Model))
			if role.Prompt != "" {
				components.AnimatedChevron(icons.chevronR, open, 14, p.TextSecondary)
			} else {
				ui.Box().Style(s.Width(14))
			}
		}
		line := s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.Padding(10, 8), s.Radius(components.RadiusControl))
		if role.Prompt == "" {
			ui.Row().Key(id).Style(line).Children(content)
			return
		}
		ui.ButtonBase().Key(id).Label(title+" · "+role.Name).Style(line, s.Cursor(s.CursorPointer),
			s.Hover(s.Background(p.SurfaceHover)), s.Focused(s.Background(p.SurfaceActive)), components.HoverTransition,
		).OnClick(func() { open.Set(!open.Peek()) }).Children(content)
		ui.Show(open.Get, func() {
			ui.Text(role.Prompt).Key(id+"-prompt").Style(s.Width(s.Fill), s.Padding(0, 12, 8, 38), s.FontSize(13), s.TextColor(p.TextSecondary))
		})
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		member("lead", a.t("flow.lead"), team.Coordinator)
		for _, w := range team.Workers {
			member(w.ID, a.workerTitle(w), w.Role)
		}
		if team.Tester != nil {
			member("test", a.t("team.tester"), *team.Tester)
		}
		member("review", a.t("flow.review"), team.Reviewer)
	})
	components.Divider(p)
	if team.Instructions != "" {
		flowLabel(p, a.t("team.instructions"))
		agentHintText(p, team.Instructions)
	}
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Padding(12, 0)).Children(func() {
		a.flowConfirmDanger(p, "delete-"+team.ID, a.t("team.delete"), func() {
			a.flow.teams = slices.DeleteFunc(a.flow.teams, func(v config.SavedTeam) bool { return v.ID == team.ID })
			a.flow.library.teamID = ""
			a.flowChanged()
		})
	})
}

func (a *App) teamTasks(workers []config.TeamWorker) []config.FlowTask {
	tasks := make([]config.FlowTask, 0, len(workers))
	for _, w := range workers {
		tasks = append(tasks, config.FlowTask{ID: w.ID, Title: a.workerName(w), Role: w.Role})
	}
	return tasks
}

// The planner can split, combine or omit assignments. Keep the preview out
// of the persisted task list until the plan is accepted or directly started.
func (a *App) rosterPreview(f *config.Flow) *config.Flow {
	if len(f.Tasks) != 0 || len(f.Workers) == 0 {
		return f
	}
	preview := *f
	preview.Tasks = a.teamTasks(f.Workers)
	return &preview
}

func (a *App) workerTitle(w config.TeamWorker) string {
	if w.ID == "front" || w.ID == "back" {
		return a.workerName(w)
	}
	if n, ok := strings.CutPrefix(w.ID, "worker-"); ok {
		return a.t("team.worker") + " " + n
	}
	return a.t("team.worker")
}
