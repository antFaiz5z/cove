package coveui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cove/internal/agent"
	"cove/internal/config"

	"github.com/egoist/mygo/ui"
)

type flowTurn struct {
	req  agent.RunRequest
	emit func(agent.Event)
}
type flowRunner chan flowTurn

func (r flowRunner) Start(ctx context.Context, req agent.RunRequest, emit func(agent.Event)) (*agent.RunHandle, error) {
	done := make(chan struct{})
	r <- flowTurn{req, func(e agent.Event) {
		emit(e)
		if e.Kind == agent.EventDone {
			close(done)
		}
	}}
	return agent.NewRunHandle(func() {}, done), nil
}

func TestFlowSnapshotIsolation(t *testing.T) {
	for _, path := range []string{"savedFlows", "editFlow"} {
		t.Run(path, func(t *testing.T) {
			a, _ := newHeadlessApp(false, "en")
			defer a.Close()
			count := 2
			f := &config.Flow{
				State:         "draft",
				Tasks:         []config.FlowTask{{ID: "build", DependsOn: []string{"prepare"}}},
				Workers:       []config.TeamWorker{{ID: "worker"}},
				Tester:        &config.AgentRole{ID: "tester"},
				PastThreads:   []string{"thread"},
				History:       []config.FlowEvent{{State: "pending"}},
				ReviewedFiles: &count,
			}
			a.flow.runs = []*config.Flow{f}
			var snapshot config.Flow
			if path == "savedFlows" {
				snapshot = a.savedFlows()[0]
			} else {
				a.editFlow(f, nil)
				snapshot = a.flow.draft
			}
			snapshot.Tasks[0].ID = "changed"
			snapshot.Tasks[0].DependsOn[0] = "changed"
			snapshot.Workers[0].ID = "changed"
			snapshot.Tester.ID = "changed"
			snapshot.PastThreads[0] = "changed"
			snapshot.History[0].State = "changed"
			*snapshot.ReviewedFiles = 3
			if f.Tasks[0].ID != "build" || f.Tasks[0].DependsOn[0] != "prepare" {
				t.Errorf("snapshot changed original task: %+v", f.Tasks[0])
			}
			if f.Workers[0].ID != "worker" || f.Tester.ID != "tester" {
				t.Errorf("snapshot changed assignments: %+v, %+v", f.Workers, f.Tester)
			}
			if f.PastThreads[0] != "thread" || f.History[0].State != "pending" || *f.ReviewedFiles != 2 {
				t.Errorf("snapshot changed progress: %v, %v, %d", f.PastThreads, f.History, *f.ReviewedFiles)
			}
		})
	}
}

func TestFlowCoordinatorDispatch(t *testing.T) {
	for _, provider := range []string{"claude", "codex", "antigravity"} {
		t.Run(provider, func(t *testing.T) { checkCoordinatorDispatch(t, provider) })
	}
}

func checkCoordinatorDispatch(t *testing.T, provider string) {
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	runSyntheticGit(t, root, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "--allow-empty", "-m", "seed")
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.WorktreeRoot = t.TempDir()
	a.Repos = []Repo{{ID: "repo-example", Path: root, Name: "sample", BaseBranch: "main"}}
	runner := make(flowRunner, 5)
	a.Runner = runner
	a.EnabledAgents[Provider(provider)] = true
	role := config.AgentRole{Provider: provider, Prompt: "Implement sample"}
	f := a.newFlow(a.Repos[0], "Sample goal", [4]config.AgentRole{role, role, role, role})
	a.startFlow(f, "plan")
	turn := func(analysis bool, reply string) {
		t.Helper()
		frameUntil(t, tt, "coordinator turn", func() bool { return len(runner) > 0 || f.Error != "" })
		if f.Error != "" {
			t.Fatal(f.Error)
		}
		step := <-runner
		if step.req.Coordinator != analysis || analysis && step.req.Mode != agent.NormalizePermissionMode(step.req.Provider, agent.ModePlan) {
			t.Errorf("incorrect coordinator policy in %s", f.Phase)
		}
		if f.Phase == "split" {
			th := a.threadByID(step.req.ThreadID)
			step.emit(agent.Event{Kind: agent.EventText, Text: reply[:10]})
			tt.Frame()
			if th.runningMessage.Text == "" || displayMessageText(th, th.runningMessage) != "" {
				t.Error("streamed partial task JSON into chat")
			}
			reply = reply[10:]
		}
		step.emit(agent.Event{Kind: agent.EventText, Text: reply})
		step.emit(agent.Event{Kind: agent.EventDone})
		tt.Frame()
	}
	turn(true, "Analysis only\nCOVE_TASK_DONE")
	// A restored thread may carry the provider's previous writable preference.
	a.threadByID(f.Steps[flowPlan].ThreadID).Mode = agent.PermissionMode("bypass")
	turn(true, `{"tasks":[{"id":"ui","role":"front","title":"Sample UI"},{"id":"api","role":"back","title":"Sample API"}]}`)
	if f.State != "confirm" || len(f.Tasks) != 2 || len(runner) != 0 {
		t.Fatal("expected both assignments to wait for confirmation", f.State)
	}
	a.showFlow(f)
	tt.Frame()
	if err := tt.Click(a.t("flow.approve")); err != nil {
		t.Fatal(err)
	}
	turn(false, "First result\nCOVE_TASK_DONE")
	turn(false, "Second result\nCOVE_TASK_DONE")
}

