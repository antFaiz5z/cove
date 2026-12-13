package coveui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cove/internal/agent"
	"cove/internal/config"
	"cove/internal/git"
	"github.com/egoist/mygo/ui"
)

func TestChatTeam(t *testing.T) {
	for _, locale := range []string{"zh-Hans", "en"} {
		t.Run(locale, func(t *testing.T) {
			root := t.TempDir()
			runSyntheticGit(t, root, "init", "-b", "main")
			runSyntheticGit(t, root, "config", "user.name", "Example")
			runSyntheticGit(t, root, "config", "user.email", "example@example.test")
			runSyntheticGit(t, root, "commit", "--allow-empty", "-m", "initial")
			a, tt := newHeadlessApp(locale == "zh-Hans", locale)
			t.Cleanup(a.Close)
			a.WorktreeRoot = t.TempDir()
			a.PrefsPath = filepath.Join(t.TempDir(), "preferences.json")
			runner := make(flowRunner, 8)
			a.Runner = runner
			th := a.activeThread()
			th.IsDemo = false
			th.Provider = ProviderCodex
			th.WorktreePath = root
			th.Branch = "main"
			th.Status = StatusReady
			th.Messages = []*Message{{ID: "sample-question", IsUser: true, Text: "Add a search box"}, {ID: "sample-reply", Text: "Which results should it show?"}}
			a.Repos = []Repo{{ID: th.RepoID, Path: root, Name: "sample", BaseBranch: "main"}}
			a.EnabledAgents[ProviderCodex] = true
			a.EnabledAgents[ProviderClaude] = true
			a.Sync()
			tt.Frame()
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			shot := func(name string) {
				if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
					tt.Advance(300 * time.Millisecond)
					savePNG(t, filepath.Join(dir, "team-"+locale+"-"+name+".png"), tt.Image())
				}
			}
			if _, ok := tt.Find(a.t("team.single")); ok || tt.HasText(a.t("team.multi")) {
				t.Fatal("existing chat exposes a mode selector")
			}
			a.flow.roles = []config.AgentRole{{ID: "role-31", Name: "Tester", Provider: "codex", Prompt: "Sample test checklist"}}
			goal := "@Claude 负责前端，@Codex 负责后端，@Claude 审查。实现搜索功能，@Tester 负责测试"
			click(a.t("chat.composerPlaceholder"))
			tt.Type(goal)
			if tt.HasText(a.t("team.preview")) {
				t.Fatal("mentions changed single chat mode")
			}
			tab := a.openBlankTab(a.focusedPane())
			a.Sync()
			tt.Frame()
			shot("menu")
			click(a.t("team.custom"))
			shot("custom")
			click(a.t("rename.cancel"))
			click(a.t("team.multi"))
			click(a.t("blank.placeholder"))
			tt.Type("@Cl")
			shot("mentions")
			if !tt.HasText("@Claude") || tt.HasExactText("@Codex") || tt.HasExactText("@copilot") {
				t.Fatal("missing agent completion")
			}
			tt.Key(0, ui.KeyEnter)
			if tab.NewPrompt != "@Claude " || tt.HasText(a.t("team.review")) {
				t.Fatalf("mention submitted prompt %q", tab.NewPrompt)
			}
			tt.Type("负责前端，@Co")
			click("@Codex")
			tt.Type("负责后端，@Claude 审查。实现搜索功能，@Tester 负责测试")
			tt.Key(0, ui.KeyEnter)
			shot("review")
			if !tt.HasText(a.t("flow.planFirst")) || len(runner) != 0 || len(th.Messages) != 2 {
				t.Fatal("expected review before sending")
			}
			click(a.t("rename.cancel"))
			if tab.NewPrompt != goal {
				t.Fatal("cancel discarded draft")
			}
			click(a.t("team.preview"))
			click(a.t("flow.planFirst"))
			th = a.activeThread()
			if len(a.flow.runs) != 1 || a.flow.page != "" || th == nil || tab.ThreadID != th.ID || tab.NewPrompt != "" {
				t.Fatal("chat context lost")
			}
			if !tt.HasText(a.t("team.preview")) || tt.HasText(a.t("team.custom")) || tt.HasExactText(a.t("chat.quickChatPill")) || tt.HasExactText(a.t("chat.modeTUI")) {
				t.Fatal("new team chat mode was not locked")
			}
			f := a.flow.runs[0]
			if f.Source != th.ID || f.Goal != goal || f.Roles[1].Provider != "claude" || f.Roles[2].Provider != "codex" || f.Roles[3].Provider != "claude" {
				t.Fatalf("assignment mismatch: %+v", f.Roles)
			}
			next := func() flowTurn {
				frameUntil(t, tt, "team turn", func() bool { return len(runner) > 0 || f.Error != "" })
				if f.Error != "" {
					t.Fatal(f.Error)
				}
				return <-runner
			}
			finish := func(turn flowTurn, reply string) {
				turn.emit(agent.Event{Kind: agent.EventText, Text: reply})
				turn.emit(agent.Event{Kind: agent.EventDone})
				tt.Frame()
			}
			finish(next(), "sample analysis\nCOVE_TASK_DONE")
			finish(next(), `{"tasks":[{"id":"ui","role":"front","title":"Search page"},{"id":"api","role":"back","title":"Search endpoint"}]}`)
			tt.Frame()
			shot("plan")
			if f.State != "confirm" || len(runner) != 0 || !tt.HasText(a.t("flow.cardTitle")) || f.Steps[flowPlan].ThreadID == th.ID {
				t.Fatal("missing inline approval", f.State)
			}
			click(a.t("flow.editPlan"))
			if a.flow.page != "" || !tt.HasText(a.t("flow.savePlan")) {
				t.Fatal("editing left the conversation")
			}
			shot("edit")
			click(a.t("flow.savePlan"))
			if f.State != "confirm" || a.flow.page != "" || len(runner) != 0 {
				t.Fatal("editing bypassed confirmation")
			}
			click(a.t("flow.approve"))
			one, two := next(), next()
			if one.req.WorktreePath == two.req.WorktreePath || one.req.Provider == two.req.Provider {
				t.Fatal("expected two isolated agents")
			}
			for i, turn := range []flowTurn{one, two} {
				if err := os.WriteFile(filepath.Join(turn.req.WorktreePath, []string{"sample-ui", "sample-api"}[i]), []byte("example"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			finish(one, "sample result\nCOVE_TASK_DONE")
			finish(two, "second result\nCOVE_TASK_DONE")
			if f.State != "integrate" || a.flow.page != "" {
				t.Fatal("expected integration gate in chat", f.State)
			}
			click(a.t("flow.continue"))
			if f.State != "integrate" {
				t.Fatal("integration started before confirmation")
			}
			click(a.t("flow.confirmAction") + " · " + a.t("flow.continue"))
			checks := next()
			if !strings.Contains(checks.req.Prompt, "Sample test checklist") {
				t.Error("test step did not use selected tester")
			}
			finish(checks, "Sample checks passed\nCOVE_PASS")
			finish(next(), "Sample review passed\nCOVE_PASS")
			if f.State != "accept" || a.flow.page != "" {
				t.Fatal("review lost the original chat", f.State)
			}
			tt.Frame()
			if !tt.HasText(a.tf("commit.fileCount", map[string]any{"count": 2})) || !tt.HasText(a.t("flow.testsPassed")) || !tt.HasText(a.t("flow.reviewPassed")) {
				t.Error("missing acceptance summary")
			}
			shot("accept")
			click(a.tf("commit.fileCount", map[string]any{"count": 2}))
			frameUntil(t, tt, "reviewed files", func() bool { return tt.HasText("sample-ui") && tt.HasText("sample-api") })
			click(a.t("flow.graph"))
			tt.Frame()
			click(a.t("flow.signoff"))
			if f.State != "merge" || a.activeThread() != th {
				t.Fatal("inline acceptance failed")
			}
			a.savePreferences()
			a.drainPersistence()
			prefs, err := config.Load(a.PrefsPath)
			if err != nil {
				t.Fatal(err)
			}
			b, bt := newHeadlessApp(false, locale)
			defer b.Close()
			b.ApplyPreferences("", prefs)
			b.Sync()
			bt.Frame()
			if b.activeThread() == nil || b.activeThread().ID != th.ID || !bt.HasText(b.t("team.preview")) || bt.HasText(b.t("team.custom")) {
				t.Fatal("lost locked team on restore")
			}
			if err := bt.Click(b.t("chat.composerPlaceholder")); err != nil {
				t.Fatal(err)
			}
			bt.Type("Another example")
			bt.Key(0, ui.KeyEnter)
			if !bt.HasText(b.t("team.review")) || !bt.HasText("sample") {
				t.Fatal("followup lost team or project")
			}
			if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
				bt.Advance(300 * time.Millisecond)
				savePNG(t, filepath.Join(dir, "team-"+locale+"-continue.png"), bt.Image())
			}
			if !bt.HasText(b.t("team.tester")) {
				t.Error("restored team lost its tester")
			}
			b.WorktreeRoot = t.TempDir()
			b.Runner = runner
			if err := bt.Click(b.t("flow.planFirst")); err != nil {
				t.Fatal(err)
			}
			follow := b.flow.runs[0]
			if stepRole(follow, flowTest).ID != "role-31" {
				t.Error("followup lost tester role")
			}
			frameUntil(t, bt, "continued planning", func() bool { return len(runner) > 0 || follow.Error != "" })
			if follow.Error != "" {
				t.Fatal(follow.Error)
			}
			turn := <-runner
			if !strings.Contains(turn.req.Prompt, goal) || !strings.Contains(turn.req.Prompt, "Sample review passed") {
				t.Error("followup lost previous outcome")
			}
			if _, err := os.Stat(filepath.Join(turn.req.WorktreePath, "sample-ui")); err != nil {
				t.Error("followup lost accepted changes", err)
			}
			turn.emit(agent.Event{Kind: agent.EventDone, Outcome: agent.TurnCancelled})
			bt.Frame()
			label := a.t("flow.localMerge") + " · main"
			shot("merge")
			click(label)
			shot("armed")
			click(a.t("flow.confirmAction") + " · " + label)
			frameUntil(t, tt, "local merge", func() bool { return f.State == "merged" || f.Error != "" })
			if f.State != "merged" || git.HeadSHA(t.Context(), root) != f.Reviewed {
				t.Fatal("merge failed", f.Error)
			}

		})
	}
}

func TestChatTeamAssignments(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	a.EnabledAgents[ProviderClaude] = true
	a.EnabledAgents[ProviderCodex] = true
	for _, goal := range []string{"dev@example.test @git-diff @src/main.go @Codex.md", "@Claude/path @Codex/file", "@api check the search route"} {
		d := teamDraft{goal: goal}
		if a.assignMentions(&d) != 0 {
			t.Fatalf("unexpected assignment in %s", goal)
		}
	}
	mixed := teamDraft{goal: "@Codex backend, @Claude build the form"}
	if a.assignMentions(&mixed) != 2 || mixed.roles[2].Provider != "codex" || mixed.roles[1].Provider != "claude" {
		t.Fatal("fallback assignment overwrote explicit backend")
	}
	d := teamDraft{goal: "@Claude负责前端，@Codex负责后端，完成后交给@Gemini审查。"}
	if a.assignMentions(&d) != 3 || d.roles[1].Provider != "claude" || d.roles[2].Provider != "codex" || d.roles[3].Provider != "" || d.missing[3] != "Gemini" {
		t.Fatalf("unresolved role was lost: %+v", d)
	}
	a.flow.roles = []config.AgentRole{{ID: "role-1", Name: "Gemini", Provider: "claude", Model: "sample-model", Prompt: "sample prompt"}}
	d = teamDraft{goal: "@Codex backend, @Claude frontend, @Gemini review"}
	if a.assignMentions(&d) != 3 || !d.roles[3].Equal(a.flow.roles[0]) {
		t.Fatalf("saved role was lost: %+v", d)
	}
}

func TestNewChatTeam(t *testing.T) {
	a, tt := newHeadlessApp(true, "zh-Hans")
	defer a.Close()
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	runSyntheticGit(t, root, "config", "user.name", "Example")
	runSyntheticGit(t, root, "config", "user.email", "example@example.test")
	runSyntheticGit(t, root, "commit", "--allow-empty", "-m", "initial")
	a.WorktreeRoot = t.TempDir()
	runner := make(flowRunner, 4)
	a.Runner = runner
	a.Repos = []Repo{{ID: "sample", Path: root, Name: "example", BaseBranch: "main"}}
	a.EnabledAgents[ProviderClaude] = true
	a.EnabledAgents[ProviderCodex] = true
	a.flow.roles = []config.AgentRole{{ID: "role-1", Name: "Example", Provider: "claude", Model: "sample-model"}}
	previous := a.activeTab()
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
	click(modelLabelFor(tab.NewProvider))
	click("Example · " + modelLabelFor(ProviderClaude))
	click(a.t("team.use"))
	if tab.team.roles[0].ID != "role-1" || previous.team != nil && previous.team.active() {
		t.Fatal("role selection or tab isolation failed")
	}
	click(a.t("blank.placeholder"))
	tt.Type("Sample project")
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		tt.Advance(300 * time.Millisecond)
		savePNG(t, filepath.Join(dir, "team-blank.png"), tt.Image())
	}
	click(a.t("team.preview"))
	if !tt.HasText(a.t("team.review")) || len(a.flow.runs) > 0 {
		t.Fatal("missing review")
	}
	click(a.t("rename.cancel"))
	if tab.NewPrompt != "Sample project" {
		t.Fatal("lost new chat prompt")
	}
	click(a.t("team.multi"))
	click(a.t("team.custom"))
	if !tt.HasText("Example · " + modelLabelFor(ProviderClaude)) {
		t.Fatal("custom team was discarded on mode switch")
	}
	click(a.t("rename.cancel"))
	click(a.t("team.custom"))
	click(a.t("team.remove") + " · " + a.t("flow.back"))
	click(a.t("flow.roles"))
	click(a.t("team.add"))
	click(a.t("team.use"))
	tab.QuotedRefs = []string{"git-diff"}
	click(a.t("blank.placeholder"))
	tt.Key(0, ui.KeyEnter)
	if len(a.flow.runs) > 0 || tab.NewPrompt == "" || len(tab.QuotedRefs) == 0 || tt.HasText(a.t("team.review")) {
		t.Fatal("silently dropped quote")
	}
	tab.QuotedRefs = nil
	click(a.t("blank.placeholder"))
	tt.Key(0, ui.KeyEnter)
	click(a.t("flow.launch"))
	if len(a.flow.runs) != 1 || a.flow.page != "" || tab.ThreadID == "" || tab.ThreadID != a.flow.runs[0].Source || tab.NewPrompt != "" {
		t.Fatal("new team chat not opened")
	}
	tt.Frame()
	if !tt.HasText(a.t("flow.cardTitle")) {
		t.Fatal("missing team card in new chat")
	}
	f := a.flow.runs[0]
	if len(f.Tasks) != 2 || f.Tasks[0].ID != "front" || f.Tasks[1].Role.ID != "role-1" || a.activeThread().Team == nil || !tt.HasExactText(a.t("team.custom")) {
		t.Fatal("custom team assignments not dispatched", f.Tasks)
	}
	frameUntil(t, tt, "parallel team", func() bool { return len(runner) == 2 || f.Error != "" })
	if f.Error != "" {
		t.Fatal(f.Error)
	}
	for range 2 {
		turn := <-runner
		turn.emit(agent.Event{Kind: agent.EventText, Text: "example change\nCOVE_TASK_DONE"})
		turn.emit(agent.Event{Kind: agent.EventDone})
		tt.Frame()
	}
	if f.State != "integrate" {
		t.Fatal("direct dispatch skipped integration", f.State)
	}
}

