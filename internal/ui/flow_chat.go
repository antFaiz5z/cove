package coveui

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"cove/internal/components"
	"cove/internal/config"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The composer owns the draft. Opening a second pane must not change the
// assignments or text of a team under review in another tab.
type chatTeam struct {
	teamName, instructions string
	tester                 *config.AgentRole
	threadID               string
	workers                []config.TeamWorker
	mode                   *ui.Signal[string]
	roles                  [4]config.AgentRole
}

type teamDraft struct {
	teamID, teamName, instructions string
	manage                         bool
	workers                        []config.TeamWorker
	repo, base, goal               string
	roles                          [4]config.AgentRole
	missing                        [5]string
	tester                         *config.AgentRole
	missingDuty                    bool
	source, previous, continueSHA  string
	custom                         bool
}

func (a *App) chatRoles(tab *ChatTab, th *Thread) [4]config.AgentRole {
	if th != nil && th.Team != nil {
		return th.Team.Roles
	}
	if tab.team.mode.Peek() == "custom" {
		return tab.team.roles
	}
	lead := config.AgentRole{Provider: string(tab.NewProvider), Model: tab.NewModelID}
	if !a.canSelectAgent(Provider(lead.Provider)) {
		lead = a.defaultRole()
	}
	other := lead
	for _, opt := range a.selectableAgents() {
		if string(opt.Provider) != lead.Provider {
			other = config.AgentRole{Provider: string(opt.Provider), Model: a.DefaultModels[opt.Provider]}
			break
		}
	}
	return [4]config.AgentRole{lead, other, lead, other}
}

// Only whole handles count. File citations, package paths and email addresses
// must stay on the ordinary chat path.
var teamHandle = regexp.MustCompile(`(?:^|[\s,，;；。:：、\p{Han}])@(\[[^\]\n]+\]|[a-zA-Z0-9_-]+|[\pL\pN_-]+)`)

func (a *App) mentionedRole(name string, workers []config.TeamWorker) (config.AgentRole, bool) {
	if strings.HasPrefix(name, "[") {
		name = strings.TrimSuffix(name[1:], "]")
	} else {
		for _, opt := range availableModels {
			if strings.EqualFold(name, opt.Name) || strings.EqualFold(name, string(opt.Provider)) || strings.EqualFold(name, opt.CLI) {
				return config.AgentRole{Provider: string(opt.Provider), Model: a.DefaultModels[opt.Provider]}, true
			}
		}
	}
	// A role can have been renamed or deleted since this team was saved.
	for _, w := range workers {
		if w.Role.Name != "" && strings.EqualFold(w.Role.Name, name) {
			return w.Role, true
		}
	}
	var match config.AgentRole
	for _, role := range a.flow.roles {
		if strings.EqualFold(name, role.Name) {
			if match.Provider != "" {
				return config.AgentRole{}, true
			}
			match = role
		}
	}
	return match, match.Provider != "" || strings.EqualFold(name, "Gemini")
}

// Match the duty before its object, e.g. "review the backend", across bundled locales.
var teamDuty = regexp.MustCompile(
	`前端|フロントエンド|프론트엔드|front-?end|` +
		`后端|後端|バックエンド|백엔드|back-?end|` +
		`审查|審查|审核|審核|评审|評審|复审|覆審|レビュー|리뷰|revisi[oó]n|revisar|revue|v[eé]rifier|pr[uü]f(?:ung|en)|review|` +
		`协调|協調|リード|리드|coordinador|coordinateur|koordinator|lead|` +
		`测试|測試|テスト|테스트|pruebas?|\btests?\b|\btesting\b`,
)

const testerSlot = 4