func TestFlowExecution(t *testing.T) {
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	runSyntheticGit(t, root, "config", "user.name", "Example")
	runSyntheticGit(t, root, "config", "user.email", "dev@example.test")
	runSyntheticGit(t, root, "commit", "--allow-empty", "-m", "seed")
	a, uiTest := newHeadlessApp(false, "en")
	t.Cleanup(a.Close)
	a.WorktreeRoot = t.TempDir()
	repo := Repo{ID: "repo-200", Name: "sample", Path: root, BaseBranch: "main"}
	a.Repos = []Repo{repo}
	runner := make(flowRunner, 10)
	a.Runner = runner
	a.PrefsPath = filepath.Join(t.TempDir(), "preferences.json")
	role := config.AgentRole{ID: "role-300", Name: "Example", Provider: "codex", Prompt: "Example instructions", Model: "sample-model"}
	a.flow.roles = []config.AgentRole{role}
	f := a.newFlow(repo, "Sample task", [4]config.AgentRole{role, role, role, role})
	f.CheckCommand = "git ls-files --error-unmatch one two"
	a.startFlow(f, "plan")
	next := func() flowTurn {
		frameUntil(t, uiTest, "runner "+f.State, func() bool { return len(runner) > 0 || f.Error != "" })
		if f.Error != "" {
			t.Fatal(f.Error)
		}
		turn := <-runner
		if turn.req.Model != role.Model || !strings.Contains(turn.req.Prompt, role.Prompt) || turn.req.WorktreePath == root {
			t.Fatalf("bad request %+v", turn.req)
		}
		return turn
	}
	finish := func(turn flowTurn, text string) {
		turn.emit(agent.Event{Kind: agent.EventText, Text: text})
		turn.emit(agent.Event{Kind: agent.EventDone})
		uiTest.Frame()
	}
	plan := next()
	finish(plan, "sample constraints\nCOVE_TASK_DONE")
	if f.Phase != "split" {
		t.Fatalf("missing breakdown: %s", f.Phase)
	}
	split := next()
	if split.req.ThreadID != plan.req.ThreadID || !strings.Contains(split.req.Prompt, "sample constraints") {
		t.Fatal("lost analysis")
	}
	finish(split, `{"tasks":[{"id":"one","title":"sample plan","role":"front"},{"id":"two","title":"second","role":"back"},{"id":"three","title":"dependent","role":"front","depends_on":["one","two"]}]}`)
	a.showFlow(f)
	uiTest.Frame()
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "flow-plan.png"), uiTest.Image())
	}
	if !uiTest.HasText("three · dependent") || !uiTest.HasText("← one, two") {
		t.Fatal("missing task plan or dependencies")
	}
	if f.State != "confirm" || len(runner) != 0 {
		t.Fatalf("plan gate: %+v", f)
	}
	a.startFlow(f, "build")
	first, second := next(), next()
	both := first.req.Prompt + "\n" + second.req.Prompt
	if first.req.WorktreePath == second.req.WorktreePath || !strings.Contains(both, "sample plan") || !strings.Contains(both, "two · second") || strings.Contains(first.req.Prompt, "sample plan") == strings.Contains(second.req.Prompt, "sample plan") {
		t.Fatal("isolation or context failed")
	}
	for i, turn := range []flowTurn{first, second} {
		if err := os.WriteFile(filepath.Join(turn.req.WorktreePath, []string{"one", "two"}[i]), []byte("sample"), 0600); err != nil {
			t.Fatal(err)
		}
		finish(turn, "worker output\nCOVE_TASK_DONE")
		if i == 0 && f.State != "build" {
			t.Fatal("advanced before both workers finished")
		}
	}
	if f.State != "integrate" || len(runner) != 0 {
		t.Fatal("missing integration gate", f.State)
	}
	a.showFlow(f)
	uiTest.Frame()
	if err := uiTest.Click("Integrate and continue"); err != nil {
		t.Fatal(err)
	}
	if f.State != "integrate" {
		t.Fatal("first click committed changes")
	}
	if err := uiTest.Click("Confirm · Integrate and continue"); err != nil {
		t.Fatal(err)
	}
	dependent := next()
	if dependent.req.WorktreePath == plan.req.WorktreePath || !strings.Contains(dependent.req.Prompt, "dependent") {
		t.Fatal("dependency wave skipped")
	}
	for _, name := range []string{"one", "two"} {
		if _, err := os.Stat(filepath.Join(dependent.req.WorktreePath, name)); err != nil {
			t.Fatal(err)
		}
	}
	finish(dependent, "worker output\nCOVE_TASK_DONE")
	a.integrateFlow(f)
	test := next()
	if f.CheckedSHA == "" || f.CheckedSHA != f.Reviewed {
		t.Fatal("missing independent check")
	}
	if test.req.WorktreePath != plan.req.WorktreePath {
		t.Fatal("wrong test tree")
	}
	for _, name := range []string{"one", "two"} {
		if _, err := os.Stat(filepath.Join(test.req.WorktreePath, name)); err != nil {
			t.Fatal(err)
		}
	}
	finish(test, "broken test\nCOVE_TEST_FAILED three")
	fix := next()
	if fix.req.WorktreePath != plan.req.WorktreePath || !strings.Contains(fix.req.Prompt, "broken test") {
		t.Fatal("lost repair context")
	}
	finish(fix, "correction\nCOVE_TASK_DONE")
	if f.State != "checkpoint" {
		t.Fatal("missing repair checkpoint", f.State)
	}
	a.integrateFlow(f)
	finish(next(), "tests passed\nCOVE_PASS")
	review := next()
	if !strings.Contains(review.req.Prompt, runSyntheticGit(t, root, "rev-parse", "HEAD")+"..."+f.Reviewed) {
		t.Fatal("review missing exact commit range")
	}
	if !strings.Contains(review.req.Prompt, "tests passed") {
		t.Fatal("missing test results")
	}
	f.Repairs = 2 // Exercise the manual handoff after the automatic repair limit.
	finish(review, "Add a sample check\nCOVE_REVISE three")
	if f.State != "revise" || len(runner) > 0 {
		t.Fatal("review did not wait for dispatch", f.State)
	}
	for _, label := range []string{"Commit this fix and re-review automatically", "Assign to Codex"} {
		if err := uiTest.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	secondFix := next()
	if !strings.Contains(secondFix.req.Prompt, "Add a sample check") {
		t.Fatal("lost finding")
	}
	if err := os.WriteFile(filepath.Join(secondFix.req.WorktreePath, "check"), []byte("example"), 0600); err != nil {
		t.Fatal(err)
	}
	finish(secondFix, "Added check\nCOVE_TASK_DONE")
	finish(next(), "tests passed\nCOVE_PASS")
	review = next()
	if !strings.Contains(runSyntheticGit(t, review.req.WorktreePath, "ls-tree", "--name-only", "HEAD"), "check") {
		t.Fatal("uncommitted review")
	}
	report, head := f.Steps[flowTest].ReportID, f.Reviewed
	review.emit(agent.Event{Kind: agent.EventError, Err: "Sample connection lost", Outcome: agent.TurnFailed})
	review.emit(agent.Event{Kind: agent.EventDone, Outcome: agent.TurnFailed})
	uiTest.Frame()
	if f.State != "failed" || f.Phase != "review" || !uiTest.HasText("Sample connection lost") {
		t.Fatal("lost review failure")
	}
	for _, key := range []string{"flow.requestFix", "rename.cancel"} {
		if err := uiTest.Click(a.t(key)); err != nil {
			t.Fatal(err)
		}
		if len(runner) > 0 || f.State != "failed" || f.Reviewed != head {
			t.Fatal("opening repair options dispatched a task or changed the reviewed revision")
		}
	}
	if err := uiTest.Click(a.t("flow.retry")); err != nil {
		t.Fatal(err)
	}
	retried := next()
	if retried.req.ThreadID != review.req.ThreadID || f.Steps[flowTest].ReportID != report || f.Reviewed != head || len(runner) > 0 {
		t.Fatal("review retry repeated prior steps")
	}
	finish(retried, "Review notes\nCOVE_PASS")
	if f.State != "accept" {
		t.Fatal("did not await human acceptance", f.State)
	}
	reviewThread := a.threadByID(f.Steps[flowReview].ThreadID)
	reviewThread.Messages = append(reviewThread.Messages, &Message{ID: "manual-reply", Text: "Later manual note"})
	if err := uiTest.Click(a.t("flow.results")); err != nil {
		t.Fatal(err)
	}
	if !uiTest.HasText("Review notes") || uiTest.HasText("Later manual note") {
		t.Fatal("manual chat overwrote the review report")
	}
	frameUntil(t, uiTest, "reviewed diff", func() bool { _, one := uiTest.Find("one"); _, two := uiTest.Find("two"); return one && two })
	if err := uiTest.Click("one"); err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "flow-review.png"), uiTest.Image())
	}
	a.savePreferences()
	a.drainPersistence()
	prefs, err := config.Load(a.PrefsPath)
	if err != nil || len(prefs.Flows) != 1 || len(prefs.AgentRoles) != 1 || prefs.Flows[0].State != "accept" {
		t.Fatalf("persistence %v", err)
	}
	if runSyntheticGit(t, root, "log", "-1", "--format=%s") != "seed" {
		t.Fatal("modified base without authorization")
	}
	if err := uiTest.Click("Accept"); err != nil {
		t.Fatal(err)
	}
	if err := uiTest.Click("Merge locally · main"); err != nil {
		t.Fatal(err)
	}
	if err := uiTest.Click("Confirm · Merge locally · main"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, uiTest, "fast-forward", func() bool { return f.State != "merging" })
	if f.State != "merged" {
		t.Fatal(f.State, f.Error)
	}
	if _, err := os.Stat(filepath.Join(root, "two")); err != nil {
		t.Fatal(err)
	}
}

