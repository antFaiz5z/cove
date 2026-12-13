package coveui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cove/internal/agent"
	"cove/internal/config"
)

func TestFlowPlanEdits(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a, tt := newHeadlessApp(dark, "en")
		t.Cleanup(a.Close)
		role := config.AgentRole{Provider: "codex"}
		f := a.newFlow(a.Repos[0], "Sample plan", [4]config.AgentRole{role, role, role, role})
		f.State = "confirm"
		f.Tasks = []config.FlowTask{{ID: "alpha", Title: "Define interface", Role: role}, {ID: "beta", Title: "Add tests", Role: role, DependsOn: []string{"alpha"}}}
		a.showFlow(f)
		tt.Frame()
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
		}
		click("Edit plan")
		click("Add task")
		if len(a.flow.plan) != 3 {
			t.Fatal("missing draft task")
		}
		a.flow.plan[2].title.Set("Update guide")
		a.flow.plan[0].deps = []string{"beta"}
		click("Save plan")
		if len(f.Tasks) != 2 || len(f.Tasks[0].DependsOn) != 0 || a.flow.page != "editPlan" {
			t.Fatal("cycle escaped editor")
		}
		a.flow.plan[0].deps = nil
		a.flow.moveTask(2, -1)
		tt.Frame()
		if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
			name := "light"
			if dark {
				name = "dark"
			}
			savePNG(t, filepath.Join(dir, "flow-edit-"+name+".png"), tt.Image())
		}
		click("Save plan")
		if len(f.Tasks) != 3 || f.Tasks[1].Title != "Update guide" || f.Tasks[2].DependsOn[0] != "alpha" || f.State != "confirm" {
			t.Fatal(f.Tasks)
		}
		click("Edit plan")
		a.flow.removeTask(0)
		if len(a.flow.plan[1].deps) != 0 {
			t.Fatal("dangling dependency")
		}
		click("Cancel")
		if len(f.Tasks) != 3 || len(f.Tasks[2].DependsOn) != 1 {
			t.Fatal("cancel mutated saved plan")
		}
	}
}

func TestFlowQueueAndFailover(t *testing.T) {
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	runSyntheticGit(t, root, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "--allow-empty", "-m", "seed")
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.WorktreeRoot = t.TempDir()
	repo := Repo{ID: "repo-500", Name: "fixture", Path: root, BaseBranch: "main"}
	a.Repos = []Repo{repo}
	runner := make(flowRunner, 10)
	a.Runner = runner
	role := config.AgentRole{Provider: "codex", Prompt: "fixture role", Model: "sample"}
	f := a.newFlow(repo, "fixture goal", [4]config.AgentRole{role, role, role, role})
	f.Parallel = 1
	f.Fallback = "claude"
	for _, id := range []string{"one", "two", "three"} {
		f.Tasks = append(f.Tasks, config.FlowTask{ID: id, Title: "job " + id, Role: role})
	}
	next := func() flowTurn {
		t.Helper()
		frameUntil(t, tt, "queued run "+f.State, func() bool { return len(runner) > 0 || f.State == "failed" || f.State == "quota" })
		if len(runner) == 0 {
			t.Fatal(f.State, f.Error)
		}
		return <-runner
	}
	finish := func(turn flowTurn) {
		turn.emit(agent.Event{Kind: agent.EventText, Text: "sample output\nCOVE_TASK_DONE"})
		turn.emit(agent.Event{Kind: agent.EventDone})
		tt.Frame()
	}
	fail := func(turn flowTurn) {
		turn.emit(agent.Event{Kind: agent.EventText, Text: "partial progress"})
		turn.emit(agent.Event{Kind: agent.EventError, Err: "fixture HTTP 429", Outcome: agent.TurnFailed})
		turn.emit(agent.Event{Kind: agent.EventError, Err: "exit status 1", Outcome: agent.TurnFailed})
		turn.emit(agent.Event{Kind: agent.EventDone, Outcome: agent.TurnFailed})
		tt.Frame()
	}
	a.showFlow(f)
	a.startFlow(f, "build")
	first := next()
	if !strings.Contains(first.req.Prompt, "one · job one") || f.Tasks[1].Step.Running {
		t.Fatal("parallel limit ignored")
	}
	fail(first)
	backup := next()
	if backup.req.Provider != "claude" || backup.req.ThreadID == first.req.ThreadID || backup.req.WorktreePath != first.req.WorktreePath || !strings.Contains(backup.req.Prompt, "partial progress") || !strings.Contains(backup.req.Prompt, "fixture role") {
		t.Fatal("incomplete fallback", backup.req)
	}
	fail(backup)
	second := next()
	if second.req.Provider != "codex" || f.Tasks[0].Step.Hold != "quota" {
		t.Fatal("fallback loop or state loss")
	}
	a.pauseWorker(f, firstTask+1)
	third := next()
	if third.req.WorktreePath == second.req.WorktreePath {
		t.Fatal("pause did not release slot")
	}
	finish(third)
	if f.State != "quota" || f.Tasks[1].Step.Hold != "paused" {
		t.Fatal(f.State, f.Tasks)
	}
	a.resumeWorker(f, firstTask+1)
	resumed := next()
	if resumed.req.WorktreePath != second.req.WorktreePath {
		t.Fatal("new worktree for resume")
	}
	finish(resumed)
	a.resumeWorker(f, firstTask)
	finish(next())
	if f.State != "integrate" {
		t.Fatal("missing gate", f.State)
	}
	a.resumeWorker(f, firstTask+2)
	again := next()
	if again.req.WorktreePath != third.req.WorktreePath || !f.Tasks[0].Step.Done {
		t.Fatal("wrong rerun")
	}
	finish(again)
	if f.State != "integrate" {
		t.Fatal(f.State)
	}
}

