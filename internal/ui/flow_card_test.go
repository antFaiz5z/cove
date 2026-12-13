package coveui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cove/internal/agent"
	"cove/internal/config"
	"github.com/egoist/mygo/ui"
)

func TestFlowCoordinatorCard(t *testing.T) {
	for _, locale := range []string{"zh-Hans", "en"} {
		a, tt := newHeadlessApp(locale == "zh-Hans", locale)
		t.Cleanup(a.Close)
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
		}
		shot := func(name string) {
			if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
				savePNG(t, filepath.Join(dir, "card-"+locale+"-"+name+".png"), tt.Image())
			}
		}
		codex, claude := config.AgentRole{Provider: "codex"}, config.AgentRole{Provider: "claude"}
		f := a.newFlow(a.Repos[0], "Add a search feature to the example project", [4]config.AgentRole{codex, claude, codex, claude})
		f.Tasks = []config.FlowTask{{ID: "ui", Title: "Search page", Role: claude, Integrated: true, Step: config.FlowStep{Done: true}}, {ID: "api", Title: "Search endpoint", Role: codex, Integrated: true, Step: config.FlowStep{Done: true, ThreadID: "worker-example"}}}
		lead := a.activeThread()
		lead.Provider = ProviderCodex
		f.Reviewed = "example-revision"
		title, issue := "api · Search endpoint", "Missing regression test"
		if locale == "zh-Hans" {
			f.Goal = "为示例项目增加搜索功能，并验证异常输入。"
			f.Tasks[0].Title, f.Tasks[1].Title = "搜索页面", "搜索接口"
			title, issue = "api · 搜索接口", "缺少异常输入的测试用例"
		}
		lead.Messages = []*Message{{ID: "lead-msg", Text: "Example plan"}}
		f.Steps[flowPlan] = config.FlowStep{ThreadID: lead.ID, Done: true}
		f.Steps[flowTest].Done = true
		f.Steps[flowReview] = config.FlowStep{ThreadID: "review-example", Running: true}
		worker := &Thread{ID: "worker-example", Branch: "feature/sample", Provider: ProviderCodex, Files: []*DiffFile{newDiffFile("handler.go", "handler.go", "M", "old", "new")}, Messages: []*Message{{ID: "worker-msg", Text: "Worker note"}}}
		review := &Thread{ID: "review-example", Provider: "claude", Messages: []*Message{{ID: "report", Text: issue + "\nCOVE_REVISE api"}}}
		a.Threads = append(a.Threads, worker, review)
		f.State, f.Phase = "review", "review"
		f.Repairs = 2 // Exercise the manual handoff after the automatic repair limit.
		a.flowTurnEnded(review, review.Messages[0])
		if f.State != "revise" || f.RepairOwner != "api" {
			t.Fatal("expected manual review handoff", f.State)
		}
		a.showFlow(f)
		tt.Frame()
		if !tt.HasText("2 / 4") || !tt.HasText(issue) || !tt.HasText(a.t("flow.cardTitle")) {
			t.Fatal(tt.Texts())
		}
		if locale == "zh-Hans" && !tt.HasText("交给 Codex 修复") {
			t.Fatal("wrong repair owner")
		}
		tt.Frame()
		click(title)
		shot("review")
		click(a.t("flow.memberChanges"))
		click("handler.go")
		shot("diff")
		click(a.t("flow.prevMember"))
		if !tt.HasText("ui · " + f.Tasks[0].Title) {
			t.Fatal("no previous task")
		}
		click(a.t("flow.closeMember"))
		click(a.t("flow.findingDetails"))
		if !tt.HasText(issue) {
			t.Fatal("missing reviewer details")
		}
		before := strings.Count(strings.Join(tt.Texts(), "\n"), a.t("flow.revise"))
		click(a.t("flow.tasksView"))
		if strings.Count(strings.Join(tt.Texts(), "\n"), a.t("flow.revise")) != before || tt.HasText("COVE_REVISE") {
			t.Fatal("list lost the pending repair or exposed the verdict protocol")
		}
		click(a.t("flow.activity") + " · 2")
		if !tt.HasText(a.t("flow.draft")) {
			t.Fatal("activity missing")
		}
		shot("list")
		click(a.t("flow.graph"))
		tt.Resize(880, 580)
		tt.Frame()
		shot("compact")
		a.openFlowThread(lead.ID)
		tt.Resize(1320, 840)
		tt.Frame()
		if !tt.HasText(a.t("flow.cardTitle")) || !tt.HasText("2 / 4") {
			t.Fatal("missing inline coordinator card")
		}
		shot("chat")
		click(title)
		if a.flow.selected != f || a.flow.page != "detail" || !tt.HasText("Worker note") {
			t.Fatal("incorrect member navigation")
		}
	}
}