func (a *App) assignMentions(d *teamDraft) int {
	matches := teamHandle.FindAllStringSubmatchIndex(d.goal, -1)
	// Reserve named duties before assigning mentions without a duty.
	var assigned [5]bool
	var unassigned []string
	assign := func(slot int, name string) {
		role, _ := a.mentionedRole(name, d.workers)
		if !a.canSelectAgent(Provider(role.Provider)) || assigned[slot] {
			d.missing[slot] = name
			role = config.AgentRole{}
		}
		if slot == testerSlot {
			d.tester = &role
		} else {
			if (slot == flowFront || slot == flowBack) && len(d.workers) > 0 && !slices.ContainsFunc(d.workers, func(w config.TeamWorker) bool { return w.ID == flowSteps[slot] }) {
				d.missingDuty = true
			}
			d.roles[slot] = role
		}
		assigned[slot] = true
	}
	count := 0
	for i, m := range matches {
		end := len(d.goal)
		if i+1 < len(matches) {
			end = matches[i+1][0]
		}
		tail := d.goal[m[3]:end]
		if strings.HasPrefix(tail, ".") || strings.HasPrefix(tail, "/") {
			continue
		}
		name := d.goal[m[2]:m[3]]
		if _, known := a.mentionedRole(name, d.workers); !known {
			// A typed Chinese name and the following verb may share one token.
			for _, sep := range []string{"负责", "負責"} {
				if handle, verb, ok := strings.Cut(name, sep); ok {
					if _, known := a.mentionedRole(handle, d.workers); known {
						name, tail = handle, verb+tail
						break
					}
				}
			}
		}
		// A named worker's assignment is already confirmed. Words such as
		// "frontend" in its brief need not refer to a legacy frontend slot.
		role, known := a.mentionedRole(name, d.workers)
		member := slices.ContainsFunc(d.workers, func(w config.TeamWorker) bool {
			if w.ID == "front" || w.ID == "back" {
				return false
			}
			return role.ID != "" && role.ID == w.Role.ID || role.ID == "" && role.Provider != "" && role.Provider == w.Role.Provider
		})
		slot := 0
		switch teamDuty.FindString(strings.ToLower(tail)) {
		case "前端", "フロントエンド", "프론트엔드", "frontend", "front-end":
			slot = 1
		case "后端", "後端", "バックエンド", "백엔드", "backend", "back-end":
			slot = 2
		case "审查", "審查", "审核", "審核", "评审", "評審", "复审", "覆審", "レビュー", "리뷰", "revisión", "revision", "revisar", "revue", "vérifier", "verifier", "prüfung", "prufung", "prüfen", "prufen", "review":
			slot = 3
		case "协调", "協調", "リード", "리드", "coordinador", "coordinateur", "koordinator", "lead":
			slot = 0
		case "测试", "測試", "テスト", "테스트", "prueba", "pruebas", "test", "tests", "testing":
			slot = testerSlot
		default:
			if member {
				count++
				continue
			}
			if known {
				if role.ID == "" || !slices.ContainsFunc(d.workers, func(w config.TeamWorker) bool { return w.Role.ID == role.ID }) {
					unassigned = append(unassigned, name)
				}
				count++
			}
			continue
		}
		count++
		if member && (slot == flowFront || slot == flowBack) {
			continue
		}
		assign(slot, name)
	}
	// Do not consume a bare mention on a worker removed from the custom team.
	slots := []int{flowFront, flowBack, 3, 0}
	if len(d.workers) > 0 {
		// In a custom roster an unqualified mention must never replace a
		// coordinator or reviewer. Those assignments require an explicit duty.
		slots = []int{flowFront, flowBack}
	}
	for _, slot := range slots {
		if len(d.workers) > 0 && (slot == flowFront || slot == flowBack) && !slices.ContainsFunc(d.workers, func(w config.TeamWorker) bool { return w.ID == flowSteps[slot] }) {
			continue
		}
		if !assigned[slot] && len(unassigned) > 0 {
			assign(slot, unassigned[0])
			unassigned = unassigned[1:]
		}
	}
	return count
}

