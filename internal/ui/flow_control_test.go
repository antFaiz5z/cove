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
		turn.emit(agent.Event{Kind: agent.EventText, Text: "sample output"})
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
	turn.emit(agent.Event{Kind: agent.EventText, Text: "completed first"})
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