func TestFlowSplitTranscript(t *testing.T) {
	for _, locale := range []string{"zh-Hans", "en"} {
		a, tt := newHeadlessApp(locale == "en", locale)
		t.Cleanup(a.Close)
		role := config.AgentRole{Provider: "claude"}
		f := a.newFlow(a.Repos[0], "Sample", [4]config.AgentRole{role, role, role, role})
		f.Roles[1].Name = "Sample designer"
		lead := a.activeThread()
		f.Steps[flowPlan] = config.FlowStep{ThreadID: lead.ID, Done: true, ReportID: "report"}
		f.State, f.Phase = "confirm", "split"
		raw := `{"tasks":[{"id":"api","title":"Sample endpoint","role":"back"}]}`
		lead.Messages = []*Message{
			{ID: "report", Text: "Sample analysis"},
			{ID: "request", IsUser: true, Text: a.flowPrompt(f, flowPlan)},
			{ID: "result", Text: raw},
		}
		var err error
		if f.Tasks, err = a.parseTasks(f, raw); err != nil {
			t.Fatal(err)
		}
		a.restoreFlows(config.Preferences{Flows: a.savedFlows()})
		f = a.flow.runs[0]
		a.Sync()
		tt.Frame()
		check := func() {
			t.Helper()
			text := strings.Join(tt.Texts(), "\n")
			if strings.Contains(text, "role = ") || strings.Contains(text, `"tasks"`) || !tt.HasText("Sample analysis") || !tt.HasText(a.t("flow.approve")) {
				t.Errorf("internal task exchange leaked or plan controls lost: %s", text)
			}
		}
		check()
		if !tt.HasText(a.t("flow.readOnlyPlanning")) {
			t.Error("coordinator does not show locked planning permissions")
		}
		if !strings.Contains(strings.Join(tt.Texts(), " "), "Sample designer") {
			t.Error("missing notice for the member with no tasks")
		}
		if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
			savePNG(t, filepath.Join(dir, "split-"+locale+".png"), tt.Image())
		}
		a.showFlowMember(f, flowPlan)
		tt.Frame()
		check()
		if lead.Messages[2].Text != raw || displayMessageText(lead, &Message{ID: "ordinary", Text: raw}) != raw {
			t.Fatal("changed stored plan or hid ordinary JSON")
		}
	}
}

func TestFlowEmptyAnalysis(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	role := config.AgentRole{Provider: "antigravity"}
	f := a.newFlow(a.Repos[0], "Sample", [4]config.AgentRole{role, role, role, role})
	lead := a.activeThread()
	lead.Provider = Provider(role.Provider)
	f.Steps[flowPlan] = config.FlowStep{ThreadID: lead.ID, Done: true}
	f.State, f.Phase = "confirm", "split"
	f.Tasks = []config.FlowTask{{ID: "api", Title: "Sample endpoint", Role: role}}
	lead.Messages = []*Message{{ID: "result", Text: `{"tasks":[]}`, flowSplit: true}}
	a.Sync()
	tt.Frame()
	if !tt.HasText(a.t("flow.approve")) || tt.HasText(a.t("chat.modeTUI")) || a.flowReport(f, flowPlan) != "" {
		t.Error("empty analysis should leave a reviewable plan without a raw protocol report or an unsupported TUI")
	}
}