func (a *App) renderChatTeam(p components.Palette, pane *ChatPane, tab *ChatTab, th *Thread, input *ui.Signal[string], area **ui.TextAreaElement) (func() bool, func(ui.TextKey) bool) {
	// Tabs may be reused. Only blank drafts own an editable mode.
	if tab.team == nil || tab.team.threadID != tab.ThreadID {
		mode := "single"
		if th != nil && th.Team != nil {
			mode = "multi"
			if len(th.Team.Workers) > 0 {
				mode = "custom"
			}
		}
		tab.team = &chatTeam{mode: ui.NewSignal(mode), threadID: tab.ThreadID}
	}
	team := tab.team
	if th != nil && th.Team == nil {
		return func() bool { return false }, func(ui.TextKey) bool { return false }
	}
	open := ui.NewSignal(false)
	var d teamDraft
	prepare := func(custom bool) bool {
		if !custom && team.mode.Peek() == "single" {
			return false
		}
		goal := strings.TrimSpace(input.Peek())
		if !custom && goal == "" {
			return true
		}
		d = teamDraft{roles: a.chatRoles(tab, th), goal: goal, custom: custom}
		if th != nil {
			d.teamName, d.instructions = th.Team.TeamName, th.Team.TeamInstructions
			d.workers = slices.Clone(th.Team.Workers)
			d.tester = copyTester(th.Team.Tester)
		} else if custom || team.mode.Peek() == "custom" {
			if len(team.workers) > 0 {
				d.teamName, d.instructions = team.teamName, team.instructions
				d.tester = copyTester(team.tester)
				d.roles = team.roles
				d.workers = slices.Clone(team.workers)
			} else {
				d.workers = []config.TeamWorker{{ID: "front", Role: d.roles[1]}, {ID: "back", Role: d.roles[2]}}
			}
		}
		if !custom {
			a.assignMentions(&d)
			for i, worker := range d.workers {
				switch worker.ID {
				case "front":
					d.workers[i].Role = d.roles[1]
				case "back":
					d.workers[i].Role = d.roles[2]
				}
			}
			if len(tab.Attachments) > 0 || len(tab.QuotedRefs) > 0 {
				a.toast(a.t("team.textOnly"))
				return true
			}
		}
		a.focusPane(pane)
		if th != nil {
			d.source = th.ID
			d.repo, d.base = th.Team.RepoID, th.Team.Base
		} else if tab.NewSessionMode == NewSessionExistingWorktree {
			d.repo, d.base = tab.TargetRepoID, tab.TargetBranch
		} else if len(a.Repos) > 0 && tab.NewSessionMode != NewSessionQuick {
			repo := a.Repos[tab.NewRepoIdx%len(a.Repos)]
			d.repo = repo.ID
			branches := a.repoBranches(repo)
			if len(branches) > 0 {
				idx := tab.NewBranchIdx % len(branches)
				if idx < 0 {
					idx = 0
				}
				d.base = branches[idx]
			}
		}
		if repo := a.repoByID(d.repo); repo != nil && repo.isGitRepo() && !repo.IsDemo {
			if d.base == "" {
				d.base = a.preferredBaseBranch(*repo)
			}
		} else {
			d.repo, d.base = "", ""
		}
		a.prepareContinuation(&d)
		open.Set(true)
		return true
	}
	key := "team-" + pane.ID + "-" + tab.ID
	modeOptions := []string{"single", "multi", "custom"}
	modeIndex := ui.NewSignal(0)
	ui.Dynamic(func() {
		mode := team.mode.Get()
		idx := max(0, slices.Index(modeOptions, mode))
		if modeIndex.Peek() != idx {
			modeIndex.Set(idx)
		}
		ui.Row().Key(key).Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			if th == nil {
				components.SegmentedOptions(p, modeIndex, false, func(i int) {
					option := modeOptions[i]
					if option == "custom" {
						prepare(true)
						return
					}
					modeIndex.Set(i)
					team.mode.Set(option)
				},
					components.SegmentedOption{Key: key + "-single", Label: a.t("team.single")},
					components.SegmentedOption{Key: key + "-multi", Label: a.t("team.multi")},
					components.SegmentedOption{Key: key + "-custom", Label: a.t("team.custom")},
				)
				if mode == "custom" {
					if team.teamName != "" {
						agentCaption(p, team.teamName)
					}
					components.GhostButton(p, a.t("team.edit"), icons.edit, p.TextSecondary, false).Key(key + "-edit").OnClick(func() { prepare(true) })
				} else {
					agentHintText(p, a.t("team.lockHint"))
				}
			} else {
				ui.Icon(graphIcon).Style(s.FontSize(14), s.TextColor(p.TextSecondary), s.NoShrink(true))
				flowLabel(p, a.t("team."+mode))
				if th.Team.TeamName != "" {
					agentCaption(p, th.Team.TeamName)
				} else {
					agentHintText(p, a.t("team.hint"))
				}
			}
		})
	})
	mentionKey := a.renderTeamMentions(p, key, team, th, input, area)
	components.Modal(p, open, 602, "", func() {
		cancel := func() { open.Set(false) }
		submit := func(plan bool) {
			if d.custom {
				team.teamName, team.instructions, team.tester = d.teamName, d.instructions, copyTester(d.tester)
				team.roles = d.roles
				team.workers = d.workers
				team.mode.Set("custom")
				a.markChat()
				open.Set(false)
				return
			}
			if a.activeTab() != tab || tab.ThreadID != "" && a.threadByID(tab.ThreadID) != th || strings.TrimSpace(input.Peek()) != d.goal {
				return
			}
			repo := a.repoByID(d.repo)
			if repo == nil || repo.IsDemo || !repo.isGitRepo() || d.base == "" {
				a.toast(a.t("flow.repoRequired"))
				return
			}
			if th != nil && a.isRemovingWorktree(th) {
				a.toast(a.t("confirm.worktreeBusy"))
				return
			}
			open.Set(false)
			input.Set("")
			tab.ComposerInput, tab.NewPrompt = "", ""
			a.startChatTeam(tab, th, *repo, d, plan)
		}
		if d.custom {
			a.renderTeamSetup(p, key, &d, cancel, submit)
		} else {
			a.renderTeamReview(p, key, &d, cancel, submit, nil)
		}
	})
	return func() bool { return prepare(false) }, mentionKey
}