func TestFlowRecoveryAndSkip(t *testing.T) {
	a, tt := newHeadlessApp(true, "en")
	defer a.Close()
	f := config.Flow{ID: "flow-104", Phase: "build", State: "build", Tasks: []config.FlowTask{
		{ID: "a", Step: config.FlowStep{Done: true}}, {ID: "b", DependsOn: []string{"a"}}, {ID: "c", Step: config.FlowStep{Running: true, ThreadID: "th-888"}},
	}}
	a.restoreFlows(config.Preferences{Flows: []config.Flow{f}})
	x := a.flow.runs[0]
	if !x.Tasks[0].Step.Done || x.Tasks[2].Step.Hold != "paused" || x.State != "paused" {
		t.Fatal(x.Tasks)
	}
	a.skipWorker(x, firstTask)
	if x.Tasks[0].Step.Skipped {
		t.Fatal("skipped required dependency")
	}
	a.skipWorker(x, firstTask+2)
	if x.State != "integrate" || !x.Tasks[2].Step.Skipped {
		t.Fatal("optional skip failed", x.State)
	}
	tt.Frame()
	f.Tasks[2].Step = config.FlowStep{Done: true}
	a.restoreFlows(config.Preferences{Flows: []config.Flow{f}})
	if a.flow.runs[0].State != "integrate" {
		t.Fatal("lost completed batch after restart")
	}
}

func TestFlowAssignmentScope(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	f := a.newFlow(a.Repos[0], "shared constraints", [4]config.AgentRole{})
	f.Tasks = []config.FlowTask{{ID: "alpha", Title: "write alpha"}, {ID: "beta", Title: "write beta"}}
	prompt := a.flowPrompt(f, firstTask)
	if strings.Contains(prompt, "write beta") || !strings.HasSuffix(prompt, "alpha · write alpha") || !strings.Contains(prompt, "shared constraints") {
		t.Fatal(prompt)
	}
	tt.Frame()
}

func TestFlowPauseDoesNotStopManualSession(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	f := a.newFlow(a.Repos[0], "sample", [4]config.AgentRole{})
	stopped := false
	th := &Thread{ID: "th-888", RunHandle: agent.NewRunHandle(func() { stopped = true }, make(chan struct{}))}
	a.Threads = append(a.Threads, th)
	f.Phase = "build"
	f.State = "build"
	f.Steps[flowFront].ThreadID = th.ID
	f.Steps[flowBack].Running = true
	a.pauseWorker(f, flowFront)
	if stopped {
		t.Fatal("stopped an unrelated turn in a queued task")
	}
	th.RunHandle = nil
	tt.Frame()
}

func TestFlowResumeSavedCheckout(t *testing.T) {
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	runSyntheticGit(t, root, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "--allow-empty", "-m", "seed")
	a, tt := newHeadlessApp(false, "en")
	a.WorktreeRoot = t.TempDir()
	a.PrefsPath = filepath.Join(t.TempDir(), "prefs.json")
	repo := Repo{ID: "repo-501", Name: "fixture", Path: root, BaseBranch: "main"}
	a.Repos = []Repo{repo}
	runner := make(flowRunner, 4)
	a.Runner = runner
	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(repo, "sample", [4]config.AgentRole{role, role, role, role})
	f.Parallel = 1
	f.Fallback = "claude"
	a.startFlow(f, "build")
	frameUntil(t, tt, "first task", func() bool { return len(runner) > 0 })
	turn := <-runner
	turn.emit(agent.Event{Kind: agent.EventText, Text: "completed first\nCOVE_TASK_DONE"})
	turn.emit(agent.Event{Kind: agent.EventDone})
	frameUntil(t, tt, "second task", func() bool { return len(runner) > 0 })
	pending := <-runner
	file := filepath.Join(pending.req.WorktreePath, "partial.txt")
	if err := os.WriteFile(file, []byte("saved"), 0600); err != nil {
		t.Fatal(err)
	}
	pending.emit(agent.Event{Kind: agent.EventText, Text: "unfinished details"})
	tt.Frame()
	a.savePreferences()
	a.drainPersistence()
	prefs, err := config.Load(a.PrefsPath)
	if err != nil {
		t.Fatal(err)
	}
	pending.emit(agent.Event{Kind: agent.EventDone, Outcome: agent.TurnInterrupted})
	tt.Frame()
	a.Close()
	b, view := newHeadlessApp(true, "zh-Hans")
	defer b.Close()
	b.ApplyPreferences(filepath.Join(t.TempDir(), "prefs.json"), prefs)
	b.Runner = runner
	saved := b.flow.runs[0]
	if saved.State != "paused" || !saved.Steps[flowFront].Done || saved.Parallel != 1 || saved.Fallback != "claude" {
		t.Fatal(saved)
	}
	b.showFlow(saved)
	view.Frame()
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "flow-recover.png"), view.Image())
	}
	b.startFlow(saved, "build")
	frameUntil(t, view, "restart", func() bool { return len(runner) > 0 || saved.State == "failed" })
	if saved.State == "failed" {
		t.Fatal(saved.Error)
	}
	resumed := <-runner
	if resumed.req.WorktreePath != pending.req.WorktreePath || resumed.req.ThreadID != pending.req.ThreadID || !strings.Contains(resumed.req.Prompt, "unfinished details") {
		t.Fatal("lost interrupted task", resumed.req.Prompt)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "saved" {
		t.Fatal("lost uncommitted change")
	}
	resumed.emit(agent.Event{Kind: agent.EventText, Text: "Recovered\nCOVE_TASK_DONE"})
	resumed.emit(agent.Event{Kind: agent.EventDone})
	view.Frame()
	if saved.State != "integrate" || len(runner) != 0 {
		t.Fatal(saved.State)
	}
}