func TestFlowNavigation(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a, tt := newHeadlessApp(dark, "zh-Hans")
		t.Cleanup(a.Close)
		click := func(name string) {
			t.Helper()
			if err := tt.Click(name); err != nil {
				t.Fatal(err)
			}
		}
		click("编排中心")
		for _, label := range []string{"待开始", "规划中", "执行中", "待审查", "需要处理", "已完成"} {
			if !tt.HasText(label) {
				t.Fatal(label)
			}
		}
		click("新建编排")
		if !tt.HasText("先规划") {
			t.Fatal("missing planning")
		}
		click("取消")
		click("Agents")
		click("角色库")
		click("新建角色")
		a.flow.name.Set("Example")
		a.flow.prompt.Set("Review changes")
		tt.Frame()
		click("保存角色")
		if len(a.flow.roles) != 1 || !tt.HasText("Example") {
			t.Fatal("role was not created")
		}
		click("编排中心")
		team := [4]config.AgentRole{{Provider: "claude"}, {Provider: "codex"}, {Provider: "opencode"}, {Provider: "claude"}}
		for i, st := range []string{"draft", "confirm", "build", "review", "failed", "done"} {
			f := a.newFlow(a.Repos[0], []string{"新增通知设置", "整理接口契约", "改进列表性能", "验证表单交互", "导出示例数据", "更新主题样式"}[i], team)
			f.State = st
		}
		a.Sync()
		tt.Frame()
		if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
			name := "light"
			if dark {
				name = "dark"
			}
			savePNG(t, filepath.Join(dir, "flows-"+name+".png"), tt.Image())
		}
		click("收件箱")
		if !tt.HasText("导出示例数据") || tt.HasText("更新主题样式") {
			t.Fatal("inbox filtering")
		}
		click("工作区")
		if _, ok := tt.Find("Agent 额度"); !ok {
			t.Fatal("quota shortcut")
		}
		tt.Key(0, ui.KeyEscape)
	}
}

func TestFlowRestorationAndGates(t *testing.T) {
	a := NewApp()
	a.DisableLiveTerminal()
	defer a.Close()
	f := config.Flow{ID: "flow-808", State: "build", Phase: "build"}
	f.Steps[1] = config.FlowStep{ThreadID: a.Threads[0].ID, Running: true}
	a.restoreFlows(config.Preferences{Flows: []config.Flow{f}})
	x := a.flow.runs[0]
	if x.State != "paused" || x.Steps[1].Running {
		t.Fatal("detached job silently resumed")
	}
	if a.nextID("flow") == "flow-808" {
		t.Fatal("ID reused")
	}
	x.State = "build"
	x.Steps[1].Running = true
	a.flowTurnEnded(a.Threads[0], &Message{outcome: agent.TurnFailed, lastError: "quota exceeded"})
	if x.State != "quota" || x.Steps[1].Done {
		t.Fatalf("quota failure lost %+v", x)
	}
	a.flowTurnEnded(a.Threads[0], &Message{})
	if x.State != "quota" {
		t.Fatal("late success overrode failure")
	}
	x.State = "review"
	x.Phase = "review"
	x.Steps[4] = config.FlowStep{ThreadID: a.Threads[1].ID, Running: true}
	a.flowTurnEnded(a.Threads[1], &Message{Text: "COVE_REVISE"})
	if x.State != "revise" {
		t.Fatal("review finding ignored")
	}
}