func (a *App) renderTeamReview(p components.Palette, key string, d *teamDraft, cancel func(), submit func(bool), fields *teamFields) {
	rev := ui.NewSignal(0)
	refresh := func() { bumpSig(rev) }
	title := a.t("team.review")
	if d.custom {
		title = a.t("team.custom")
		if d.manage {
			title = a.t("team.new")
			if d.teamID != "" {
				title = a.t("team.edit")
			}
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
		ui.Icon(graphIcon).Style(s.FontSize(17), s.TextColor(p.Text))
		ui.Text(title).Style(s.FontSize(16), s.FontWeight(components.WeightMedium), s.TextColor(p.Text))
		if fields != nil {
			ui.Box().Style(s.Grow(1))
			if !d.manage {
				ui.Dynamic(func() {
					rev.Get()
					if len(a.flow.teams) == 0 {
						return
					}
					var options []flowOption
					for _, team := range a.flow.teams {
						options = append(options, flowOption{team.ID, team.Name})
					}
					label := d.teamName
					if label == "" {
						label = a.t("team.saved")
					}
					a.flowPickerLabeled(p, key+"-saved", d.teamID, label, options, func(id string) {
						if team := a.savedTeam(id); team != nil {
							d.loadTeam(*team)
							fields.name.Set(d.teamName)
							fields.instructions.Set(d.instructions)
							fields.saving.Set(false)
							refresh()
						}
					})
				})
			}
			components.GhostButton(p, a.t("flow.roles"), nil, p.TextSecondary, false).Key(key + "-library").OnClick(fields.library)
		}
	})
	if fields != nil {
		if d.manage {
			components.TextField(p, key+"-name", fields.name, a.t("team.name")).Label(a.t("team.name"))
		}
		components.Divider(p)
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			flowLabel(p, a.t("agents.members"))
			ui.Box().Style(s.Grow(1))
			ui.Dynamic(func() {
				rev.Get()
				if d.tester == nil {
					components.GhostButton(p, a.t("team.tester"), icons.plus, p.TextSecondary, false).Key(key + "-add-test").OnClick(func() { role := d.roles[0]; d.tester = &role; refresh() })
				}
				components.GhostButton(p, a.t("team.addWorker"), icons.plus, p.Text, false).Key(key + "-worker").Disabled(len(d.workers) >= 12).OnClick(func() { a.addWorker(d); refresh() })
			})
		})
	} else if d.teamName != "" {
		flowLabel(p, d.teamName)
	}
	ui.ScrollView().Key(key+"-roster").Style(s.Width(s.Fill), s.MaxHeight(306)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			if !d.custom {
				ui.Text(truncateRunes(d.goal, 220)).Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(p.TextSecondary))
				ui.Dynamic(func() {
					rev.Get()
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						var projects []flowOption
						for _, r := range a.Repos {
							if !r.IsDemo && r.isGitRepo() {
								projects = append(projects, flowOption{r.ID, r.Name})
							}
						}
						if len(projects) == 0 {
							agentCaption(p, a.t("flow.repoRequired"))
							return
						}
						value := d.repo
						if value == "" {
							value = a.t("team.repo")
						}
						a.flowPicker(p, key+"-project", value, projects, func(id string) {
							d.repo = id
							if repo := a.repoByID(id); repo != nil {
								d.base = a.preferredBaseBranch(*repo)
							} else {
								d.base = ""
							}
							a.prepareContinuation(d)
							refresh()
						})
						if repo := a.repoByID(d.repo); repo != nil {
							var branches []flowOption
							for _, b := range a.repoBranches(*repo) {
								branches = append(branches, flowOption{b, b})
							}
							a.flowPicker(p, key+"-base", d.base, branches, func(b string) { d.base = b; a.prepareContinuation(d); refresh() })
						}
					})
					if d.previous != "" {
						label := a.t("team.previous")
						if d.continueSHA != "" {
							label += " · " + d.continueSHA[:min(len(d.continueSHA), 10)]
						}
						agentCaption(p, label+" · "+truncateRunes(strings.SplitN(d.previous, "\n", 2)[0], 48))
					}
				})
				components.Divider(p)
			}
			ui.Dynamic(func() {
				rev.Get()
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					a.renderTeamAssignments(p, key, d, refresh)
				})
			})
			if fields != nil {
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					var instructions *ui.TextAreaElement
					ui.ButtonBase().Key(key+"-instructions-label").Label(a.t("team.instructions")).Style(s.AlignSelf(s.Start), s.Cursor(s.CursorText)).OnClick(func() { instructions.Focus() }).Children(func() { flowLabel(p, a.t("team.instructions")) })
					instructions = flowTextArea(p, key+"-instructions", fields.instructions, a.t("team.instructionsHint")).Lines(2, 5)
				})
			} else if d.instructions != "" {
				flowLabel(p, a.t("team.instructions"))
				agentHintText(p, d.instructions)
			}
			if !d.custom {
				ui.Text(a.t("flow.teamHint")).Style(s.Width(s.Fill), s.TextColor(p.TextSecondary), s.FontSize(12))
			}
		})
	})
	ui.Dynamic(func() {
		rev.Get()
		ready := true
		for _, role := range teamMembers(d.roles, d.workers, d.tester) {
			if !a.canSelectAgent(Provider(role.Provider)) {
				ready = false
			}
		}
		if d.missingDuty {
			ready = false
			agentHintText(p, a.t("team.missingDuty"))
		} else if !ready {
			agentHintText(p, a.t("flow.agentRequired"))
		}
		if fields != nil && fields.saving.Get() {
			a.renderTeamCopy(p, key, d, fields, ready, refresh)
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			components.GhostButton(p, a.t("rename.cancel"), nil, p.TextSecondary, false).Key(key + "-cancel").OnClick(cancel)
			ui.Box().Style(s.Grow(1))
			if d.custom {
				label := a.t("team.use")
				if d.manage {
					label = a.t("team.save")
					name := strings.TrimSpace(fields.name.Get())
					if name == "" {
						ready = false
					}
					if a.duplicateTeamName(d.teamID, name) {
						ready = false
						agentCaption(p, a.t("team.duplicate"))
					}
				}
				if !d.manage {
					components.SecondaryButton(p, a.t("team.saveAs"), nil).Key(key + "-save-as").Disabled(!ready).OnClick(func() { fields.copyName.Set(""); fields.saving.Set(true) })
				}
				components.PrimaryButton(p, label, icons.check).Key(key + "-use").Disabled(!ready).OnClick(func() {
					d.teamName = strings.TrimSpace(fields.name.Peek())
					d.instructions = strings.TrimSpace(fields.instructions.Peek())
					submit(false)
				})
				return
			}
			disabled := !ready || d.repo == "" || d.goal == ""
			components.SecondaryButton(p, a.t("flow.launch"), nil).Key(key + "-build").Disabled(disabled).OnClick(func() { submit(false) })
			components.PrimaryButton(p, a.t("flow.planFirst"), icons.send).Key(key + "-plan").Disabled(disabled).OnClick(func() { submit(true) })
		})
	})
}