func TestFlowManualPlanAndReassign(t *testing.T) {
	a, tt := newHeadlessApp(false, "zh-Hans")
	defer a.Close()
	a.Repos = []Repo{{ID: "repo-421", Name: "示例项目", BaseBranch: "main"}}
	a.flow.roles = []config.AgentRole{{ID: "role-105", Name: "校对", Provider: "codex", Prompt: "check wording"}}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("编排中心")
	click("新建编排")
	a.flow.prompt.Set("完善示例项目的使用说明")
	click("关闭")
	click("Codex CLI")
	click("2")
	click("1")
	click("手动拆解")
	if a.flow.page != "editPlan" || len(a.flow.plan) != 1 {
		t.Fatal(a.flow.page)
	}
	a.flow.plan[0].title.Set("整理安装步骤")
	click("添加任务")
	a.flow.plan[1].title.Set("检查示例命令")
	tt.Frame()
	click("前置任务")
	click("＋ task2 · 检查示例命令")
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "flow-manual.png"), tt.Image())
	}
	click("保存计划")
	f := a.flow.selected
	if f.Fallback != "codex" || f.Parallel != 1 || len(f.Tasks) != 2 || len(f.Tasks[0].DependsOn) != 1 {
		t.Fatal(f)
	}
	f.State = "build"
	f.Phase = "build"
	f.Tasks[0].DependsOn = nil
	f.Tasks[1].Step.Running = true
	f.Tasks[1].Step.ThreadID = a.Threads[1].ID
	f.Tasks[0].Step.Hold = "paused"
	f.Tasks[0].Step.Backup = "codex"
	f.Steps[0].Backup = "codex"
	f.Roles[0] = a.flow.roles[0]
	a.flowChanged()
	tt.Frame()
	click("重新分配")
	click("校对 · Codex CLI")
	if f.Tasks[0].Role.ID != "role-105" || f.Tasks[0].Step.Backup != "" || f.Steps[0].Backup != "codex" || !f.Tasks[1].Step.Running {
		t.Fatal("changed unrelated assignment")
	}
}

func TestFlowBusyTransition(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	f := a.newFlow(a.Repos[0], "Example workflow", [4]config.AgentRole{})
	f.Phase, f.State = "test", "test"
	worker := &Thread{ID: "fixture-worker", Status: StatusRunning, RunHandle: agent.NewRunHandle(func() {}, make(chan struct{}))}
	test := &Thread{ID: "fixture-test", Status: StatusReady}
	a.Threads = append(a.Threads, worker, test)
	defer func() { worker.RunHandle = nil }()
	f.Steps[flowFront] = config.FlowStep{ThreadID: worker.ID, Done: true}
	f.Steps[flowTest] = config.FlowStep{ThreadID: test.ID, Running: true}
	a.showFlow(f)
	tt.Frame()
	a.flowTurnEnded(test, &Message{Text: "COVE_PASS"})
	worker.RunHandle = nil
	worker.Status = StatusReady
	a.flowTurnEnded(worker, &Message{Text: "Sample follow-up"})
	a.Sync()
	tt.Frame()
	if f.State != "paused" || f.Phase != "review" || !f.Steps[flowTest].Done || !tt.HasText(a.t("flow.retry")) {
		t.Fatalf("lost transition %s/%s", f.State, f.Phase)
	}
	f.State, f.Phase = "test", "test"
	a.restoreFlows(config.Preferences{Flows: a.savedFlows()})
	if restored := a.flow.runs[0]; restored.State != "paused" || restored.Phase != "review" {
		t.Fatal("stalled state after restore")
	}
}

