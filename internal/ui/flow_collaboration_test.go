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

func TestFlowToolCollaboration(t *testing.T) {
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	runSyntheticGit(t, root, "-c", "user.name=Example", "-c", "user.email=test@example.test", "commit", "--allow-empty", "-m", "seed")
	a, tt := newHeadlessApp(true, "zh-Hans")
	defer a.Close()
	a.WorktreeRoot = t.TempDir()
	a.Repos = []Repo{{ID: "example", Path: root, Name: "sample", BaseBranch: "main"}}
	runner := make(flowRunner, 8)
	a.Runner = runner
	a.EnabledAgents[ProviderCodex], a.EnabledAgents[ProviderClaude] = true, true
	team := sampleSavedTeam()
	f := a.newFlow(a.Repos[0], "Sample docs", [4]config.AgentRole{0: team.Coordinator, 3: team.Reviewer})
	f.Workers = team.Workers
	a.showFlow(f)
	a.startFlow(f, "plan")
	next := func(mode string) flowTurn {
		t.Helper()
		frameUntil(t, tt, "collaboration "+mode, func() bool { return len(runner) > 0 || f.Error != "" })
		if f.Error != "" {
			t.Fatal(f.Error)
		}
		turn := <-runner
		if turn.req.FlowTools != mode || turn.req.Coordinator != (mode != "worker") {
			t.Fatal(mode, turn.req.FlowTools, turn.req.Coordinator)
		}
		return turn
	}
	finish := func(turn flowTurn, text string) {
		turn.emit(agent.Event{Kind: agent.EventText, Text: text})
		turn.emit(agent.Event{Kind: agent.EventDone})
		tt.Frame()
	}
	tool := func(turn flowTurn, name, args string) {
		turn.emit(agent.Event{Kind: agent.EventFlowTool, ToolID: name, Text: args})
		tt.Frame()
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(a.t(label)); err != nil {
			t.Fatal(err)
		}
	}
	finish(next(""), "Sample analysis\nCOVE_TASK_DONE")
	split := next("split")
	tool(split, "dispatch_tasks", `{"tasks":[{"id":"docs","title":"Write docs","role":"worker-1"},{"id":"index","title":"Index","role":"worker-1","depends_on":["docs"]}]}`)
	finish(split, "Submitted")
	if f.State != "confirm" || len(f.Tasks) != 2 || len(runner) > 0 {
		t.Fatal("bypassed confirmation", f.State)
	}
	click("flow.approve")
	work := next("worker")
	tool(work, "report_progress", `{"message":"Draft ready"}`)
	if len(runner) != 0 || !strings.Contains(f.History[len(f.History)-1].Step, "Draft ready") {
		t.Fatal("progress triggered a turn or went missing")
	}
	tool(work, "request_help", `{"message":"Which sample format?"}`)
	finish(work, "Blocked")
	lead := next("assist")
	if !strings.Contains(lead.req.Prompt, "Which sample format?") || f.Tasks[0].Step.Done {
		t.Fatal("lost blocker")
	}
	tool(lead, "revise_plan", `{"tasks":[{"id":"examples","title":"Add examples","role":"worker-1","depends_on":["docs"]},{"id":"index","title":"Index","role":"worker-1","depends_on":["examples"]}]}`)
	finish(lead, "Use plain text\nCOVE_TASK_DONE")
	if f.State != "paused" || len(f.Tasks) != 2 || len(runner) > 0 || !tt.HasText("Use plain text") {
		t.Fatal("unexpected proposal state", f.State, f.Error)
	}
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		tt.Advance(300 * time.Millisecond)
		savePNG(t, filepath.Join(dir, "assist.png"), tt.Image())
	}
	if err := tt.Click(a.t("flow.updatedTask") + " · index"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("docs → examples") || f.Tasks[1].DependsOn[0] != "docs" {
		t.Fatal("opening the dependency diff should only preview it")
	}
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		tt.Advance(300 * time.Millisecond)
		savePNG(t, filepath.Join(dir, "assist-expanded.png"), tt.Image())
	}
	click("flow.runOptions")
	if !tt.HasText(a.t("flow.parallel")) {
		t.Fatal("run options did not open")
	}
	click("flow.runOptions")
	click("flow.applyAdvice")
	resumed := next("worker")
	if resumed.req.WorktreePath != work.req.WorktreePath || !strings.Contains(resumed.req.Prompt, "Use plain text") || len(f.Tasks) != 3 || f.Tasks[1].DependsOn[0] != "examples" {
		t.Fatal("lost work or revision")
	}
	finish(resumed, "Completed\nCOVE_TASK_DONE")
	if f.State != "integrate" || len(runner) != 0 {
		t.Fatal("bypassed batch", f.State)
	}
}