// Snapshot just one round at confirmation. Never reuse another project’s
// work or treat an unfinished checkout as accepted code.
func (a *App) prepareContinuation(d *teamDraft) {
	d.previous, d.continueSHA = "", ""
	if d.source == "" {
		return
	}
	for _, prev := range a.flow.runs {
		if prev.Source != d.source || prev.RepoID != d.repo || prev.Base != d.base || prev.Archived {
			continue
		}
		parts := []string{truncateRunes(prev.Goal, 1200), a.t("flow." + a.flowStatus(prev))}
		for _, i := range []int{flowTest, flowReview} {
			if report := a.flowReport(prev, i); report != "" {
				parts = append(parts, stepTitle(a, prev, i)+" · "+truncateRunes(report, 1000))
			}
		}
		d.previous = strings.Join(parts, "\n")
		if (prev.State == "merge" || prev.State == "done") && prev.Steps[flowReview].Done {
			d.continueSHA = prev.Reviewed
		}
		return
	}
}

func (a *App) startChatTeam(tab *ChatTab, source *Thread, repo Repo, d teamDraft, plan bool) {
	team := &config.ChatTeam{TeamName: d.teamName, TeamInstructions: d.instructions, Tester: copyTester(d.tester), RepoID: d.repo, Base: d.base, Roles: cloneRoles(d.roles), Workers: cloneWorkers(d.workers)}
	created := source == nil
	if created {
		// The new tab hosts the transcript only. The scheduler owns all checkouts.
		lead := d.roles[0]
		provider := Provider(lead.Provider)
		source = &Thread{ID: a.nextID("th"), Title: truncateRunes(d.goal, 44), Workspace: WorkspaceQuick, Provider: provider, ModelID: lead.Model, ModelLabel: modelLabelFor(provider), Mode: a.defaultModeFor(provider), Status: StatusReady}
	}
	source.Team = team
	if created {
		a.Threads = append([]*Thread{source}, a.Threads...)
		tab.ThreadID = source.ID
		tab.clearWorktreeTarget()
		a.ActiveThreadID = source.ID
		a.ActiveFileIdx = 0
		a.recordNav(source.ID)
		a.publishRemoteEvent("thread.created", map[string]string{"thread_id": source.ID})
	}
	msg := &Message{ID: a.nextID("msg-u"), IsUser: true, Text: d.goal}
	source.Messages = append(source.Messages, msg)
	tab.ForceScrollBottom = true
	f := a.newFlow(repo, d.goal, d.roles)
	f.Workers = cloneWorkers(d.workers)
	f.TeamName, f.TeamInstructions = d.teamName, d.instructions
	f.Tester = copyTester(d.tester)
	f.PreviousRound, f.ContinueSHA = d.previous, d.continueSHA

	f.Base, f.Source, f.SourceMessage = d.base, source.ID, msg.ID
	phase := "build"
	if plan {
		phase = "plan"
	}
	a.startFlow(f, phase)
}