func TestFlowSkippedRepair(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	f := a.newFlow(a.Repos[0], "Sample workflow", [4]config.AgentRole{})
	f.Tasks = []config.FlowTask{{ID: "one", Title: "Completed", Step: config.FlowStep{Done: true}, Integrated: true}, {ID: "two", Title: "Skipped", Step: config.FlowStep{Skipped: true}, Integrated: true}}
	f.State, f.Phase = "review", "review"
	a.finishQuality(f, flowReview, &Message{Text: "COVE_REVISE two"})
	if f.State != "revise" || f.RepairOwner != "" || f.Repairs != 0 {
		t.Fatalf("repair of skipped task: %s %q %d", f.State, f.RepairOwner, f.Repairs)
	}
	a.showFlow(f)
	tt.Frame()
	before := strings.Count(strings.Join(tt.Texts(), "\n"), "two · Skipped")
	if err := tt.Click(a.t("flow.owner")); err != nil {
		t.Fatal(err)
	}
	if strings.Count(strings.Join(tt.Texts(), "\n"), "two · Skipped") != before {
		t.Fatal("skipped option selectable")
	}
	f.RepairOwner = "two"
	a.startFlow(f, "fix")
	if f.State != "revise" {
		t.Fatal("started skipped repair")
	}
}

func TestFlowRestoreCancelled(t *testing.T) {
	for _, state := range []string{"accept", "confirm", "build", "checkpoint", "merge", "review", "pending", "draft", "integrate", "verify"} {
		t.Run(state, func(t *testing.T) {
			a, tt := newHeadlessApp(false, "en")
			defer a.Close()
			f := a.newFlow(a.Repos[0], "Sample workflow", [4]config.AgentRole{})
			f.Tasks = []config.FlowTask{{ID: "a", Title: "Example", Step: config.FlowStep{Done: true, ThreadID: "example-worker"}, Integrated: true}, {ID: "b", Title: "Next", DependsOn: []string{"a"}}}
			f.State, f.Phase = state, state
			f.Steps[0].ThreadID = "fixture-lead"
			f.BaseSHA = "fixture"
			if state == "build" {
				f.Tasks[1].Step.Running = true
			}
			if state == "review" {
				f.Steps[flowReview].Running = true
			}
			a.pauseFlow(f, "cancelled")
			a.restoreFlows(config.Preferences{Flows: a.savedFlows()})
			f = a.flow.runs[0]
			a.showFlow(f)
			tt.Frame()
			if err := tt.Click(a.t("flow.restore")); err != nil {
				t.Fatal(err)
			}
			want := state
			if state == "build" || state == "review" {
				want = "paused"
			}
			if f.State != want || len(f.Tasks) != 2 || !f.Tasks[0].Integrated || f.Steps[0].ThreadID != "fixture-lead" || f.BaseSHA != "fixture" || flowRunning(f) {
				t.Fatalf("restore state=%s tasks=%d", f.State, len(f.Tasks))
			}
		})
	}
}

func TestFlowReusePlan(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.Repos = []Repo{{ID: "fixture", Name: "mock-repo", BaseBranch: "main"}}
	r := config.AgentRole{Provider: "codex"}
	f := a.newFlow(a.Repos[0], "Example workflow", [4]config.AgentRole{r, r, r, r})
	f.State, f.PRNumber, f.Reviewed = "done", 12, "example"
	f.Tasks = []config.FlowTask{{ID: "one", Title: "Task 1", Role: r, Step: config.FlowStep{Done: true, ThreadID: "sample"}, Integrated: true}, {ID: "two", Title: "Task 2", Role: config.AgentRole{Provider: "claude", ID: "role-101", Name: "Example reviewer"}, DependsOn: []string{"one"}}}
	a.showFlow(f)
	tt.Frame()
	for _, k := range []string{"reuse", "manual"} {
		if err := tt.Click(a.t("flow." + k)); err != nil {
			t.Fatal(err)
		}
	}
	d := a.flow.selected
	if len(a.flow.plan) != 2 || a.flow.plan[1].role.ID != "role-101" || len(a.flow.plan[1].deps) != 1 || a.flow.plan[1].deps[0] != "one" {
		t.Fatal("lost reused plan")
	}
	if d == f || d.Tasks[0].Step.ThreadID != "" || d.Tasks[0].Integrated || d.PRNumber != 0 || d.Reviewed != "" {
		t.Fatal("reused execution data")
	}
	a.flow.plan[0].title.Set("Changed")
	a.savePlan(d)
	if f.Tasks[0].Title != "Task 1" || d.Tasks[0].Title != "Changed" {
		t.Fatal("aliased template")
	}
}