func TestFlowQuotaPanel(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.quota.tracked = map[Provider]bool{ProviderCodex: true}
	a.CLIStatus = agentQuotaTestCLIs()
	a.quota.entries = map[Provider]*quotaEntry{ProviderCodex: {reading: agent.Quota{Windows: []agent.QuotaWindow{{Minutes: 300, UsedPercent: 100}}}}}
	if err := tt.Click("Agent usage"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Refresh usage") || !tt.HasText("Exhausted") {
		t.Fatal("missing exhausted status or refresh action")
	}
	a.quota.entries[ProviderCodex].reading.Windows[0].UsedPercent = 82
	a.markSettings()
	tt.Frame()
	if !tt.HasText("18% remaining") {
		t.Fatal("remaining quota not shown")
	}
}

func TestFlowEditorAndFilters(t *testing.T) {
	a, tt := newHeadlessApp(true, "zh-Hans")
	defer a.Close()
	a.Repos = []Repo{{Name: "sample-project", ID: "repo-202", BaseBranch: "main"}}
	a.flow.roles = []config.AgentRole{{ID: "role-204", Name: "Example", Provider: "codex", Prompt: "Mock prompt"}}
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatal(err)
		}
	}
	click("编排中心")
	click("新建编排")
	a.flow.prompt.Set("Example task")
	tt.Frame()
	click("Claude Code")
	click("Example · Codex CLI")
	if a.flow.draft.Roles[0].ID != "role-204" {
		t.Fatal("missing role assignment")
	}
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "flow-form.png"), tt.Image())
	}
	click("稍后启动")
	click("Example task")
	click("取消编排")
	click("确认 · 取消编排")
	click("编排中心")
	if tt.HasText("Example task") {
		t.Fatal("cancelled task visible")
	}
	click("全部状态")
	click("已取消")
	click("Example task")
	click("恢复")
	click("编排中心")
	if !tt.HasText("Example task") {
		t.Fatal("restore failed")
	}
	tt.Resize(880, 580)
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "flow-compact.png"), tt.Image())
	}
}

func TestFlowRetryRequiresNewCommitConfirmation(t *testing.T) {
	a := NewApp()
	a.DisableLiveTerminal()
	defer a.Close()
	for _, phase := range []string{"integrate", "checkpoint", "merge"} {
		f := &config.Flow{State: "paused", Phase: phase}
		f.Steps[1].Done = true
		f.Steps[2].Done = true
		a.startFlow(f, phase)
		if f.State != phase {
			t.Fatalf("retry skipped %s gate: %s", phase, f.State)
		}
	}
}

func TestFlowInlineRoleAndWorkspace(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.Repos = []Repo{{Name: "sample", ID: "repo-209", BaseBranch: "main"}}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Orchestration")
	click("New workflow")
	a.flow.prompt.Set("Example goal")
	click("New role")
	a.flow.name.Set("Example role")
	a.flow.prompt.Set("Example guidance")
	tt.Frame()
	click("Save role")
	if a.flow.page != "new" || a.flow.prompt.Peek() != "Example goal" {
		t.Fatal("lost draft")
	}
	click("Claude Code")
	click("Example role · Claude Code")
	click("Save draft")
	if len(a.flow.runs) != 1 || a.flow.runs[0].Roles[0].Name != "Example role" {
		t.Fatal("lost inline assignment")
	}
	a.NewTab()
	tt.Frame()
	if a.flow.page != "" {
		t.Fatal("new tab hidden by board")
	}
}

func TestFlowParallelInterruption(t *testing.T) {
	a := NewApp()
	a.DisableLiveTerminal()
	defer a.Close()
	f := a.newFlow(a.Repos[0], "Synthetic goal", [4]config.AgentRole{})
	f.State = "build"
	f.Phase = "build"
	f.Steps[1] = config.FlowStep{ThreadID: a.Threads[0].ID, Running: true}
	f.Steps[2] = config.FlowStep{ThreadID: a.Threads[1].ID, Running: true}
	a.flowTurnEnded(a.Threads[0], &Message{outcome: agent.TurnInterrupted})
	a.flowTurnEnded(a.Threads[1], &Message{Text: "sample result"})
	if !f.Steps[2].Done || f.State != "paused" {
		t.Fatal("lost completed sibling on interruption")
	}
}

func TestFlowInvalidOutput(t *testing.T) {
	for _, tc := range []struct {
		step        int
		phase, text string
	}{
		{flowPlan, "split", "sample plan"},
		{flowPlan, "split", `{"tasks":[{"id":"a","role":"front","title":"A","depends_on":["b"]},{"id":"b","role":"back","title":"B","depends_on":["a"]}]}`},
		{flowPlan, "split", `{"tasks":[{"id":"a","role":"back","title":"A","depends_on":["unknown"]}]}`},
		{flowPlan, "split", `{"tasks":[{"id":"a","role":"unknown","title":"A"}]}`},
		{flowReview, "review", "incomplete"},
		{flowReview, "review", "**COVE_REVISE**\nCOVE_PASS"},
		{flowReview, "review", "COVE_REVISE\nCOVE_PASS"},
		{flowTest, "test", "unclear"},
	} {
		a := NewApp()
		a.DisableLiveTerminal()
		defer a.Close()
		f := a.newFlow(a.Repos[0], "fixture", [4]config.AgentRole{})
		f.Phase = tc.phase
		f.Steps[tc.step] = config.FlowStep{Running: true, ThreadID: a.Threads[0].ID}
		a.flowTurnEnded(a.Threads[0], &Message{Text: tc.text})
		if f.State != "failed" || f.Error == "" || f.Steps[tc.step].Done {
			t.Errorf("accepted %s as %s", tc.text, f.State)
		}
	}
}