func TestFlowInterruptedSplit(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	f := &config.Flow{Phase: "split"}
	m := &Message{flowSplit: true, Text: `{"tasks":[{"id":"sample`, outcome: agent.TurnInterrupted}
	a.handleTurnFailure(f, flowPlan, m)
	if f.State != "paused" || f.Error != "" {
		t.Fatalf("paused split showed partial task data: %q", f.Error)
	}
	m.outcome, m.lastError = agent.TurnFailed, "sample CLI error"
	a.handleTurnFailure(f, flowPlan, m)
	if f.State != "failed" || f.Error != m.lastError {
		t.Fatal("lost split failure reason")
	}
}

func TestFlowCardControls(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	r := config.AgentRole{Provider: "codex"}
	f := a.newFlow(a.Repos[0], "Example", [4]config.AgentRole{r, r, r, r})
	f.State, f.Phase = "build", "build"
	ap := &ApprovalCard{ID: "sample-approval", Headline: "Run sample", State: ApprovalPending}
	th := &Thread{ID: "sample-child", Provider: "codex", Messages: []*Message{{ID: "sample-message", Approvals: []*ApprovalCard{ap}}}}
	a.Threads = append(a.Threads, th)
	f.Steps[flowFront] = config.FlowStep{Running: true, ThreadID: th.ID}
	a.showFlow(f)
	tt.Frame()
	if !tt.HasText(ap.Headline) {
		t.Fatal("missing approval")
	}
	if err := tt.Click(a.t("chat.deny")); err != nil {
		t.Fatal(err)
	}
	if ap.State != ApprovalDenied {
		t.Fatal(ap.State)
	}
	if err := tt.Click(a.t("flow.pause")); err != nil {
		t.Fatal(err)
	}
	if f.State != "paused" || flowRunning(f) {
		t.Fatal("card pause failed")
	}
}

func TestFlowCardFixAuthority(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	f := a.newFlow(a.Repos[0], "Turn scoped approval", [4]config.AgentRole{})
	first := &Message{ID: "original"}
	th := &Thread{ID: "repair-id"}
	f.Phase, f.State = "fix", "fix"
	f.Steps[flowFix] = config.FlowStep{ThreadID: th.ID, Running: true}
	a.flow.autoFix = map[*config.Flow]repairGrant{f: {"sample", first}}
	a.flowTurnEnded(th, &Message{ID: "queued-followup"})
	if f.State != "checkpoint" || len(a.flow.autoFix) > 0 {
		t.Fatal("authorization escaped original turn")
	}
}

func TestFlowCardMention(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	r := config.AgentRole{Provider: "codex"}
	f := a.newFlow(a.Repos[0], "Example", [4]config.AgentRole{r, r, r, r})
	f.State, f.Phase = "build", "build"
	lead := &Thread{ID: "sample-lead", Provider: "codex", Status: StatusRunning}
	worker := &Thread{ID: "sample-dev", Provider: "codex", Status: StatusRunning}
	for _, th := range []*Thread{lead, worker} {
		th.RunHandle = agent.NewRunHandle(func() {}, make(chan struct{}))
		defer func() { th.RunHandle = nil }()
	}
	a.Threads = append(a.Threads, lead, worker)
	f.Steps[flowPlan] = config.FlowStep{ThreadID: lead.ID}
	f.Tasks = []config.FlowTask{{ID: "api", Role: r, Title: "Example task", Step: config.FlowStep{ThreadID: worker.ID, Running: true}}}
	a.showFlow(f)
	tt.Frame()
	if err := tt.Click(a.t("flow.leadMessage")); err != nil {
		t.Fatal(err)
	}
	tt.Type("@api Add mock test")
	tt.Key(0, ui.KeyEnter)
	if len(worker.Queue) != 1 || worker.Queue[0].Text != "Add mock test" || len(lead.Queue) != 0 {
		t.Fatal("mention routed to wrong target")
	}
}