func TestFlowConsole(t *testing.T) {
	for _, dark := range []bool{false, true} {
		locale := "en"
		if dark {
			locale = "zh-Hans"
		}
		a, tt := newHeadlessApp(dark, locale)
		t.Cleanup(a.Close)
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
		}
		shot := func(name string) {
			if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
				savePNG(t, filepath.Join(dir, "console-"+locale+"-"+name+".png"), tt.Image())
			}
		}
		r := config.AgentRole{Provider: "codex", Name: "Developer"}
		lead := config.AgentRole{Provider: "claude", Name: "Coordinator"}
		f := a.newFlow(a.Repos[0], "Add a filter to the sample dashboard", [4]config.AgentRole{lead, r, r, lead})
		f.State, f.Phase = "build", "build"
		f.Tasks = []config.FlowTask{{ID: "api", Title: "Define API", Role: r, Step: config.FlowStep{Done: true}, Integrated: true}, {ID: "ui", Title: "Add controls", DependsOn: []string{"api"}, Role: r, Step: config.FlowStep{Running: true, ThreadID: "mock-ui"}}, {ID: "qa", Title: "Add tests", DependsOn: []string{"api"}, Role: lead}, {ID: "docs", Title: "Update guide", Role: r, DependsOn: []string{"ui", "qa"}}}
		th := &Thread{ID: "mock-ui", Provider: ProviderCodex, Title: "Sample UI", Status: StatusRunning, Messages: []*Message{{ID: "result", Text: "Building the sample controls", Usage: &MessageUsage{TotalTokens: 240}}}, RunHandle: agent.NewRunHandle(func() {}, make(chan struct{}))}
		defer func() { th.RunHandle = nil }()
		a.Threads = append(a.Threads, th)
		a.showFlow(f)
		tt.Frame()
		if !tt.HasText(a.t("flow.graph")) || !tt.HasText("← ui, qa") {
			t.Fatal("missing dependency view")
		}
		tt.Frame()
		click("ui · Add controls")
		if !tt.HasText("Building the sample controls") || !tt.HasText(a.formatUsageSummary(&MessageUsage{TotalTokens: 240})) {
			t.Fatal("task context missing")
		}
		shot("graph")
		click(a.t("flow.message"))
		tt.Type("Use sample colors")
		click(a.t("chat.send"))
		if len(th.Queue) != 1 || th.Queue[0].Text != "Use sample colors" {
			t.Fatal("message not sent to selected worker")
		}
		click("@")
		click("@ qa · Add tests")
		if !tt.HasText(a.t("flow.beforeStart")) {
			t.Fatal("wrong target")
		}
		click("@")
		click("@ ui · Add controls")
		f.State = "merging"
		a.flowChanged()
		tt.Frame()
		if _, ok := tt.Find(a.t("chat.send")); ok {
			t.Fatal("manual chat available while merging")
		}
		f.State = "build"
		a.flowChanged()
		tt.Frame()
		click(a.t("flow.tasksView"))
		shot("list")
		click(a.t("flow.activity") + " · 1")
		shot("history")
		tt.Resize(880, 580)
		click(a.t("flow.graph"))
		shot("compact")
	}
}

func TestFlowRoleModelMenu(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.ProviderModels = map[Provider][]agent.ModelChoice{ProviderCodex: {{ID: "sample", Label: "Sample model"}}}
	a.editRole(config.AgentRole{Provider: "codex", Name: "Fixture", Prompt: "Check sample"})
	tt.Frame()
	for _, label := range []string{a.t("model.default"), "Sample model", a.t("flow.saveRole")} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if len(a.flow.roles) != 1 || a.flow.roles[0].Model != "sample" {
		t.Fatal("model id was not saved")
	}
}

func TestFlowTemplateAndPausedPlan(t *testing.T) {
	a, tt := newHeadlessApp(true, "zh-Hans")
	defer a.Close()
	a.Repos = []Repo{{ID: "repo-501", Name: "Example", BaseBranch: "main"}}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("编排中心")
	click("编排模板")
	click("先后端，再前端")
	a.flow.prompt.Set("Implement sample")
	tt.Frame()
	if !tt.HasText("ui") {
		t.Fatal("missing task assignment")
	}
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "flow-template.png"), tt.Image())
	}
	click(a.t("flow.launch"))
	f := a.flow.selected
	if f == nil || f.State != "confirm" || len(f.Tasks) != 2 || len(f.Tasks[1].DependsOn) != 1 || f.Tasks[1].DependsOn[0] != "api" {
		t.Fatal("missing template")
	}
	f.State, f.Phase = "paused", "build"
	f.Tasks[0].Step = config.FlowStep{Done: true, ThreadID: "fixture-api"}
	f.Tasks[0].Integrated = true
	f.Tasks[1].Step = config.FlowStep{ThreadID: "fixture-ui", Hold: "paused"}
	a.flowChanged()
	tt.Frame()
	click(a.t("flow.editPlan"))
	click(a.t("flow.addTask"))
	a.flow.plan[2].title.Set("Documentation")
	tt.Frame()
	click(a.t("flow.dependencies"))
	click("＋ ui · " + f.Tasks[1].Title)
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "flow-paused.png"), tt.Image())
	}
	click(a.t("flow.savePlan"))
	if f.State != "paused" || len(f.Tasks) != 3 || !f.Tasks[0].Integrated || f.Tasks[0].Step.ThreadID != "fixture-api" || f.Tasks[1].Step.Hold != "paused" || len(f.Tasks[2].DependsOn) != 1 || f.Tasks[2].DependsOn[0] != "ui" {
		t.Fatal(f)
	}
	a.editPlan(f)
	a.flow.plan[2].deps = []string{f.Tasks[2].ID}
	a.savePlan(f)
	if a.flow.page != "editPlan" || f.Tasks[2].DependsOn[0] != "ui" {
		t.Fatal("accepted circular edit")
	}
}