func TestFlowLocalCheckFailure(t *testing.T) {
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	runSyntheticGit(t, root, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "--allow-empty", "-m", "seed")
	a, tt := newHeadlessApp(true, "en")
	defer a.Close()
	a.Repos = []Repo{{ID: "repo-501", Name: "fixture", Path: root, BaseBranch: "main"}}
	runner := make(flowRunner, 4)
	a.Runner = runner
	f := a.newFlow(a.Repos[0], "fixture", [4]config.AgentRole{})
	f.CheckCommand = "git ls-files --error-unmatch missing"
	th := &Thread{ID: "th-551", RepoID: f.RepoID, WorktreePath: root, Branch: "main", Workspace: WorkspaceWorktree, Status: StatusReady}
	a.Threads = append(a.Threads, th)
	f.Steps[0].ThreadID = th.ID
	f.State = "verify"
	a.verifyFlow(f)
	if f.State != "checking" {
		t.Fatalf("local check did not start: %s", f.State)
	}
	frameUntil(t, tt, "check", func() bool { return f.State != "checking" })
	if f.State != "revise" || f.CheckedSHA != "" || len(runner) > 0 || !strings.Contains(f.Error, "missing") {
		t.Fatal(f.State, f.Error)
	}
}

func TestFlowDeliveryGates(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	repo := &a.Repos[0]
	repo.RemoteHost = "github.com"
	repo.RemoteSlug = "example/sample"
	f := a.newFlow(*repo, "example task", [4]config.AgentRole{})
	f.State = "merge"
	f.Reviewed = "abc"
	f.Steps[0].ThreadID = a.Threads[0].ID
	a.showFlow(f)
	tt.Frame()
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "flow-delivery.png"), tt.Image())
	}
	if err := tt.Click("Push and create PR"); err != nil {
		t.Fatal(err)
	}
	if f.State != "merge" || f.PRNumber != 0 {
		t.Fatal("pushed without confirmation")
	}
	f.PRNumber = 42
	f.PRRepo = repo.RemoteSlug
	for _, state := range []string{"ciNone", "ciWait", "ciFail", "ciPass"} {
		f.State = state
		a.flowChanged()
		tt.Frame()
		if state == "ciFail" && !tt.HasText("Request changes") {
			t.Error("CI failure has no repair path")
		}
		if !tt.HasText("Refresh CI") || tt.HasText("Merge PR") != (state == "ciPass") {
			t.Fatal(state)
		}
	}
	f.State = "merge"
	a.flowChanged()
	tt.Frame()
	if !tt.HasText("Push reviewed fixes") {
		t.Error("missing PR update confirmation")
	}
	f.State = "merged"
	a.flowChanged()
	tt.Frame()
	if err := tt.Click("Archive"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Clean up worktree") {
		t.Fatal("missing cleanup action")
	}
}

