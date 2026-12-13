package coveui

import (
	"slices"
	"strings"
	"testing"

	"cove/internal/agent"
	"cove/internal/config"
	"cove/internal/core"
	"cove/internal/git"
)

func TestTeamHostRejectsDirectMessages(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			a, tt := newHeadlessApp(dark, "en")
			defer a.Close()
			r := make(flowRunner, 5)
			a.Runner = r
			th := &Thread{ID: "sample-host", Title: "sample", Workspace: WorkspaceQuick, Provider: ProviderCodex, Team: &config.ChatTeam{RepoID: "sample", Base: "main"}, Status: StatusReady}
			a.Threads = append(a.Threads, th)
			a.openThreadInPane(a.focusedPane(), th.ID)
			tt.Frame()
			ad := &desktopRemoteAdapter{app: a}
			_, err := ad.SendMessage(t.Context(), th.ID, core.SendMessageInput{Text: "@Claude frontend @Codex backend"})
			if err == nil || err.Error() != a.t("team.desktopOnly") || len(th.Messages) != 0 {
				t.Fatal("remote message bypassed team confirmation")
			}
			th.Messages = []*Message{{ID: "q", IsUser: true, Text: "sample"}, {ID: "a", Text: "answer"}}
			pane := a.focusedPane()
			tab := a.activeTab()
			tab.ComposerInput = "draft"
			a.retryLastPrompt(pane, tab, th)
			a.dispatchQueuedMessage(tab, th, QueuedMessage{Text: "queued"})
			if len(th.Messages) != 2 || tab.ComposerInput != "draft" || len(r) != 0 {
				t.Fatal("direct dispatch bypassed team confirmation")
			}
		})
	}
}

func TestTeamSelectedBranch(t *testing.T) {
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	runSyntheticGit(t, root, "config", "user.name", "Example")
	runSyntheticGit(t, root, "config", "user.email", "example@example.test")
	runSyntheticGit(t, root, "commit", "--allow-empty", "-m", "initial")
	wt := t.TempDir() + "/sample"
	runSyntheticGit(t, root, "worktree", "add", "-b", "feature/sample", wt)
	runSyntheticGit(t, wt, "commit", "--allow-empty", "-m", "other")
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.Runner = make(flowRunner, 5)
	a.WorktreeRoot = t.TempDir()
	a.EnabledAgents[ProviderClaude] = true
	a.EnabledAgents[ProviderCodex] = true
	repo := Repo{ID: "sample", Name: "sample", Path: root, BaseBranch: "main", Branches: []string{"main", "feature/sample"}}
	a.Repos = []Repo{repo}
	a.Threads = append(a.Threads, &Thread{ID: "th-sample", RepoID: repo.ID, Title: "sample", Branch: "feature/sample", BaseBranch: "main", Workspace: WorkspaceWorktree, WorktreePath: wt, Provider: ProviderCodex})
	tab := a.openBlankTabInMode(a.focusedPane(), NewSessionExistingWorktree)
	a.Sync()
	tt.Frame()
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatal(err)
		}
	}
	click(a.t("team.multi"))
	tab.ensureNewPromptSig().Set("Sample goal")
	tt.Frame()
	click(a.t("team.preview"))
	if !tt.HasText(a.t("team.review")) {
		t.Fatal("review not open")
	}
	target := tab.TargetBranch
	click(a.t("flow.planFirst"))
	if len(a.flow.runs) != 1 {
		t.Fatal("run not started")
	}
	f := a.flow.runs[0]
	r := a.Runner.(flowRunner)
	frameUntil(t, tt, "mock plan", func() bool { return len(r) > 0 || f.Error != "" })
	if f.Error != "" {
		t.Fatal(f.Error)
	}
	turn := <-r
	if target != "feature/sample" || f.Base != target || git.HeadSHA(t.Context(), turn.req.WorktreePath) != git.HeadSHA(t.Context(), wt) {
		t.Fatalf("expected feature worktree, got %s", f.Base)
	}
	turn.emit(agent.Event{Kind: agent.EventDone, Outcome: agent.TurnCancelled})
	tt.Frame()
	source := a.activeThread()
	tab.ensureComposerSig().Set("Another goal")
	tt.Frame()
	click(a.t("team.preview"))
	click("feature/sample")
	click("main")
	click(a.t("flow.planFirst"))
	f2 := a.flow.runs[0]
	frameUntil(t, tt, "mock followup", func() bool { return len(r) > 0 || f2.Error != "" })
	if f2.Error != "" {
		t.Fatal(f2.Error)
	}
	second := <-r
	if f2.Base != "main" || source.Team.Base != f2.Base || !tt.HasText("sample · main") || strings.Contains(second.req.Prompt, "Sample goal") {
		t.Error("stale branch or cross-branch context")
	}
	second.emit(agent.Event{Kind: agent.EventDone, Outcome: agent.TurnCancelled})
	tt.Frame()

	// A concurrent commit to main must not silently replace the accepted starting point.
	runSyntheticGit(t, root, "commit", "--allow-empty", "-m", "parallel change")
	next := a.newFlow(repo, "Continue accepted work", f.Roles)
	next.Base = "main"
	next.ContinueSHA = git.HeadSHA(t.Context(), wt)
	a.startFlow(next, "plan")
	frameUntil(t, tt, "diverged history", func() bool { return len(r) > 0 || next.Error != "" })
	if next.Error != a.t("team.diverged") || len(r) != 0 {
		t.Fatalf("unsafe continuation: %q", next.Error)
	}
}