func (t *chatTeam) active() bool {
	mode := t.mode.Get()
	return mode == "multi" || mode == "custom"
}

func (a *App) renderTeamSubmit(p components.Palette, tab *ChatTab, th *Thread, input *ui.Signal[string], submit func()) {
	var tester *config.AgentRole
	workers := tab.team.workers
	if th != nil {
		workers = th.Team.Workers
		tester = th.Team.Tester
	} else if tab.team.mode.Peek() != "custom" {
		workers = nil
	} else {
		tester = tab.team.tester
	}
	roles := teamMembers(a.chatRoles(tab, th), workers, tester)
	roleSlotLabel := func(i int, role config.AgentRole) string {
		if role.Name != "" {
			return role.Name
		}
		if i == 0 {
			return a.t("flow.lead")
		}
		if i == len(roles)-1 && len(roles) >= 2 {
			return a.t("flow.review")
		}
		if len(workers) == 0 && i == 1 {
			return a.t("flow.front")
		}
		if len(workers) == 0 && i == 2 {
			return a.t("flow.back")
		}
		return ""
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		for i, role := range roles[:min(6, len(roles))] {
			if role.Provider == "" {
				continue
			}
			tip := joinNotificationParts(roleSlotLabel(i, role), providerDisplayName(Provider(role.Provider)))
			ui.Box().Key(tab.ID + "-member-" + fmt.Sprint(i)).Tooltip(tip).Children(func() {
				renderProviderIcon(Provider(role.Provider), 15, p)
			})
		}
		if len(roles) > 6 {
			agentCaption(p, fmt.Sprintf("+%d", len(roles)-6))
		}
		if th == nil {
			ui.Text(a.t("team.hint")).Style(s.FontSize(12), s.TextColor(p.TextMuted), s.MinWidth(0), s.SingleLine(true), s.Grow(1))
		} else {
			ui.Box().Style(s.Grow(1))
		}
		components.PrimaryButton(p, a.t("team.preview"), icons.chevronR).Key("preview-" + tab.ID).Disabled(func() bool { return strings.TrimSpace(input.Get()) == "" }).OnClick(submit)
	})
}