func TestFlowHistoryIsolation(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	a.restoreFlows(config.Preferences{Flows: []config.Flow{{ID: "flow-710", State: "done"}}})
	old := a.flow.runs[0]
	f := a.newFlow(a.Repos[0], "Sample", [4]config.AgentRole{})
	th := &Thread{ID: "test-12", Provider: ProviderCodex}
	a.Threads = append(a.Threads, th)
	f.Phase, f.State = "test", "test"
	f.Steps[flowTest] = config.FlowStep{ThreadID: th.ID, Running: true}
	a.flowTurnEnded(th, &Message{Text: "incomplete test"})
	if f.State != "failed" || len(old.History) != 0 {
		t.Fatal("history changed for unrelated run", old.History)
	}
	for _, ev := range f.History {
		if ev.State == "done" {
			t.Fatal("invalid verdict recorded as success")
		}
	}
}

func TestFlowGlobalSlots(t *testing.T) {
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	runSyntheticGit(t, root, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "--allow-empty", "-m", "seed")
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.WorktreeRoot = t.TempDir()
	a.PrefsPath = filepath.Join(t.TempDir(), "preferences.json")
	repo := Repo{ID: "repo-101", Name: "fixture", Path: root, BaseBranch: "main"}
	a.Repos = []Repo{repo}
	runner := make(flowRunner, 6)
	a.Runner = runner
	role := config.AgentRole{Provider: "codex"}
	makeRun := func(goal string) *config.Flow {
		f := a.newFlow(repo, goal, [4]config.AgentRole{role, role, role, role})
		f.Tasks = []config.FlowTask{{ID: "api", Title: "Sample", Role: role}}
		a.startFlow(f, "build")
		return f
	}
	for _, label := range []string{"Orchestration", "All runs · Unlimited", "1"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	first := makeRun("First")
	frameUntil(t, tt, "first turn", func() bool { return len(runner) > 0 })
	turn := <-runner
	next := makeRun("Next")
	frameUntil(t, tt, "second prepared", func() bool { return next.State != "queued" })
	if next.State != "build" || flowRunning(next) || !flowRunning(first) {
		t.Fatal("exceeded shared slot limit")
	}
	turn.emit(agent.Event{Kind: agent.EventText, Text: "Completed\nCOVE_TASK_DONE"})
	turn.emit(agent.Event{Kind: agent.EventDone})
	frameUntil(t, tt, "second turn", func() bool { return len(runner) > 0 })
	second := <-runner
	if first.State != "integrate" || second.req.ThreadID != next.Tasks[0].Step.ThreadID {
		t.Fatal("wrong handoff")
	}
	second.emit(agent.Event{Kind: agent.EventText, Text: "Completed\nCOVE_TASK_DONE"})
	second.emit(agent.Event{Kind: agent.EventDone})
	tt.Frame()
	a.savePreferences()
	a.drainPersistence()
	prefs, err := config.Load(a.PrefsPath)
	if err != nil {
		t.Fatal(err)
	}
	a.restoreFlows(prefs)
	a.goFlow("center")
	tt.Frame()
	if !tt.HasText("All runs · 1") {
		t.Fatal("lost global limit")
	}
}

func TestFlowBudget(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	f := a.newFlow(a.Repos[0], "Synthetic", [4]config.AgentRole{})
	a.showFlow(f)
	tt.Frame()
	for _, label := range []string{"Unlimited", "10k"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	f.State, f.Phase = "test", "test"
	th := &Thread{ID: "sample-test", Provider: ProviderCodex, Messages: []*Message{{ID: "test-output", Usage: &MessageUsage{TotalTokens: 9000}}}}
	a.Threads = append(a.Threads, th, &Thread{ID: "sample-old", Messages: []*Message{{ID: "first-attempt", Usage: &MessageUsage{TotalTokens: 1000}}}})
	f.Steps[flowTest] = config.FlowStep{ThreadID: th.ID, Running: true}
	f.Steps[flowFix] = config.FlowStep{ThreadID: "sample-old", Previous: "sample-old"}
	f.RepairOwner = "front"
	a.requestRepair(f, "")
	a.flowTurnEnded(th, &Message{Text: "COVE_PASS"})
	tt.Frame()
	if f.State != "paused" || f.Phase != "review" || flowUsage(a, f).TotalTokens != 10000 || !tt.HasText("10k") {
		t.Fatal("lost usage or review gate", f.State, f.Phase, flowUsage(a, f))
	}
}

func TestFlowAutonomy(t *testing.T) {
	for _, scenario := range []string{"strict", "advance", "budget", "conflict", "check", "dirty"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			runSyntheticGit(t, root, "init", "-b", "main")
			runSyntheticGit(t, root, "config", "user.name", "Example")
			runSyntheticGit(t, root, "config", "user.email", "dev@example.test")
			runSyntheticGit(t, root, "commit", "--allow-empty", "-m", "seed")
			base := runSyntheticGit(t, root, "rev-parse", "HEAD")
			a, tt := newHeadlessApp(false, "en")
			defer a.Close()
			a.WorktreeRoot = t.TempDir()
			a.Repos = []Repo{{ID: "repo-sample", Name: "sample", Path: root, BaseBranch: "main"}}
			runner := make(flowRunner, 6)
			a.Runner = runner
			role := config.AgentRole{Provider: "codex"}
			f := a.newFlow(a.Repos[0], "Sample", [4]config.AgentRole{role, role, role, role})
			f.Autonomy = "auto_integrate"
			f.Tasks = []config.FlowTask{{ID: "one", Title: "First", Role: role}}
			switch scenario {
			case "strict":
				f.Autonomy = "strict"
			case "advance":
				f.Tasks = append(f.Tasks, config.FlowTask{ID: "two", Title: "Second", Role: role, DependsOn: []string{"one"}})
			case "conflict":
				f.Tasks = append(f.Tasks, config.FlowTask{ID: "two", Title: "Second", Role: role})
			case "budget":
				f.TokenBudget = 10
			case "check":
				f.CheckCommand = "git ls-files --error-unmatch absent"
			}
			next := func() flowTurn {
				t.Helper()
				frameUntil(t, tt, "dispatch", func() bool { return len(runner) > 0 || flowNeedsAction(f.State) })
				if len(runner) == 0 {
					t.Fatal(f.State, f.Error)
				}
				return <-runner
			}
			finish := func(turn flowTurn, text string) {
				turn.emit(agent.Event{Kind: agent.EventText, Text: text})
				turn.emit(agent.Event{Kind: agent.EventDone})
				tt.Frame()
			}
			write := func(dir, value string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, "sample"), []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			a.startFlow(f, "build")
			first := next()
			lead := a.flowCheckout(f, flowPlan).Path
			write(first.req.WorktreePath, "one")
			if scenario == "dirty" {
				write(lead, "local")
			}
			if scenario == "budget" {
				first.emit(agent.Event{Kind: agent.EventUsage, Usage: &agent.UsageStats{TotalTokens: 10}})
			}
			finish(first, "result\nCOVE_TASK_DONE")
			switch scenario {
			case "advance":
				second := next()
				if !f.Tasks[0].Integrated || runSyntheticGit(t, second.req.WorktreePath, "show", "HEAD:sample") != "one" {
					t.Fatal("missing upstream commit")
				}
				finish(second, "result\nCOVE_TASK_DONE")
				finish(next(), "tests\nCOVE_PASS")
				finish(next(), "review\nCOVE_PASS")
			case "conflict":
				second := next()
				write(second.req.WorktreePath, "two")
				finish(second, "result\nCOVE_TASK_DONE")
			}
			frameUntil(t, tt, "gate", func() bool { return flowNeedsAction(f.State) || len(runner) > 0 })
			want := map[string]string{"strict": "integrate", "advance": "accept", "conflict": "conflict", "budget": "paused", "check": "revise", "dirty": "failed"}[scenario]
			if f.State != want || len(runner) > 0 || !a.hasInboxItems() || runSyntheticGit(t, root, "rev-parse", "HEAD") != base {
				t.Fatalf("want %s with inbox attention and unchanged main, got %s: %s", want, f.State, f.Error)
			}
			if scenario == "strict" || scenario == "budget" || scenario == "dirty" {
				if runSyntheticGit(t, first.req.WorktreePath, "rev-parse", "HEAD") != base || f.Tasks[0].Integrated {
					t.Fatal("committed past gate")
				}
			}
		})
	}
}

