package coveui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"cove/internal/agent"
	"cove/internal/config"
)

func TestFlowRerunIntegrated(t *testing.T) {
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	runSyntheticGit(t, root, "config", "user.name", "Example")
	runSyntheticGit(t, root, "config", "user.email", "dev@example.test")
	runSyntheticGit(t, root, "commit", "--allow-empty", "-m", "seed")
	tree := filepath.Join(t.TempDir(), "integrated")
	runSyntheticGit(t, root, "worktree", "add", "-b", "task/example", tree, "HEAD")
	if err := os.WriteFile(filepath.Join(tree, "sibling.txt"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	runSyntheticGit(t, tree, "add", "sibling.txt")
	runSyntheticGit(t, tree, "commit", "-m", "integrated")
	head := strings.TrimSpace(runSyntheticGit(t, tree, "rev-parse", "HEAD"))
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	repo := Repo{ID: "repo-800", Name: "sample", Path: root, BaseBranch: "main"}
	a.Repos = []Repo{repo}
	runner := make(flowRunner, 6)
	a.Runner = runner
	a.EnabledAgents[ProviderClaude] = true
	old := config.AgentRole{Provider: "claude", Name: "Writer"}
	nextRole := config.AgentRole{Provider: "codex", Name: "Editor", Model: "example", Prompt: "Check spelling"}
	f := a.newFlow(repo, "Prepare sample release", [4]config.AgentRole{nextRole, old, nextRole, nextRole})
	f.Workers = []config.TeamWorker{{ID: "writer", Role: old}, {ID: "editor", Role: nextRole}}
	f.Tasks = []config.FlowTask{
		{ID: "docs", Title: "Write guide — Specify valid formats", Role: old, Integrated: true, Step: config.FlowStep{ThreadID: "original", Done: true}},
		{ID: "index", Title: "Index pages", DependsOn: []string{"docs"}, Role: nextRole, Integrated: true, Step: config.FlowStep{ThreadID: "sibling", Done: true}},
	}
	lead := &Thread{ID: "lead", RepoID: repo.ID, Branch: "task/example", WorktreePath: tree, Workspace: WorkspaceWorktree, Provider: ProviderCodex, Status: StatusReady}
	a.Threads = append(a.Threads, lead)
	f.Steps[flowPlan] = config.FlowStep{ThreadID: lead.ID, Done: true}
	f.Steps[flowTest] = config.FlowStep{Done: true, ReportID: "old-test"}
	f.Steps[flowReview] = config.FlowStep{ReportID: "old-review"}
	f.Steps[flowFix] = config.FlowStep{ThreadID: "old-fix", Done: true}
	f.State, f.Phase, f.Error = "failed", "review", "Incomplete review"
	f.BaseSHA = strings.TrimSpace(runSyntheticGit(t, root, "rev-parse", "HEAD"))
	f.CheckedSHA, f.Reviewed = head, head
	f.CheckCommand = "git ls-files --error-unmatch sibling.txt guide.txt"
	a.showFlowMember(f, firstTask)
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click(a.t("flow.rerun"))
	click(a.t("rename.cancel"))
	if len(runner) != 0 || f.Reviewed != head || f.Error != "Incomplete review" || f.RepairOwner != "" {
		t.Fatal("cancel changed the flow")
	}
	click(a.t("flow.tasksView"))
	click(a.t("flow.rerun") + " · docs")
	click("Writer · Claude")
	click("Editor · Codex")
	click(a.t("flow.rerunNote"))
	tt.Type("Use short examples")
	tt.Advance(300 * time.Millisecond)
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "rerun-light.png"), tt.Image())
	}
	click(a.t("flow.rerunStart"))
	next := func() flowTurn {
		t.Helper()
		frameUntil(t, tt, "run", func() bool { return len(runner) > 0 || f.State == "failed" && f.Error != "Incomplete review" })
		if len(runner) == 0 {
			t.Fatal(f.State, f.Error)
		}
		return <-runner
	}
	turn := next()
	if turn.req.WorktreePath != tree || turn.req.ThreadID == "old-fix" || turn.req.ThreadID == "original" || turn.req.Provider != "codex" || turn.req.Model != "example" {
		t.Fatal("lost integration tree or role", turn.req)
	}
	for _, part := range []string{"Specify valid formats", "Check spelling", "Use short examples", "COVE_TASK_DONE"} {
		if !strings.Contains(turn.req.Prompt, part) {
			t.Fatalf("missing %q in %s", part, turn.req.Prompt)
		}
	}
	if !slices.Contains(f.PastThreads, "old-fix") || !f.Tasks[0].Role.Equal(old) || f.Tasks[0].Step.ThreadID != "original" || !f.Tasks[1].Integrated || f.CheckedSHA != "" || f.Reviewed != "" || f.Steps[flowTest].Done || f.Steps[flowReview].ReportID != "" {
		t.Fatal("history or verification state corrupted")
	}
	if err := os.WriteFile(filepath.Join(tree, "guide.txt"), []byte("sample"), 0600); err != nil {
		t.Fatal(err)
	}
	turn.emit(agent.Event{Kind: agent.EventDone, Outcome: agent.TurnInterrupted})
	tt.Frame()
	if f.State != "paused" || f.Phase != "fix" {
		t.Fatal("lost interrupted rerun", f.State)
	}
	saved := a.savedFlows()[0]
	if !stepRole(&saved, flowFix).Equal(nextRole) {
		t.Fatal("lost reassignment in saved state")
	}
	a.startFlow(f, "fix")
	retry := next()
	if retry.req.ThreadID != turn.req.ThreadID || !strings.Contains(retry.req.Prompt, "Specify valid formats") {
		t.Fatal("lost rerun during retry")
	}
	finish := func(turn flowTurn, reply string) {
		turn.emit(agent.Event{Kind: agent.EventText, Text: reply})
		turn.emit(agent.Event{Kind: agent.EventDone})
		tt.Frame()
	}
	finish(retry, "Updated guide\nCOVE_TASK_DONE")
	if f.State != "checkpoint" || len(runner) != 0 || strings.TrimSpace(runSyntheticGit(t, tree, "rev-parse", "HEAD")) != head {
		t.Fatal("rerun skipped user checkpoint")
	}
	a.integrateFlow(f)
	checks := next()
	if f.Phase != "test" || f.CheckedSHA == "" || f.CheckedSHA == head || f.CheckedSHA != f.Reviewed {
		t.Fatal("missing new verification", f.State, f.Error)
	}
	finish(checks, "Tests passed\nCOVE_PASS")
	review := next()
	if f.Phase != "review" {
		t.Fatal(f.Phase)
	}
	finish(review, "Reviewed\nCOVE_PASS")
	if f.State != "accept" || len(runner) != 0 || strings.TrimSpace(runSyntheticGit(t, root, "rev-parse", "HEAD")) != f.BaseSHA {
		t.Fatal("rerun did not wait for acceptance")
	}
}