func TestFlowPauseFinding(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	f := a.newFlow(a.Repos[0], "Sample", [4]config.AgentRole{})
	f.State, f.Phase, f.RepairOwner = "revise", "review", "front"
	a.showFlow(f)
	tt.Frame()
	if err := tt.Click(a.t("flow.pause")); err != nil {
		t.Fatal(err)
	}
	if f.State != "paused" {
		t.Fatal("review not paused")
	}
	a.restoreFlows(config.Preferences{Flows: a.savedFlows()})
	f = a.flow.runs[0]
	a.showFlow(f)
	tt.Frame()
	if err := tt.Click(a.t("flow.resumeTask")); err != nil {
		t.Fatal(err)
	}
	if f.State != "revise" || f.Phase != "review" || f.RepairOwner != "front" {
		t.Fatal("resume lost finding")
	}
}

func TestFlowCardEdges(t *testing.T) {
	f := &config.Flow{Tasks: []config.FlowTask{
		{ID: "a"}, {ID: "b"}, {ID: "c", DependsOn: []string{"a"}}, {ID: "end", DependsOn: []string{"b", "c"}},
	}}
	levels := flowLevels(f)
	var points []flowPoint
	for _, level := range levels {
		for _, index := range level {
			points = append(points, flowPoint{index: index})
		}
	}
	want := map[[2]int]bool{{flowPlan, firstTask}: true, {flowPlan, firstTask + 1}: true, {firstTask, firstTask + 2}: true, {firstTask + 1, firstTask + 3}: true, {firstTask + 2, firstTask + 3}: true, {firstTask + 3, flowReview}: true}
	for _, edge := range flowWires(f, points) {
		key := [2]int{edge.from.index, edge.to.index}
		if !want[key] {
			t.Fatal("spurious edge", key)
		}
		delete(want, key)
	}
	if len(want) != 0 {
		t.Fatal("missing dependency", want)
	}
}

func TestFlowInlineEmptyLead(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	lead := a.activeThread()
	lead.Messages = nil
	f := a.newFlow(a.Repos[0], "Example", [4]config.AgentRole{})
	f.Steps[flowPlan].ThreadID = lead.ID
	f.State, f.Phase = "paused", "build"
	a.openFlowThread(lead.ID)
	tt.Frame()
	if !tt.HasText(a.t("flow.cardTitle")) || !tt.HasText(a.t("flow.retry")) {
		t.Fatal("missing direct-launch card or resume action")
	}
}

func TestFlowConcurrentRepair(t *testing.T) {
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	path := t.TempDir()
	runner := make(flowRunner, 3)
	a.Runner = runner
	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(a.Repos[0], "Sample", [4]config.AgentRole{role, role, role, role})
	f.Phase, f.State, f.RepairOwner = "fix", "fix", "front"
	repair := &Message{ID: "repair", Text: "Fixing example"}
	th := &Thread{ID: "fix", WorktreePath: path, Messages: []*Message{repair}}
	other := &Thread{ID: "another", WorktreePath: path, Provider: ProviderCodex}
	a.Threads = append(a.Threads, th, other)
	f.Steps[flowFix] = config.FlowStep{ThreadID: th.ID, Running: true}
	a.flow.autoFix = map[*config.Flow]repairGrant{f: {head: "sample", message: repair}}
	a.showFlow(f)
	tt.Frame()
	tt.Frame()
	if err := tt.Click(a.t("flow.front")); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText(repair.Text) {
		t.Error("repair node opened old task")
	}
	a.dispatchPromptToThread(nil, other, "Synthetic task", nil, nil)
	frameUntil(t, tt, "another session", func() bool { return len(runner) > 0 })
	(<-runner).emit(agent.Event{Kind: agent.EventDone})
	tt.Frame()
	if len(a.flow.autoFix) != 0 {
		t.Error("another turn on the same worktree left auto-commit armed")
	}
}

