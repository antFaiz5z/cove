package coveui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cove/internal/agent"
	"cove/internal/config"
)

func TestSavedTeamLifecycle(t *testing.T) {
	for _, locale := range []string{"en", "zh-Hans"} {
		t.Run(locale, func(t *testing.T) {
			a, tt := newHeadlessApp(locale == "zh-Hans", locale)
			defer a.Close()
			a.PrefsPath = filepath.Join(t.TempDir(), "prefs.json")
			a.EnabledAgents[ProviderCodex], a.EnabledAgents[ProviderClaude] = true, true
			a.flow.roles = []config.AgentRole{{ID: "role-1", Name: "Sample architect", Provider: "claude", Prompt: "Outline the work"}}
			shot := func(name string) {
				if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
					tt.Advance(300 * time.Millisecond)
					savePNG(t, filepath.Join(dir, "saved-"+locale+"-"+name+".png"), tt.Image())
				}
			}
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					shot("error")
					t.Fatal(err)
				}
			}
			click("Agents")
			click(a.t("agents.team"))
			click(a.t("team.new"))
			click(a.t("team.name"))
			tt.Type("Sample delivery")
			click(a.t("team.instructions"))
			tt.Type("Preserve sample data")
			click(modelLabelFor(Provider(a.defaultRole().Provider)))
			click("Sample architect · " + modelLabelFor(ProviderClaude))
			click(a.t("team.addWorker"))
			shot("editor")
			click(a.t("team.save"))
			if !tt.HasText("Sample delivery") || !tt.HasText("Preserve sample data") || !tt.HasText("Sample architect") {
				shot("error")
				t.Fatal("saved team missing")
			}
			click(a.t("flow.lead") + " · Sample architect")
			if !tt.HasText("Outline the work") {
				t.Fatal("missing role instructions")
			}
			shot("profile")
			click(a.t("team.use"))
			tab := a.activeTab()
			if tab.team == nil || tab.team.mode.Peek() != "custom" || len(tab.team.workers) != 2 || tab.team.roles[0].ID != "role-1" {
				t.Fatal("new chat did not receive saved assignments")
			}
			click("Agents")
			click(a.t("team.edit"))
			click(a.t("team.addWorker"))
			click(a.t("team.save"))
			if len(tab.team.workers) != 2 {
				t.Fatal("edited an open draft")
			}
			done := make(chan error, 1)
			a.savePreferencesAfter(func(err error) { done <- err })
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			prefs, err := config.Load(a.PrefsPath)
			if err != nil {
				t.Fatal(err)
			}
			a.restoreFlows(prefs)
			a.goFlow("")
			tab = a.openBlankTab(a.focusedPane())
			a.Sync()
			tt.Frame()
			click(a.t("team.custom"))
			click(a.t("team.saved"))
			click("Sample delivery")
			click(a.t("team.use"))
			if len(tab.team.workers) != 3 || tab.team.roles[0].Prompt != "Outline the work" {
				t.Fatal("lost saved team on restart")
			}
			click("Agents")
			click(a.t("agents.team"))
			click(a.t("team.delete"))
			click(a.t("flow.confirmAction") + " · " + a.t("team.delete"))
			if tt.HasText("Sample delivery") || len(tab.team.workers) != 3 {
				t.Fatal("delete leaked into the chat or failed")
			}
		})
	}
}

func sampleSavedTeam() config.SavedTeam {
	lead := config.AgentRole{ID: "role-11", Name: "Outline", Provider: "claude", Prompt: "Outline sample work"}
	worker := config.AgentRole{ID: "role-12", Name: "Writer", Provider: "codex", Prompt: "Write sample docs"}
	tester := config.AgentRole{Provider: "codex", Prompt: "Sample checks"}
	return config.SavedTeam{ID: "team-20", Name: "Sample docs", Instructions: "Use sample terms", Coordinator: lead, Reviewer: lead, Tester: &tester, Workers: []config.TeamWorker{{ID: "worker-1", Role: worker}}}
}

func TestSavedTeamAssignment(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	a.EnabledAgents[ProviderClaude], a.EnabledAgents[ProviderCodex] = true, true
	team := sampleSavedTeam()
	a.flow.roles = []config.AgentRole{team.Workers[0].Role}
	for _, goal := range []string{"@Writer document frontend options", "@Codex document the sample", "@Claude explain the sample"} {
		d := teamDraft{goal: goal}
		d.loadTeam(team)
		a.assignMentions(&d)
		if d.missingDuty || !d.roles[0].Equal(team.Coordinator) || !d.roles[3].Equal(team.Reviewer) || !d.workers[0].Role.Equal(team.Workers[0].Role) {
			t.Errorf("mention changed roster for %q", goal)
		}
	}
}