func TestFlowRerunAvailability(t *testing.T) {
	f := &config.Flow{Phase: "review", State: "failed", Tasks: []config.FlowTask{
		{ID: "alpha", Integrated: true, Step: config.FlowStep{Done: true}},
		{ID: "beta", Integrated: true, Step: config.FlowStep{Skipped: true}},
	}}
	for _, i := range []int{-1, flowPlan, flowTest, flowReview, flowFix, firstTask + 1, firstTask + 2} {
		if canRerunIntegrated(f, i) {
			t.Fatalf("allowed non-worker or skipped task %d", i)
		}
	}
	for _, state := range []string{"failed", "quota", "paused", "accept", "revise", "merge", "ciFail", "verify"} {
		f.State = state
		if !canRerunIntegrated(f, firstTask) {
			t.Errorf("missing recovery at %s", state)
		}
	}
	for _, state := range []string{"queued", "checking", "review", "fix", "integrate", "build", "checkpoint", "conflict", "delivering", "ciPass", "merged", "done", "cancelled"} {
		f.State = state
		if canRerunIntegrated(f, firstTask) {
			t.Errorf("unsafe recovery at %s", state)
		}
	}
	f.State = "accept"
	f.Archived = true
	if canRerunIntegrated(f, firstTask) {
		t.Fatal("allowed archived run")
	}
	f.Archived = false
	f.Tasks[1].Integrated = false
	if canRerunIntegrated(f, firstTask) {
		t.Fatal("allowed incomplete batch")
	}
}