func TestFlowResults(t *testing.T) {
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("query.go", "package example\n\nconst limit = 1\n")
	runSyntheticGit(t, root, "add", ".")
	runSyntheticGit(t, root, "commit", "-m", "seed")
	base := runSyntheticGit(t, root, "rev-parse", "HEAD")
	write("query.go", "package example\n\nconst limit = 5\n")
	write("query_test.go", "package example\n\n// Mock query coverage\n")
	write("results.go", "package example\n")
	runSyntheticGit(t, root, "add", ".")
	runSyntheticGit(t, root, "commit", "-m", "sample")
	head := runSyntheticGit(t, root, "rev-parse", "HEAD")
	for _, locale := range []string{"zh-Hans", "en"} {
		a, tt := newHeadlessApp(locale == "zh-Hans", locale)
		t.Cleanup(a.Close)
		a.Repos = []Repo{{ID: "mock", Name: "Example", Path: root, BaseBranch: "main"}}
		goal, tests, issue, title := "Add a search feature", "Existing checks passed.", "Add coverage for empty and whitespace-only searches in query_test.go.", "Search API"
		if locale == "zh-Hans" {
			goal, tests, issue, title = "为示例项目添加搜索功能。", "现有用例通过。", "请在 query_test.go 中补充空字符串和纯空格查询的测试用例。", "搜索接口"
		}
		codex, claude := config.AgentRole{Provider: "codex"}, config.AgentRole{Provider: "claude"}
		f := a.newFlow(a.Repos[0], goal, [4]config.AgentRole{codex, claude, codex, claude})
		f.BaseSHA, f.Reviewed, f.State, f.Phase, f.RepairOwner = base, head, "revise", "review", "api"
		f.Tasks = []config.FlowTask{{ID: "ui", Title: "UI", Role: claude, Step: config.FlowStep{Done: true}}, {ID: "api", Title: title, Role: codex, Step: config.FlowStep{Done: true}}}
		f.Steps[flowPlan].Done = true
		f.Steps[flowTest] = config.FlowStep{Done: true, ThreadID: "tests", ReportID: "checks"}
		f.Steps[flowReview] = config.FlowStep{ThreadID: "review", ReportID: "report"}
		a.Threads = []*Thread{
			{ID: "tests", Provider: "codex", Messages: []*Message{{ID: "checks", Text: tests + "\nCOVE_PASS"}}},
			{ID: "review", Provider: "claude", Messages: []*Message{{ID: "report", Text: issue + "\nCOVE_REVISE api"}}},
		}
		a.showFlow(f)
		tt.Frame()
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
		}
		shot := func(view string) {
			if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
				savePNG(t, filepath.Join(dir, "results-"+locale+"-"+view+".png"), tt.Image())
			}
		}
		click(a.t("flow.closeMember"))
		click(a.t("flow.results"))
		frameUntil(t, tt, "changed files", func() bool { _, ok := tt.Find("query.go"); return ok })
		tt.Frame()
		shot("wide")
		if strings.Count(strings.Join(tt.Texts(), "\n"), issue) != 1 || !tt.HasText(tests) {
			t.Fatal("show the finding once alongside the test report", tt.Texts())
		}
		if !tt.HasText("+3") || !tt.HasText("-1") || !tt.HasText(base[:7]+" → "+head[:7]) {
			t.Fatal("missing line counts or commit range", tt.Texts())
		}
		before, _ := tt.Find("query_test.go")
		click("query.go")
		tt.Frame()
		shot("expanded")
		expanded, ok := tt.Find("query_test.go")
		if !ok || expanded.Y <= before.Y || expanded.Y-before.Y > 160 {
			t.Fatalf("short diff should expand to fit its four lines, got height %.1f", expanded.Y-before.Y)
		}
		click("query.go")
		tt.Frame()
		if closed, ok := tt.Find("query_test.go"); !ok || closed.Y != before.Y {
			t.Fatal("file did not collapse")
		}
		tt.Resize(880, 840)
		tt.Frame()
		click(a.t("flow.findingDetails"))
		tt.Frame()
		shot("compact")
		if !tt.HasText(a.t("flow.conversation")) {
			t.Fatal("review did not open")
		}
		click(a.t("flow.closeMember"))
		click(a.t("flow.graph"))
		if !tt.HasText(issue) {
			t.Fatal("missing graph finding")
		}
	}
}