func TestSavedTeamLimits(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	team := sampleSavedTeam()
	broken := team
	broken.ID = "team-21"
	broken.Workers = nil
	duplicate := team
	duplicate.ID = "team-22"
	duplicate.Workers = []config.TeamWorker{team.Workers[0], team.Workers[0]}
	a.restoreFlows(config.Preferences{Teams: []config.SavedTeam{team, team, broken, duplicate}})
	if len(a.flow.teams) != 1 {
		t.Fatal("invalid saved rosters could create duplicate nodes", len(a.flow.teams))
	}
	d := teamDraft{}
	d.loadTeam(team)
	for range 14 {
		a.addWorker(&d)
	}
	if len(d.workers) != 12 || !validPlan(a.teamTasks(d.workers)) {
		t.Fatal("team exceeds planner limit or generated duplicate IDs")
	}
}

func TestSavedTeamBoard(t *testing.T) {
	a, tt := newHeadlessApp(true, "zh-Hans")
	defer a.Close()
	a.Repos = []Repo{{ID: "example", Name: "Example", BaseBranch: "main"}}
	a.EnabledAgents[ProviderClaude], a.EnabledAgents[ProviderCodex] = true, true
	team := sampleSavedTeam()
	a.flow.teams = []config.SavedTeam{team}
	for _, label := range []string{"编排中心", a.t("flow.templates"), team.Name} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	a.flow.prompt.Set("Sample goal")
	tt.Frame()
	if !tt.HasText(team.Instructions) || tt.HasExactText(a.t("flow.front")) || !tt.HasText("Writer") {
		t.Error("wrong assignments in workflow editor")
	}
	a.submitFlow("draft")
	f := a.flow.runs[0]
	if f.TeamInstructions != team.Instructions || len(f.Workers) != 1 || len(f.Tasks) != 0 || f.Tester == nil || !f.Tester.Equal(*team.Tester) {
		t.Fatal("draft lost roster")
	}
	a.showFlow(f)
	tt.Frame()
	if tt.HasExactText(a.t("flow.front")) || !tt.HasText("Writer") || len(f.Tasks) != 0 {
		t.Fatal("workflow graph must preview actual workers without committing a plan")
	}
	f.State = "done"
	a.editFlow(f, nil)
	if a.flow.draft.TeamInstructions != team.Instructions || a.flow.draft.TeamName != team.Name {
		t.Fatal("lost team on reuse")
	}
}

func TestSavedTeamDispatch(t *testing.T) {
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	runSyntheticGit(t, root, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "--allow-empty", "-m", "seed")
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.WorktreeRoot = t.TempDir()
	a.Repos = []Repo{{ID: "example", Path: root, Name: "sample", BaseBranch: "main"}}
	a.EnabledAgents[ProviderClaude], a.EnabledAgents[ProviderCodex] = true, true
	runner := make(flowRunner, 4)
	a.Runner = runner
	team := sampleSavedTeam()
	a.flow.teams = []config.SavedTeam{team}
	tab := a.openBlankTab(a.focusedPane())
	a.Sync()
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click(a.t("team.custom"))
	click(a.t("team.saved"))
	click(team.Name)
	click(a.t("team.use"))
	click(a.t("blank.placeholder"))
	tt.Type("Document the sample")
	click(a.t("team.preview"))
	if !tt.HasText(team.Instructions) {
		t.Fatal("missing shared instructions at confirmation")
	}
	click(a.t("flow.planFirst"))
	f := a.flow.runs[0]
	th := a.threadByID(tab.ThreadID)
	if th.Team.TeamInstructions != team.Instructions || th.Team.TeamName != team.Name {
		t.Fatal("team missing in chat")
	}
	a.flow.teams[0].Workers[0].Role.Prompt = "New prompt"
	a.flow.teams[0].Tester.Prompt = "New checklist"
	turn := func(coordinator bool, reply string) {
		t.Helper()
		frameUntil(t, tt, "saved team turn", func() bool { return len(runner) > 0 || f.Error != "" })
		if f.Error != "" {
			t.Fatal(f.Error)
		}
		step := <-runner
		if step.req.Coordinator != coordinator || !strings.Contains(step.req.Prompt, "Use sample terms") || strings.Contains(step.req.Prompt, "New prompt") {
			t.Error("wrong turn instructions", f.Phase)
		}
		if !coordinator && (step.req.Provider != "codex" || !strings.Contains(step.req.Prompt, "Write sample docs")) {
			t.Error("wrong worker")
		}
		step.emit(agent.Event{Kind: agent.EventText, Text: reply})
		step.emit(agent.Event{Kind: agent.EventDone})
		tt.Frame()
	}
	turn(true, "Sample analysis\nCOVE_TASK_DONE")
	turn(true, `{"tasks":[{"id":"docs","title":"Write docs","role":"worker-1"}]}`)
	if f.State != "confirm" || len(runner) > 0 {
		t.Fatal("missing approval", f.State)
	}
	click(a.t("flow.approve"))
	turn(false, "Sample results\nCOVE_TASK_DONE")
	f.RepairOwner = "docs"
	for _, i := range []int{flowTest, flowReview, flowFix} {
		if prompt := a.flowPrompt(f, i); !strings.Contains(prompt, team.Instructions) || strings.Contains(prompt, "New checklist") {
			t.Error("lost instructions or leaked edits", i)
		}
	}
}