func TestFlowAutonomyRepairGate(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	f := a.newFlow(a.Repos[0], "Sample", [4]config.AgentRole{})
	f.Autonomy = "auto_integrate"
	f.State, f.Phase, f.Reviewed = "test", "test", "sample-head"
	a.finishQuality(f, flowTest, &Message{ID: "finding", Text: "COVE_TEST_FAILED front"})
	if f.State != "revise" || f.Repairs != 0 || f.RepairOwner != "front" {
		t.Fatal("test failure bypassed approval", f.State)
	}
	th := &Thread{ID: "sample-fix"}
	f.State, f.Phase = "fix", "fix"
	f.Steps[flowFix] = config.FlowStep{ThreadID: th.ID, Running: true}
	a.flowTurnEnded(th, &Message{ID: "fix"})
	if f.State != "checkpoint" {
		t.Fatal("repair committed without grant", f.State)
	}

	approved := &Message{ID: "approved", Usage: &MessageUsage{TotalTokens: 10}}
	th.Messages = []*Message{approved}
	a.Threads = append(a.Threads, th)
	f.State, f.TokenBudget = "fix", 10
	f.Steps[flowFix] = config.FlowStep{ThreadID: th.ID, Running: true}
	a.flow.autoFix = map[*config.Flow]repairGrant{f: {head: f.Reviewed, message: approved}}
	a.flowTurnEnded(th, approved)
	if f.State != "paused" || f.Phase != "checkpoint" || len(a.flow.autoFix) != 0 {
		t.Fatal("repair approval survived budget gate", f.State)
	}
}