func TestTeamRoleLibrary(t *testing.T) {
	a, tt := newHeadlessApp(true, "zh-Hans")
	defer a.Close()
	a.EnabledAgents[ProviderClaude] = true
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
	click(a.t("flow.roles"))
	click(a.t("flow.newRole"))
	click(a.t("flow.roleExample"))
	tt.Type("Sample Designer")
	click(a.t("flow.promptHint"))
	tt.Type("Inspect sample components.")
	click(a.t("flow.saveRole"))
	if len(a.flow.roles) != 1 || a.flow.roles[0].Name != "Sample Designer" {
		t.Fatal("missing library role")
	}
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		tt.Advance(300 * time.Millisecond)
		savePNG(t, filepath.Join(dir, "team-library.png"), tt.Image())
	}
	click(a.t("team.findRole"))
	tt.Type("none")
	if tt.HasText("Sample Designer") {
		t.Fatal("unmatched role visible")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("design")
	click(a.t("approval.edit"))
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		tt.Advance(300 * time.Millisecond)
		savePNG(t, filepath.Join(dir, "team-editor.png"), tt.Image())
	}
	click(a.t("flow.promptHint"))
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyRight)
	tt.Type(" Check layout.")
	click(a.t("flow.saveRole"))
	if len(a.flow.roles) != 1 || a.flow.roles[0].Prompt != "Inspect sample components. Check layout." {
		t.Fatal("role not updated", a.flow.roles)
	}
	click(a.t("team.add"))
	click(a.t("team.remove") + " · Sample Designer")
	click(a.t("flow.roles"))
	click(a.t("team.add"))
	click(a.t("team.use"))
	click(a.t("blank.placeholder"))
	tt.Type("@Sam")
	tt.Key(0, ui.KeyTab)
	if tab.NewPrompt != "@[Sample Designer] " {
		t.Fatalf("unexpected role completion %q", tab.NewPrompt)
	}
	click(a.t("team.preview"))
	if !tt.HasText("Sample Designer") {
		t.Fatal("missing selected role")
	}
	click(a.t("rename.cancel"))
	click(a.t("team.custom"))
	click(a.t("flow.roles"))
	click(a.t("approval.delete"))
	if len(a.flow.roles) != 1 {
		t.Fatal("deleted without confirmation")
	}
	click(a.t("flow.confirmAction") + " · " + a.t("approval.delete"))
	if len(a.flow.roles) != 0 || tab.NewPrompt == "" {
		t.Fatal("deletion failed or lost draft")
	}
}