func TestSavedTeamFromChat(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.EnabledAgents[ProviderClaude], a.EnabledAgents[ProviderCodex] = true, true
	team := sampleSavedTeam()
	a.flow.teams = []config.SavedTeam{team}
	tab := a.openBlankTab(a.focusedPane())
	a.Sync()
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click(a.t("team.custom"))
	click(a.t("team.saved"))
	click(team.Name)
	click(a.t("team.addWorker"))
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		tt.Advance(300 * time.Millisecond)
		savePNG(t, filepath.Join(dir, "team-copy.png"), tt.Image())
	}
	tt.Resize(880, 580)
	tt.Frame()
	click(a.t("team.saveAs"))
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		tt.Advance(300 * time.Millisecond)
		savePNG(t, filepath.Join(dir, "team-inline.png"), tt.Image())
	}
	if !tt.HasText("Writer · " + modelLabelFor(ProviderCodex)) {
		t.Fatal("keep the roster visible while naming a copy")
	}
	click(a.t("team.name"))
	tt.Type(" sample DOCS ")
	click(a.t("team.save"))
	if !tt.HasText(a.t("team.duplicate")) || len(a.flow.teams) != 1 {
		t.Fatal("duplicate team name accepted")
	}
	click(a.t("team.name"))
	tt.Type("copy")
	click(a.t("team.save"))
	if len(a.flow.teams) != 2 || len(a.flow.teams[0].Workers) != 1 || len(a.flow.teams[1].Workers) != 2 || a.flow.teams[1].Instructions != team.Instructions || a.flow.teams[1].ID == team.ID {
		t.Fatal("save as overwrote source or lost details", a.flow.teams)
	}
	click(a.t("team.use"))
	if tab.team.teamName != a.flow.teams[1].Name || !tt.HasText(tab.team.teamName) {
		t.Fatal("chat did not keep copy")
	}
	click(a.t("team.edit"))
	click(a.t("team.addWorker"))
	click(a.t("rename.cancel"))
	if len(tab.team.workers) != 2 {
		t.Fatal("cancel changed the chat team")
	}
	click(a.t("blank.placeholder"))
	tt.Type("@Wri")
	if !tt.HasText("@Writer") {
		t.Error("team role missing from completion after library change")
	}
}

func TestSavedTeamDirectStart(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.EnabledAgents[ProviderClaude], a.EnabledAgents[ProviderCodex] = true, true
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	runSyntheticGit(t, root, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "--allow-empty", "-m", "seed")
	a.WorktreeRoot = t.TempDir()
	a.Repos = []Repo{{ID: "example", Path: root, Name: "sample", BaseBranch: "main"}}
	runner := make(flowRunner, 3)
	a.Runner = runner
	team := sampleSavedTeam()
	f := a.newFlow(a.Repos[0], "Sample goal", [4]config.AgentRole{0: team.Coordinator, 3: team.Reviewer})
	f.Workers, f.TeamInstructions = team.Workers, team.Instructions
	a.startFlow(f, "build")
	frameUntil(t, tt, "direct start", func() bool { return len(runner) > 0 || f.Error != "" })
	if f.Error != "" {
		t.Fatal(f.Error)
	}
	turn := <-runner
	if len(f.Tasks) != 1 || turn.req.Coordinator || turn.req.Provider != "codex" || !strings.Contains(turn.req.Prompt, team.Instructions) {
		t.Fatal("wrong dispatch")
	}
	turn.emit(agent.Event{Kind: agent.EventText, Text: "Example output\nCOVE_TASK_DONE"})
	turn.emit(agent.Event{Kind: agent.EventDone})
	tt.Frame()
	if f.State != "integrate" || len(runner) > 0 {
		t.Fatal("extra worker started", f.State)
	}
}