func TestFlowRepairBoundaries(t *testing.T) {
	a := NewApp()
	a.DisableLiveTerminal()
	defer a.Close()
	f := a.newFlow(a.Repos[0], "fixture", [4]config.AgentRole{})
	a.flow.roles = []config.AgentRole{{ID: "role-20", Name: "fixture", Provider: "codex", Model: "model-1"}}
	if _, err := a.parseTasks(f, `{"tasks":[{"id":"unit","title":"sample","role":"role-20"}]}`); err == nil {
		t.Error("empty slots exposed the whole role library")
	}
	f.Workers = []config.TeamWorker{{ID: "role-20", Role: a.flow.roles[0]}}
	tasks, err := a.parseTasks(f, `{"tasks":[{"id":"unit","title":"sample","role":"role-20"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	f.Tasks = tasks
	f.Repairs = 2
	a.finishQuality(f, flowReview, &Message{Text: "broken\nCOVE_REVISE unit"})
	if f.State != "revise" || stepRole(f, flowFix).Model != "model-1" {
		t.Fatal("third repair should require a decision", f.State)
	}
	if _, err = a.parseTasks(f, `{"tasks":[{"id":"unit","title":"sample","role":"role-20","dependencies":["missing"]}]}`); err == nil {
		t.Fatal("unknown dependency field bypassed scheduling")
	}
	f.Tasks[0].Step.Running = true
	prefs := a.savedFlows()
	f.Tasks[0].Step.Running = false
	if !prefs[0].Tasks[0].Step.Running {
		t.Fatal("mutable task escaped snapshot")
	}
	a.restoreFlows(config.Preferences{Flows: prefs})
	if a.flow.runs[0].State != "paused" || a.flow.runs[0].Tasks[0].Step.Running {
		t.Fatal("resumed unjournaled task")
	}
}

func TestFlowRetryOwnership(t *testing.T) {
	a, tt := newHeadlessApp(true, "en")
	defer a.Close()
	f := a.newFlow(a.Repos[0], "fixture", [4]config.AgentRole{})
	f.State = "quota"
	f.Phase = "fix"
	f.RepairOwner = "unit"
	f.Tasks = []config.FlowTask{{ID: "unit", Title: "sample", Role: config.AgentRole{Provider: "codex"}, Step: config.FlowStep{Done: true}, Integrated: true}}
	a.flow.roles = []config.AgentRole{{ID: "role-805", Provider: "codex", Name: "Replacement", Model: "mock-model"}}
	a.showFlow(f)
	tt.Frame()
	if !tt.HasText("unit") {
		t.Fatal("repair owner cannot be reassigned after quota failure")
	}
	if err := tt.Click("Codex CLI"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Replacement · Codex CLI"); err != nil {
		t.Fatal(err)
	}
	if stepRole(f, flowFix).ID != "role-805" {
		t.Fatal("repair owner unchanged")
	}
	f.State = "merge"
	f.Reviewed = "fixture"
	a.flowChanged()
	tt.Frame()
	if !tt.HasText("Retest and review") {
		t.Fatal("no revalidation path when a reviewed commit changes")
	}
}

func TestFlowBoardTaskSearch(t *testing.T) {
	a, tt := newHeadlessApp(true, "en")
	defer a.Close()
	f := a.newFlow(a.Repos[0], "Sample board run", [4]config.AgentRole{{Provider: "codex"}, {Provider: "claude", Name: "Unused"}})
	f.State = "build"
	f.Tasks = []config.FlowTask{{ID: "unit", Title: "Mock verification", Role: config.AgentRole{Name: "Fixture specialist", Provider: "opencode"}, Step: config.FlowStep{Done: true}}, {ID: "other", Title: "Next step", DependsOn: []string{"unit"}, Role: config.AgentRole{Provider: "codex"}}}
	a.goFlow("center")
	tt.Frame()
	for _, q := range []string{"specialist", "verification", "opencode", "unused"} {
		a.flow.search.Set(q)
		tt.Frame()
		if tt.HasText(f.Goal) != (q != "unused") {
			t.Errorf("incorrect results for %s", q)
		}
	}
	a.flow.search.Set("")
	tt.Frame()
	if !tt.HasText("1/2") {
		t.Fatal("missing task progress")
	}
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "flow-progress.png"), tt.Image())
	}
}

func TestFlowRoleProviderPicker(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a, tt := newHeadlessApp(dark, "zh-Hans")
		t.Cleanup(a.Close)
		a.DefaultModels[ProviderClaude] = "example-default"
		a.editRole(config.AgentRole{Provider: "codex", Model: "fixture-model", Name: "示例角色", Prompt: "检查示例文件"})
		tt.Frame()
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
		}
		shot := func(name string) {
			if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
				if dark {
					name += "-dark"
				} else {
					name += "-light"
				}
				savePNG(t, filepath.Join(dir, "role-"+name+".png"), tt.Image())
			}
		}
		shot("form")
		click("Codex CLI")
		shot("agents")
		click("Codex CLI")
		if tt.HasText("Claude Code") || a.flow.model.Peek() != "fixture-model" {
			t.Fatal("reselecting the current agent should preserve a custom model")
		}
		click("Codex CLI")
		tt.Type("claU")
		if !tt.HasText("Claude Code") || tt.HasText("OpenCode") {
			t.Fatal("provider name filter failed")
		}
		tt.Key(0, ui.KeyEscape)
		if tt.HasText("Claude Code") || a.flow.model.Peek() != "fixture-model" {
			t.Fatal("escape did not preserve the selection")
		}
		click("Codex CLI")
		if !tt.HasText("OpenCode") {
			t.Fatal("filter survived dismissal")
		}
		tt.Type("nonexistent-fixture")
		if !tt.HasText("没有匹配的 Agent") {
			t.Fatal("missing empty state")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Resize(880, 580)
		click("Codex CLI")
		shot("compact")
		tt.Type("agy")
		if !tt.HasText("Antigravity") || tt.HasText("OpenCode") {
			t.Fatal("CLI alias filter failed")
		}
		tt.Key(0, ui.KeyEscape)
		click("Codex CLI")
		click("Claude Code")
		if a.flow.role.Provider != "claude" || a.flow.model.Peek() != "example-default" || tt.HasText("OpenCode") {
			t.Fatal("provider selection did not update the model and close")
		}
		click("保存角色")
		if len(a.flow.roles) != 1 || a.flow.roles[0].Model != "example-default" || a.flow.roles[0].Provider != "claude" || a.flow.page != "agents" {
			t.Fatal("unexpected edit result")
		}
	}
}

func TestDeleteFlowCancelsCheck(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	f := &config.Flow{ID: "flow-1", State: "checking"}
	a.flow.runs = []*config.Flow{f}
	calls := 0
	a.flow.checks = map[*config.Flow]context.CancelFunc{f: func() { calls++ }}
	a.flow.verifyErrors = map[*config.Flow]string{f: "previous error"}
	a.flow.autoFix = map[*config.Flow]repairGrant{f: {}}
	a.flowPRTitle(f)
	a.flowDiffSelected("detail-flow-1")
	a.flowDiffSelected("detail-flow-1-conflict")
	a.flowDiffSelected("inspector-flow-1-review")
	other := a.flowDiffSelected("inspector-flow-10-review")

	a.deleteFlow(f)
	if calls != 1 || len(a.flow.checks) != 0 || len(a.flow.verifyErrors) != 0 {
		t.Errorf("cancel calls = %d, checks = %d, errors = %v", calls, len(a.flow.checks), a.flow.verifyErrors)
	}
	if len(a.flow.autoFix) != 0 || len(a.flow.prTitles) != 0 {
		t.Error("deleted flow retained repair or PR state")
	}
	if len(a.flow.diffSelected) != 1 || a.flow.diffSelected["inspector-flow-10-review"] != other {
		t.Errorf("remaining diff selections = %v", a.flow.diffSelected)
	}
}

func TestRemoveFlowsForRepoCancelsChecks(t *testing.T) {
	a, _ := newHeadlessApp(true, "en")
	defer a.Close()
	first := &config.Flow{ID: "flow-1", RepoID: "repo-a", State: "checking"}
	second := &config.Flow{ID: "flow-2", RepoID: "repo-a", State: "checking"}
	other := &config.Flow{ID: "flow-3", RepoID: "repo-b", State: "checking"}
	a.flow.runs = []*config.Flow{first, other, second}
	calls := map[*config.Flow]int{}
	a.flow.checks = map[*config.Flow]context.CancelFunc{}
	for _, f := range a.flow.runs {
		a.flow.checks[f] = func() { calls[f]++ }
	}
	a.removeFlowsForRepo("repo-a")
	if calls[first] != 1 || calls[second] != 1 || calls[other] != 0 || len(a.flow.checks) != 1 || a.flow.checks[other] == nil {
		t.Fatalf("cancel calls = %v, remaining checks = %d", calls, len(a.flow.checks))
	}
}

func TestFinishFlowCheckIgnoresDeletedFlow(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	f := &config.Flow{ID: "flow-1", State: "checking"}
	a.flow.runs = []*config.Flow{f}
	a.deleteFlow(f)
	// A replacement with the same ID must not accept the old run's result.
	a.flow.runs = []*config.Flow{{ID: f.ID}}
	rev := a.sig.flowRev.Peek()
	for _, err := range []error{context.Canceled, nil} {
		a.finishFlowCheck(f, "check", "sample-sha", "sample output", err)
		if f.State != "checking" || f.Error != "" || f.CheckedSHA != "" || len(a.flow.verifyErrors) != 0 || a.sig.flowRev.Peek() != rev {
			t.Fatalf("late result %v changed deleted flow: state=%q error=%q sha=%q errors=%v", err, f.State, f.Error, f.CheckedSHA, a.flow.verifyErrors)
		}
	}
}

func TestFlowStatusKeyHash(t *testing.T) {
	t.Run("empty runs are stable without panic", func(t *testing.T) {
		bare := &App{}
		var k1 uint64 = bare.flowStatusKey()
		k2 := bare.flowStatusKey()
		if k1 != k2 {
			t.Fatalf("expected stable empty hash on bare app, got %d vs %d", k1, k2)
		}

		a, _ := newHeadlessApp(false, "en")
		defer a.Close()
		a.flow.runs = nil
		e1 := a.flowStatusKey()
		a.flow.runs = []*config.Flow{}
		e2 := a.flowStatusKey()
		if e1 != e2 {
			t.Fatalf("expected stable empty hash, got %d vs %d", e1, e2)
		}
	})

	t.Run("tracks state, blocked, selected-busy, and running thread turnRev", func(t *testing.T) {
		a, _ := newHeadlessApp(false, "en")
		defer a.Close()
		role := config.AgentRole{Provider: "codex"}
		f1 := a.newFlow(a.Repos[0], "First flow", [4]config.AgentRole{role, role, role, role})
		f2 := a.newFlow(a.Repos[0], "Second flow", [4]config.AgentRole{role, role, role, role})
		f1.State = "build"
		f2.State = "draft"

		runningTh := &Thread{ID: "running-step-thread", RepoID: a.Repos[0].ID, Provider: ProviderCodex, Status: StatusRunning}
		idleTh := &Thread{ID: "idle-step-thread", RepoID: a.Repos[0].ID, Provider: ProviderCodex, Status: StatusReady}
		a.Threads = append(a.Threads, runningTh, idleTh)
		f1.Steps[flowFront] = config.FlowStep{Running: true, ThreadID: runningTh.ID}
		f2.Steps[flowBack] = config.FlowStep{Running: false, ThreadID: idleTh.ID}

		// Identical state produces identical hash.
		base := a.flowStatusKey()
		if again := a.flowStatusKey(); again != base {
			t.Fatalf("expected equal hash for unchanged state: %d vs %d", base, again)
		}
		// Bumping sidebarRev alone without changing flow state keeps the hash stable.
		bumpSig(a.sig.sidebarRev)
		if afterSidebar := a.flowStatusKey(); afterSidebar != base {
			t.Fatalf("expected hash unchanged when only sidebarRev bumps: %d vs %d", base, afterSidebar)
		}

		// Flow state change alters hash.
		f2.State = "review"
		afterState := a.flowStatusKey()
		if afterState == base {
			t.Fatal("expected hash to change when a flow state changes")
		}
		f2.State = "draft"

		// Blocked state change (missing running thread) alters hash.
		f1.Steps[flowFront].ThreadID = "missing-thread"
		afterBlocked := a.flowStatusKey()
		if afterBlocked == base {
			t.Fatal("expected hash to change when a running step becomes blocked")
		}
		f1.Steps[flowFront].ThreadID = runningTh.ID

		// Action state change (pending approval -> authorize) alters hash.
		ap := &ApprovalCard{ID: "ap-hash", Headline: "Approve tool", State: ApprovalPending}
		runningTh.Messages = []*Message{{ID: "m-ap", Approvals: []*ApprovalCard{ap}}}
		afterAuthorize := a.flowStatusKey()
		if afterAuthorize == base {
			t.Fatal("expected hash to change when a running thread enters authorize state")
		}
		runningTh.Messages = nil

		// Selected + busy flag alters hash.
		a.flow.selected = f1
		afterSelectedBusy := a.flowStatusKey()
		if afterSelectedBusy == base {
			t.Fatal("expected hash to change when a busy flow becomes selected")
		}
		a.flow.selected = nil

		// Running thread turnRev change alters hash.
		beforeTurn := a.flowStatusKey()
		if runningTh.turnRev == nil {
			t.Fatal("expected flowStatusKey to initialize and track running thread turnRev")
		}
		bumpSig(runningTh.turnRev)
		afterTurn := a.flowStatusKey()
		if afterTurn == beforeTurn {
			t.Fatal("expected hash to change when a running thread's turnRev changes")
		}

		// Non-running thread turnRev change does not alter hash.
		if idleTh.turnRev == nil {
			idleTh.turnRev = ui.NewSignal(0)
		}
		bumpSig(idleTh.turnRev)
		if afterIdleTurn := a.flowStatusKey(); afterIdleTurn != afterTurn {
			t.Fatalf("expected hash unchanged for non-running thread turnRev: %d vs %d", afterTurn, afterIdleTurn)
		}

		// Computing the status key allocates no intermediate strings.
		if allocs := testing.AllocsPerRun(50, func() { _ = a.flowStatusKey() }); allocs != 0 {
			t.Fatalf("expected 0 allocs per flowStatusKey call, got %.1f", allocs)
		}
	})

	t.Run("updates mounted flow card when running thread turnRev bumps", func(t *testing.T) {
		a, tt := newHeadlessApp(false, "en")
		defer a.Close()
		role := config.AgentRole{Provider: "codex"}
		f := a.newFlow(a.Repos[0], "Reactive status card", [4]config.AgentRole{role, role, role, role})
		f.State, f.Phase = "build", "build"
		th := &Thread{ID: "reactive-worker", RepoID: a.Repos[0].ID, Provider: ProviderCodex, Status: StatusRunning}
		a.Threads = append(a.Threads, th)
		f.Steps[flowFront] = config.FlowStep{Running: true, ThreadID: th.ID}
		a.showFlow(f)
		tt.Frame()
		if tt.HasText("Approve reactive tool") {
			t.Fatal("unexpected approval before turn update")
		}
		ap := &ApprovalCard{ID: "ap-reactive", Headline: "Approve reactive tool", State: ApprovalPending}
		th.Messages = []*Message{{ID: "m-reactive", Approvals: []*ApprovalCard{ap}}}
		a.syncThreadTurn(th)
		tt.Frame()
		if !tt.HasText("Approve reactive tool") {
			t.Fatal("flow card did not re-render when running thread turnRev bumped")
		}
	})
}

func TestFlowDiffCacheLRU(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	keys := make([]flowDiffKey, flowDiffCacheLimit+3)
	for i := range keys {
		keys[i] = flowDiffKey{root: "repo", base: "base", reviewed: fmt.Sprintf("review-%d", i)}
		a.flowDiffStore(keys[i], []*DiffFile{{Path: keys[i].reviewed}})
		want := min(i+1, flowDiffCacheLimit)
		if len(a.flow.diffCache) != want || len(a.flow.diffOrder) != want {
			t.Fatalf("write %d: cache/order sizes = %d/%d, want %d", i, len(a.flow.diffCache), len(a.flow.diffOrder), want)
		}
	}
	if files, ok := a.flowDiffLookup(keys[3]); !ok || len(files) != 1 || files[0].Path != keys[3].reviewed {
		t.Fatalf("oldest surviving diff = %v, hit = %v", files, ok)
	}
	a.flowDiffStore(keys[0], []*DiffFile{{Path: "reloaded"}})
	if _, ok := a.flowDiffLookup(keys[4]); ok {
		t.Error("least recently used diff survived")
	}
	if _, ok := a.flowDiffLookup(keys[3]); !ok {
		t.Error("recently accessed diff was evicted")
	}
	a.flowDiffStore(keys[0], []*DiffFile{{Path: "replacement"}})
	if files, ok := a.flowDiffLookup(keys[0]); !ok || len(files) != 1 || files[0].Path != "replacement" || len(a.flow.diffOrder) != flowDiffCacheLimit {
		t.Error("replacing a diff must update the files without duplicating the key")
	}
}

func TestDeleteFlowDropsDiffs(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	f := &config.Flow{ID: "flow-1", BaseSHA: "base", Reviewed: "review"}
	a.flow.runs = []*config.Flow{f}
	keep := flowDiffKey{root: "repo", base: "other", reviewed: "unrelated"}
	for _, key := range []flowDiffKey{
		{root: "repo", base: f.BaseSHA, reviewed: "previous"},
		keep,
		{root: "repo", base: "other", reviewed: f.Reviewed},
	} {
		a.flowDiffStore(key, []*DiffFile{{Path: "sample.go"}})
	}
	a.deleteFlow(f)
	if len(a.flow.diffCache) != 1 || len(a.flow.diffOrder) != 1 || a.flow.diffOrder[0] != keep || a.flow.diffCache[keep] == nil {
		t.Fatalf("remaining cache = %v, order = %v", a.flow.diffCache, a.flow.diffOrder)
	}
}

func TestFlowCoordinatorRoster(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	lead := config.AgentRole{Name: "Planner", Provider: "codex", Prompt: "Implement immediately"}
	one := config.AgentRole{Name: "Queue specialist", Provider: "antigravity", Prompt: "Own queue scheduling"}
	two := config.AgentRole{Name: "Cache specialist", Provider: "claude", Prompt: "Own cache eviction"}
	f := a.newFlow(a.Repos[0], "Sample goal", [4]config.AgentRole{lead, one, two, lead})
	a.flow.roles = []config.AgentRole{{ID: "outside", Name: "Not selected", Provider: "claude", Prompt: "Unrelated instructions"}}
	for _, phase := range []string{"plan", "split"} {
		f.Phase = phase
		p := a.flowPrompt(f, flowPlan)
		for _, v := range []string{one.Name, two.Name, one.Prompt, two.Prompt, one.Provider, two.Provider, "front", "back", lead.Prompt} {
			if !strings.Contains(p, v) {
				t.Errorf("%s: missing %s", phase, v)
			}
		}
		if strings.Contains(p, "Not selected") {
			t.Errorf("%s: unselected worker in roster", phase)
		}
	}
	if _, err := a.parseTasks(f, `{"tasks":[{"id":"sample","role":"outside","title":"Example"}]}`); err == nil {
		t.Error("unselected role accepted")
	}
	f.Workers = []config.TeamWorker{{ID: "custom", Role: one}}
	if p := a.flowPrompt(f, flowPlan); strings.Contains(p, two.Prompt) || !strings.Contains(p, "custom") || !strings.Contains(p, one.Prompt) {
		t.Error("wrong custom roster")
	}
}

func TestFlowCoordinatorPreflight(t *testing.T) {
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	commit := func() {
		runSyntheticGit(t, root, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "--allow-empty", "-m", "seed")
	}
	commit()
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.WorktreeRoot = t.TempDir()
	a.Repos = []Repo{{ID: "sample", Path: root, Name: "sample", BaseBranch: "main"}}
	r := make(flowRunner, 3)
	a.Runner = r
	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(a.Repos[0], "Sample", [4]config.AgentRole{role, role, role, role})
	f.BaseSHA = runSyntheticGit(t, root, "rev-parse", "HEAD")
	a.Threads = append(a.Threads, &Thread{ID: "example", RepoID: f.RepoID, Branch: "main", WorktreePath: root, Provider: ProviderCodex, Workspace: WorkspaceWorktree})
	f.Steps[flowPlan].ThreadID = "example"
	commit()
	a.startFlow(f, "split")
	frameUntil(t, tt, "check plan", func() bool { return f.Error != "" || len(r) > 0 })
	if len(r) != 0 || f.State != "failed" {
		t.Fatalf("accepted coordinator commit: %s", f.State)
	}
	// Retry after preparing one worker is still part of the first wave.
	f.Tasks = []config.FlowTask{
		{ID: "done", Role: role, Step: config.FlowStep{ThreadID: "previous", Done: true}},
		{ID: "next", Role: role},
	}
	a.startFlow(f, "build")
	frameUntil(t, tt, "check remaining worker", func() bool { return f.State == "failed" || len(r) > 0 })
	if len(r) != 0 || f.Error != a.t("flow.planChanged") {
		t.Fatalf("first wave retried from changed checkout: %s %s", f.State, f.Error)
	}
}