func TestFlowToolRevisionGuards(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	a.EnabledAgents[ProviderCodex] = true
	team := sampleSavedTeam()
	f := &config.Flow{State: "paused", Phase: "build", Workers: team.Workers, Advice: "Example", Tasks: []config.FlowTask{
		{ID: "a", Title: "Sample", Role: team.Workers[0].Role, Step: config.FlowStep{ThreadID: "existing", Help: "Example question"}},
		{ID: "b", Title: "Future", Role: team.Workers[0].Role, DependsOn: []string{"a"}},
		{ID: "c", Title: "Skipped", Role: team.Workers[0].Role, Step: config.FlowStep{Skipped: true}},
	}}
	for _, task := range []string{
		`{"id":"a","role":"worker-1","title":"Replace started"}`,
		`{"id":"b","role":"worker-1","title":"Cycle","depends_on":["b"]}`,
		`{"id":"d","role":"other","title":"Out of roster"}`,
		`{"id":"d","role":"worker-1","title":"Use skipped","depends_on":["c"]}`,
		`{"id":"d","role":"worker-1","title":"Unknown","depends_on":["missing"]}`,
		`{"id":"d","role":"worker-1","title":"One"},{"id":"d","role":"worker-1","title":"Two"}`,
	} {
		f.ToolPlan = `{"tasks":[` + task + `]}`
		if _, err := a.revisedTasks(f); err == nil {
			t.Fatal("invalid update accepted", task)
		}
		a.resolveAssistance(f, true)
		if f.Tasks[0].Step.ThreadID != "existing" || f.Advice == "" || len(f.Tasks) != 3 {
			t.Fatal("partial update")
		}
	}
	f.ToolPlan = `{"tasks":[{"id":"b","role":"worker-1","title":"Revised","depends_on":["a"]}]}`
	if tasks, err := a.revisedTasks(f); err != nil || tasks[1].Title != "Revised" || tasks[0].Step != f.Tasks[0].Step {
		t.Fatal(err)
	}
}