func TestTeamWorkers(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	r := config.AgentRole{ID: "role-1", Name: "Sample QA", Provider: "claude", Prompt: "Sample checks"}
	f := &config.Flow{Workers: []config.TeamWorker{{ID: r.ID, Role: r}}}
	a.flow.roles = []config.AgentRole{{ID: r.ID, Provider: "codex", Name: "Other"}}
	if team := flowParticipants(f); len(team) != 3 || !team[1].Equal(r) {
		t.Fatal("planner listed removed workers", team)
	}
	const planned = `{"tasks":[{"id":"qa","title":"UI checks","role":"role-1"}]}`
	tasks, err := a.parseTasks(f, planned)
	if err != nil || len(tasks) != 1 || !tasks[0].Role.Equal(r) {
		t.Fatal("planned role changed after library edit", err)
	}
	if _, err := a.parseTasks(f, `{"tasks":[{"id":"api","title":"backend","role":"back"}]}`); err == nil {
		t.Fatal("removed worker was still available")
	}
}

func TestTeamMentionKeys(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.EnabledAgents[ProviderClaude] = true
	a.EnabledAgents[ProviderCodex] = true
	tab := a.openBlankTab(a.focusedPane())
	a.Sync()
	tt.Frame()
	for _, s := range []string{a.t("team.multi"), a.t("blank.placeholder")} {
		if err := tt.Click(s); err != nil {
			t.Fatal(err)
		}
	}
	for _, opt := range availableModels {
		a.EnabledAgents[opt.Provider] = true
	}
	a.flow.roles = []config.AgentRole{{ID: "role-7", Name: "Tester", Provider: "codex"}}
	tt.Type("@")
	if !tt.HasExactText("@Tester") {
		t.Fatal("role suggestions inaccessible beyond first page")
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if tab.NewPrompt != "@Codex " {
		t.Fatal("arrow selection failed", tab.NewPrompt)
	}
	tt.Type("@")
	tt.Key(0, ui.KeyEscape)
	if tt.HasExactText("@Claude") {
		t.Fatal("Escape did not dismiss")
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Type("@")
	if !tt.HasExactText("@Claude") {
		t.Fatal("second @ failed to reopen")
	}
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText(a.t("team.review")) {
		t.Fatal("stale suggestions intercepted submit after moving the cursor")
	}
}

func TestTeamChatShortcuts(t *testing.T) {
	a, tt := newHeadlessApp(true, "en")
	defer a.Close()
	a.Runner = make(flowRunner, 4)
	th := &Thread{ID: "sample-team", Title: "Sample", Workspace: WorkspaceQuick, Provider: ProviderClaude}
	th.Team = &config.ChatTeam{Roles: [4]config.AgentRole{{Provider: "claude"}, {Provider: "codex"}, {Provider: "claude"}, {Provider: "codex"}}}
	th.Status = StatusReady
	a.Threads = append(a.Threads, th)
	a.openThreadInPane(a.focusedPane(), th.ID)
	tab := a.activeTab()
	a.Sync()
	tt.Frame()
	if err := tt.Click(a.t("chat.composerPlaceholder")); err != nil {
		t.Fatal(err)
	}
	tt.Type("Sample draft")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyEnter)
	if len(th.Messages) > 0 || tab.ComposerInput != "Sample draft" || !tt.HasText(a.t("team.review")) {
		t.Fatal("steer shortcut bypassed team review")
	}
}

func TestTeamWorkerMention(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	a.EnabledAgents[ProviderCodex] = true
	d := teamDraft{workers: []config.TeamWorker{{ID: "back", Role: config.AgentRole{Provider: "claude"}}}, goal: "@Codex build the example"}
	a.assignMentions(&d)
	if d.roles[2].Provider != "codex" {
		t.Fatal("mention assigned to a removed worker")
	}
}

func TestTeamGoalDraftSwitch(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	tab := a.openBlankTab(a.focusedPane())
	tab.NewProvider = ProviderCodex
	a.EnabledAgents[ProviderCodex] = true
	a.Sync()
	tt.Frame()
	editor, ok := tt.Find(a.t("blank.placeholder"))
	if !ok {
		t.Fatal("missing editor")
	}
	tt.ClickAt(editor.Center())
	tt.Type("/goal Verify sample")
	tt.Frame()
	for _, tc := range []struct{ mode, visible string }{
		{"multi", "/goal Verify sample"},
		{"single", "Verify sample"},
	} {
		if err := tt.Click(a.t("team." + tc.mode)); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.ClickAt(editor.Center())
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Key(ui.Cmd, ui.KeyC)
		if got := tt.Clipboard(); got != tc.visible || tab.NewPrompt != "/goal Verify sample" {
			t.Errorf("%s: editor %q, want %q, full draft %q", tc.mode, got, tc.visible, tab.NewPrompt)
		}
	}
}