func TestTeamPlanAssignments(t *testing.T) {
	a, _ := newHeadlessApp(false, "zh-Hans")
	defer a.Close()
	a.EnabledAgents[ProviderClaude] = true
	a.EnabledAgents[ProviderCodex] = true
	role := config.AgentRole{ID: "role-31", Name: "测试工程师", Provider: "codex", Prompt: "Sample instructions"}
	a.flow.roles = []config.AgentRole{role}
	f := &config.Flow{Source: "sample", Roles: [4]config.AgentRole{{Provider: "claude"}, {Provider: "claude"}, {Provider: "claude"}, {Provider: "claude"}}}
	_, err := a.parseTasks(f, `{"tasks":[{"id":"sample","role":"role-31","title":"sample checks"}]}`)
	if strings.Contains(a.taskContract(f), role.Name) || err == nil {
		t.Error("plan accepted a role outside the confirmed team")
	}
	f.Workers = []config.TeamWorker{{ID: role.ID, Role: role}}
	f.State = "confirm"
	a.preparePlan(f)
	row := &a.flow.plan[0]
	if row.role.ID != role.ID {
		t.Error("new task used removed worker")
	}
	row.role = f.Roles[1]
	row.title.Set("example")
	if a.savePlan(f) {
		t.Error("saved removed worker")
	}
}

func TestTeamMentionDuties(t *testing.T) {
	a, _ := newHeadlessApp(false, "zh-Hans")
	defer a.Close()
	a.EnabledAgents[ProviderClaude] = true
	a.EnabledAgents[ProviderCodex] = true
	for _, tc := range []struct {
		goal             string
		slot             int
		worker, reviewer string
	}{
		{"@Codex 负责前端，@Claude 审查前端实现", 1, "codex", "claude"},
		{"@Claude backend, @Codex review the backend", 2, "claude", "codex"},
	} {
		d := teamDraft{goal: tc.goal}
		a.assignMentions(&d)
		if d.roles[tc.slot].Provider != tc.worker || d.roles[3].Provider != tc.reviewer {
			t.Errorf("incorrect assignment for %s", tc.goal)
		}
	}
	a.flow.roles = []config.AgentRole{{ID: "role-31", Name: "测试工程师", Provider: "codex"}}
	for _, goal := range []string{"@测试工程师 负责测试", "@测试工程师负责测试", "@测试工程师 test the frontend"} {
		d := teamDraft{goal: goal}
		a.assignMentions(&d)
		f := &config.Flow{Tester: d.tester, Roles: d.roles}
		if d.roles[1].ID != "" || stepRole(f, flowTest).ID != "role-31" || !slices.Contains(flowParticipants(f), a.flow.roles[0]) {
			t.Errorf("tester not assigned for %s", goal)
		}
	}
	d := teamDraft{goal: "@Claude frontend", workers: []config.TeamWorker{{ID: "back", Role: a.flow.roles[0]}}}
	a.assignMentions(&d)
	if !d.missingDuty {
		t.Error("silently dropped a duty missing from this team")
	}
}

func TestTeamContinuationBoundaries(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	f := &config.Flow{Source: "team", RepoID: "repo", Base: "main", Goal: "example", Reviewed: "pending", State: "accept"}
	f.Steps[flowReview].Done = true
	a.flow.runs = []*config.Flow{f}
	d := teamDraft{source: "team", repo: "repo", base: "main"}
	a.prepareContinuation(&d)
	if !strings.Contains(d.previous, f.Goal) || d.continueSHA != "" {
		t.Fatal("used unaccepted changes")
	}
	f.State = "merge"
	a.prepareContinuation(&d)
	if d.continueSHA != f.Reviewed {
		t.Fatal("lost accepted commit")
	}
	d.repo = "another"
	a.prepareContinuation(&d)
	if d.previous != "" || d.continueSHA != "" {
		t.Fatal("leaked previous project context")
	}
}