func TestFlowToolRestoreAndDismiss(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	team := sampleSavedTeam()
	a.EnabledAgents[ProviderCodex], a.EnabledAgents[ProviderClaude] = true, true
	f := a.newFlow(a.Repos[0], "Sample workflow", [4]config.AgentRole{0: team.Coordinator, 3: team.Reviewer})
	f.Workers = team.Workers
	f.State, f.Phase = "paused", "build"
	f.Tasks = []config.FlowTask{{ID: "draft", Title: "Sample draft", Role: team.Workers[0].Role, Step: config.FlowStep{Help: "Sample question", Hold: "paused", ThreadID: "old"}}}
	f.ToolPlan = `{"tasks":[{"id":"check","title":"Sample check","role":"worker-1","depends_on":["draft"]}]}`
	f.Advice = "Example guidance"
	a.restoreFlows(config.Preferences{Flows: a.savedFlows()})
	f = a.flow.runs[0]
	a.showFlow(f)
	tt.Frame()
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		tt.Advance(300 * time.Millisecond)
		savePNG(t, filepath.Join(dir, "assist-light.png"), tt.Image())
	}
	if !tt.HasText("Example guidance") || !tt.HasText("Sample check") || a.canEditPlan(f) {
		t.Fatal("lost pending approval on restore")
	}
	tt.Resize(880, 580)
	f.Goal = "Sample workflow\n" + strings.Repeat("Example requirement ", 16)
	a.flowChanged()
	tt.Frame()
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		tt.Advance(300 * time.Millisecond)
		savePNG(t, filepath.Join(dir, "assist-compact.png"), tt.Image())
	}
	if rect, ok := tt.Find(a.t("flow.applyAdvice")); !ok || rect.Y < 0 || rect.X < 0 || rect.Y+rect.H > 580 || rect.X+rect.W > 880 {
		t.Fatalf("pending decision out of view: %v", rect)
	}
	cancel, visible := tt.Find(a.t("flow.cancelRun"))
	tab, found := tt.Find(a.t("flow.graph"))
	if !visible || !found || cancel.Y >= tab.Y+tab.H || cancel.Y+cancel.H <= tab.Y {
		t.Fatalf("cancel should stay with the view controls: %v, %v", cancel, tab)
	}
	if err := tt.Click(a.t("goal.expand")); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText(f.Goal) {
		t.Fatal("full workflow goal missing")
	}
	if err := tt.Click(a.t("goal.collapse")); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(a.t("flow.dismissAdvice")); err != nil {
		t.Fatal(err)
	}
	if f.Advice != "" || f.ToolPlan != "" || pendingHelp(f) || f.State != "paused" || len(f.Tasks) != 1 || !a.canEditPlan(f) {
		t.Fatal("proposal not dismissed")
	}
	f.Phase, f.State, f.Error = "assist", "failed", "Unavailable"
	f.Tasks[0].Step.Help = "Second request"
	a.flowChanged()
	tt.Frame()
	if err := tt.Click(a.t("flow.dismissAdvice")); err != nil {
		t.Fatal(err)
	}
	if f.Phase != "build" || f.State != "paused" || pendingHelp(f) || f.Tasks[0].Step.ThreadID != "old" {
		t.Fatal("failed coordinator stranded the worker")
	}
}

func TestFlowToolConcurrentHelp(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	team := sampleSavedTeam()
	f := a.newFlow(a.Repos[0], "Example", [4]config.AgentRole{0: team.Coordinator})
	f.State, f.Phase = "build", "build"
	f.Workers = team.Workers
	f.Tasks = []config.FlowTask{{ID: "a", Role: team.Workers[0].Role}, {ID: "b", Role: team.Workers[0].Role}, {ID: "c", Role: team.Workers[0].Role}}
	var members []*Thread
	for i := 0; i < 2; i++ {
		th := &Thread{ID: f.Tasks[i].ID, runningMessage: &Message{}}
		a.Threads = append(a.Threads, th)
		members = append(members, th)
		f.Tasks[i].Step = config.FlowStep{ThreadID: th.ID, Running: true}
	}
	ev := agent.Event{Kind: agent.EventFlowTool, ToolID: "request_help", Text: `{"message":"Need guidance"}`}
	a.applyFlowTool(members[0], &Message{}, ev)
	if pendingHelp(f) {
		t.Fatal("stale message triggered help")
	}
	a.applyFlowTool(members[0], members[0].runningMessage, ev)
	a.flowTurnEnded(members[0], members[0].runningMessage)
	if !pendingHelp(f) || f.Tasks[0].Step.Done || !f.Tasks[1].Step.Running || f.Tasks[2].Step.Running || f.Phase != "build" {
		t.Fatal("changed active batch")
	}
	a.applyFlowTool(members[1], members[1].runningMessage, ev)
	if strings.Count(helpSummary(f), "Need guidance") != 2 {
		t.Fatal("lost sibling request")
	}
	a.pauseFlow(f, "cancelled")
	a.applyFlowTool(members[1], members[1].runningMessage, agent.Event{Kind: agent.EventFlowTool, ToolID: "request_help", Text: `{"message":"Late"}`})
	if strings.Contains(helpSummary(f), "Late") || flowRunning(f) {
		t.Fatal("cancelled turn mutated flow")
	}
}