func TestFlowRerunProtectsAcceptance(t *testing.T) {
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	runSyntheticGit(t, root, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "--allow-empty", "-m", "seed")
	tree := filepath.Join(t.TempDir(), "sample")
	runSyntheticGit(t, root, "worktree", "add", "-b", "task/sample", tree, "HEAD")
	head := strings.TrimSpace(runSyntheticGit(t, tree, "rev-parse", "HEAD"))
	a, tt := newHeadlessApp(true, "zh-Hans")
	defer a.Close()
	tt.Resize(880, 580)
	runner := make(flowRunner, 5)
	a.Runner = runner
	repo := Repo{ID: "repo-800", Name: "sample", Path: root, BaseBranch: "main"}
	a.Repos = []Repo{repo}
	role := config.AgentRole{Provider: "codex", Name: "文档"}
	f := a.newFlow(repo, "更新示例文档", [4]config.AgentRole{role, role, role, role})
	f.Workers = []config.TeamWorker{{ID: "writer", Role: role}}
	f.Tasks = []config.FlowTask{{ID: "docs", Title: "更新使用说明", Integrated: true, Role: role, Step: config.FlowStep{Done: true}}}
	f.Steps[flowPlan] = config.FlowStep{ThreadID: "lead", Done: true}
	f.Steps[flowReview] = config.FlowStep{Done: true, ReportID: "prior"}
	f.State, f.Phase, f.Reviewed = "accept", "review", head
	lead := &Thread{ID: "lead", RepoID: repo.ID, Branch: "task/sample", WorktreePath: tree, Workspace: WorkspaceWorktree, Provider: ProviderCodex, Status: StatusReady}
	a.Threads = append(a.Threads, lead)
	a.showFlow(f)
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	tt.Advance(350 * time.Millisecond)
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "rerun-graph.png"), tt.Image())
	}
	click("docs · 更新使用说明")
	click(a.t("flow.rerun"))
	tt.Advance(350 * time.Millisecond)
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "rerun-dark.png"), tt.Image())
	}
	click(a.t("rename.cancel"))
	other := role
	other.Prompt = "Different instructions"
	if a.rerunIntegrated(f, firstTask, other, "") {
		t.Fatal("accepted role outside team")
	}
	for _, what := range []string{"moved", "checked", "dirty"} {
		if what == "moved" {
			f.Reviewed = "different-commit"
		} else if what == "checked" {
			f.State, f.Phase, f.Reviewed, f.CheckedSHA = "paused", "test", "", "different-commit"
		} else {
			f.State, f.Phase, f.Reviewed, f.CheckedSHA = "accept", "review", head, ""
			if err := os.WriteFile(filepath.Join(tree, "edits"), []byte("preserve"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		previous, state := f.Reviewed, f.State
		if !a.rerunIntegrated(f, firstTask, role, "") {
			t.Fatal("missing validation")
		}
		frameUntil(t, tt, "checkout validation", func() bool { return f.State != "queued" })
		if len(runner) != 0 || f.State != state || f.Reviewed != previous || f.Steps[flowReview].ReportID != "prior" || !f.Steps[flowReview].Done || f.RepairOwner != "" {
			t.Fatal("preflight changed reviewed state", what)
		}
	}
}

func TestFlowRerunDoesNotLeakIntoRepair(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(a.Repos[0], "Sample", [4]config.AgentRole{role, role, role, role})
	f.State, f.Phase, f.RepairOwner = "accept", "review", "front"
	f.Steps[flowFix] = config.FlowStep{Done: true, ThreadID: "old", RerunRole: &config.AgentRole{Provider: "claude"}}
	if !stepRole(f, flowFix).Equal(role) {
		t.Error("manual repair would still use the rerun role")
	}
	a.requestRepair(f, "front")
	if f.Steps[flowFix].RerunRole != nil || f.Steps[flowFix].ThreadID != "" || !slices.Contains(f.PastThreads, "old") {
		t.Fatal("repair reused temporary role")
	}
}

func TestFlowRerunKeepsAssignmentContext(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	f := &config.Flow{Phase: "fix", RepairOwner: "docs", Tasks: []config.FlowTask{
		{ID: "schema", Title: "Sample schema", Step: config.FlowStep{ThreadID: "upstream"}},
		{ID: "docs", Title: "Describe schema", DependsOn: []string{"schema"}},
	}}
	f.Steps[flowFix].RerunRole = &config.AgentRole{Provider: "codex"}
	f.Steps[flowPlan] = config.FlowStep{ThreadID: "planner", ReportID: "plan"}
	f.Steps[flowReview].ThreadID = "reviewer"
	a.Threads = append(a.Threads,
		&Thread{ID: "planner", Messages: []*Message{{ID: "plan", Text: "Use sample conventions"}}},
		&Thread{ID: "upstream", Messages: []*Message{{Text: "Schema uses two fields"}}},
		&Thread{ID: "reviewer", Messages: []*Message{{Text: "Outdated verdict"}}},
	)
	prompt := a.flowPrompt(f, flowFix)
	if !strings.Contains(prompt, "Use sample conventions") || !strings.Contains(prompt, "Schema uses two fields") || strings.Contains(prompt, "Outdated verdict") {
		t.Fatal(prompt)
	}
}