func TestFlowEditorAndPlanControlsUI(t *testing.T) {
	for _, tc := range []struct {
		name   string
		dark   bool
		locale string
	}{
		{name: "light-en", dark: false, locale: "en"},
		{name: "dark-zh", dark: true, locale: "zh-Hans"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newHeadlessApp(tc.dark, tc.locale)
			defer a.Close()
			a.Repos = []Repo{{ID: "repo-1", Name: "sample", Path: t.TempDir(), BaseBranch: "main"}}
			a.EnabledAgents[ProviderClaude] = true
			a.EnabledAgents[ProviderCodex] = true
			tt.Frame()

			// 1. Flow editor: Autonomy picker + multi-line CheckCommands + clone preservation.
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatalf("click %q: %v", label, err)
				}
				tt.Frame()
			}
			a.editFlow(nil, nil)
			a.flow.prompt.Set("Ship orchestration controls")
			a.flow.check.Set("go vet ./...\ngo test ./internal/ui")
			tt.Frame()
			if !tt.HasText(a.t("flow.autonomy")) {
				t.Fatal("missing flow.autonomy label")
			}
			click(a.t("flow.autonomyStrict"))
			click(a.t("flow.autonomyAuto"))
			if a.flow.draft.Autonomy != config.AutonomyAutoIntegrate {
				t.Fatalf("draft Autonomy = %q, want %q", a.flow.draft.Autonomy, config.AutonomyAutoIntegrate)
			}
			if !tt.HasText(a.t("flow.autonomyHint")) {
				t.Fatal("expected autonomy hint when auto_integrate is selected")
			}
			if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
				savePNG(t, filepath.Join(dir, "flow-editor-"+tc.name+".png"), tt.Image())
			}
			click(a.t("flow.saveDraft"))
			if len(a.flow.runs) != 1 {
				t.Fatalf("expected 1 saved flow, got %d", len(a.flow.runs))
			}
			saved := a.flow.runs[0]
			if saved.Autonomy != config.AutonomyAutoIntegrate {
				t.Fatalf("saved Autonomy = %q, want %q", saved.Autonomy, config.AutonomyAutoIntegrate)
			}
			if saved.CheckCommand != "go vet ./..." || len(saved.CheckCommands) != 2 || saved.CheckCommands[1] != "go test ./internal/ui" {
				t.Fatalf("saved checks = (%q, %v)", saved.CheckCommand, saved.CheckCommands)
			}

			// Reusing a completed flow preserves Autonomy and multi-line CheckCommands.
			saved.State = "done"
			a.editFlow(saved, nil)
			tt.Frame()
			if a.flow.draft.Autonomy != config.AutonomyAutoIntegrate {
				t.Fatalf("cloned draft Autonomy = %q, want %q", a.flow.draft.Autonomy, config.AutonomyAutoIntegrate)
			}
			if got := a.flow.check.Peek(); got != "go vet ./...\ngo test ./internal/ui" {
				t.Fatalf("rehydrated check text = %q", got)
			}

			// 2. Plan editor: ScopePaths and per-task CheckCommand round-trip.
			saved.State = "confirm"
			saved.Tasks = []config.FlowTask{{ID: "task1", Title: "Initial task", Role: config.AgentRole{Provider: "codex"}}}
			a.showFlow(saved)
			tt.Frame()
			a.editPlan(saved)
			tt.Frame()
			if a.flow.plan[0].scopePaths == nil || a.flow.plan[0].checkCommand == nil {
				t.Fatal("missing plan task scope or check signal")
			}
			a.flow.plan[0].scopePaths.Set("internal/ui/, internal/git/integration.go")
			a.flow.plan[0].checkCommand.Set("go test ./internal/ui")
			tt.Frame()
			if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
				savePNG(t, filepath.Join(dir, "flow-plan-"+tc.name+".png"), tt.Image())
			}
			click(a.t("flow.savePlan"))
			if got := saved.Tasks[0].ScopePaths; len(got) != 2 || got[0] != "internal/ui/" || got[1] != "internal/git/integration.go" {
				t.Fatalf("saved ScopePaths = %v", got)
			}
			if saved.Tasks[0].CheckCommand != "go test ./internal/ui" {
				t.Fatalf("saved task CheckCommand = %q", saved.Tasks[0].CheckCommand)
			}

			// 3. Role editor: Thinking Effort picker saves AgentRole.Effort.
			choices := a.modelsForProvider(ProviderClaude)
			var effortModelID string
			for _, ch := range choices {
				if ch.ID != "" && len(ch.Efforts) > 0 && ch.Efforts[0].ModelID == "" {
					effortModelID = ch.ID
					break
				}
			}
			if effortModelID == "" {
				t.Fatal("expected at least one Claude model choice with effort tiers")
			}
			a.editRole(config.AgentRole{Provider: string(ProviderClaude), Model: effortModelID})
			a.flow.roleForm.name.Set("Architect")
			a.flow.roleForm.prompt.Set("Design clean boundaries.")
			tt.Frame()
			if !tt.HasText(a.t("model.thinkingEffort")) {
				t.Fatal("missing thinking effort label in role editor")
			}
			click(a.t("model.default"))
			click(a.t("model.effort.high"))
			if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
				savePNG(t, filepath.Join(dir, "flow-role-"+tc.name+".png"), tt.Image())
			}
			click(a.t("flow.saveRole"))
			if len(a.flow.roles) == 0 || a.flow.roles[len(a.flow.roles)-1].Effort != "high" {
				t.Fatalf("saved role effort = %+v", a.flow.roles)
			}
		})
	}
}
