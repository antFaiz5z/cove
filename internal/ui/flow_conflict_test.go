package coveui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cove/internal/agent"
	"cove/internal/config"
)

func TestFlowConflictRecovery(t *testing.T) {
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	runSyntheticGit(t, root, "config", "user.name", "Example")
	runSyntheticGit(t, root, "config", "user.email", "dev@example.test")
	runSyntheticGit(t, root, "commit", "--allow-empty", "-m", "seed")
	base := runSyntheticGit(t, root, "rev-parse", "HEAD")
	a, tt := newHeadlessApp(false, "en")
	t.Cleanup(a.Close)
	a.WorktreeRoot = t.TempDir()
	repo := Repo{ID: "repo-200", Name: "sample", Path: root, BaseBranch: "main"}
	a.Repos = []Repo{repo}
	runner := make(flowRunner, 10)
	a.Runner = runner
	role := config.AgentRole{Provider: "codex", Name: "Example"}
	f := a.newFlow(repo, "Combine both changes", [4]config.AgentRole{role, role, role, role})
	f.Tasks = []config.FlowTask{{ID: "left", Title: "Add left", Role: role}, {ID: "right", Title: "Add right", Role: role}}
	a.startFlow(f, "build")
	next := func() flowTurn {
		t.Helper()
		frameUntil(t, tt, "runner "+f.State, func() bool { return len(runner) > 0 || f.Error != "" })
		if len(runner) == 0 {
			t.Fatal(f.State, f.Error)
		}
		return <-runner
	}
	finish := func(turn flowTurn) {
		turn.emit(agent.Event{Kind: agent.EventText, Text: "done\nCOVE_TASK_DONE"})
		turn.emit(agent.Event{Kind: agent.EventDone})
		tt.Frame()
	}
	write := func(dir, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "shared.txt"), []byte(text+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, value := range []string{"left", "right"} {
		turn := next()
		write(turn.req.WorktreePath, value)
		finish(turn)
	}
	a.integrateFlow(f)
	frameUntil(t, tt, "integration", func() bool { return f.State != "merging" })
	if f.State != "conflict" {
		t.Fatal(f.State, f.Error)
	}
	a.restoreFlows(config.Preferences{Flows: a.savedFlows()})
	f = a.flow.runs[0]
	a.showFlow(f)
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	waitFor := func(label string) {
		t.Helper()
		frameUntil(t, tt, label, func() bool { _, ok := tt.Find(label); return ok })
	}
	waitFor("shared.txt")
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "flow-conflict.png"), tt.Image())
	}
	if nodeState(f, flowReview) != "conflict" {
		t.Error("integration node hides conflict")
	}
	var opened string
	a.openEditorFileFunc = func(_ int, path string, _, _ int) { opened = path }
	click("Open in editor")
	if opened != a.flowCheckout(f, flowPlan).Path {
		t.Fatal("wrong manual worktree", opened)
	}
	click("shared.txt")
	click("Refresh status")
	waitFor("shared.txt")
	if f.State != "conflict" || len(runner) > 0 {
		t.Fatal("early refresh advanced integration")
	}
	target := a.flowCheckout(f, flowPlan).Path
	head := runSyntheticGit(t, target, "rev-parse", "HEAD")
	click("Assign to Codex")
	fix := next()
	if fix.req.WorktreePath != target || !strings.Contains(fix.req.Prompt, "shared.txt") {
		t.Fatal("incorrect resolver", fix.req)
	}
	interrupted := a.savedFlows()
	if interrupted[0].Phase != "resolve" {
		t.Fatal("lost resolution phase")
	}
	restarted, compact := newHeadlessApp(true, "zh-Hans")
	t.Cleanup(restarted.Close)
	restarted.Repos = []Repo{repo}
	for _, th := range a.Threads {
		if th.RepoID == repo.ID {
			restarted.Threads = append(restarted.Threads, &Thread{ID: th.ID, RepoID: repo.ID, WorktreePath: th.WorktreePath, Branch: th.Branch, Provider: th.Provider})
		}
	}
	restarted.restoreFlows(config.Preferences{Flows: interrupted})
	if restored := restarted.flow.runs[0]; restored.State != "conflict" || restored.Phase != "integrate" || flowRunning(restored) {
		t.Fatal("unattached resolution did not return to conflict")
	}
	restarted.showFlow(restarted.flow.runs[0])
	compact.Resize(880, 840)
	frameUntil(t, compact, "recovered merge", func() bool { _, ok := compact.Find("shared.txt"); return ok })
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "flow-conflict-compact.png"), compact.Image())
	}
	if _, ok := compact.Find(restarted.t("flow.manualResolve")); !ok {
		t.Fatal("manual resolution unavailable on restart")
	}
	write(target, "left right")
	runSyntheticGit(t, target, "add", "shared.txt")
	finish(fix)
	waitFor("Commit resolution and continue")
	if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
		savePNG(t, filepath.Join(dir, "flow-resolution.png"), tt.Image())
	}
	click("Commit resolution and continue")
	if f.State != "conflict" || runSyntheticGit(t, target, "rev-parse", "HEAD") != head || len(runner) > 0 {
		t.Fatal("implicit merge")
	}
	// Edits made while the confirmation is visible must require a fresh review.
	write(target, "updated")
	runSyntheticGit(t, target, "add", "shared.txt")
	click("Confirm · Commit resolution and continue")
	frameUntil(t, tt, "stale resolution", func() bool { return f.State != "merging" })
	waitFor("Commit resolution and continue")
	if f.State != "conflict" || runSyntheticGit(t, target, "rev-parse", "HEAD") != head || !tt.HasText(a.t("flow.resolutionChanged")) {
		t.Fatal("stale resolution did not request recheck", f.Error)
	}
	click("Commit resolution and continue")
	click("Confirm · Commit resolution and continue")
	test := next()
	if f.State != "test" || test.req.WorktreePath != target || !f.Tasks[0].Integrated || !f.Tasks[1].Integrated || runSyntheticGit(t, root, "rev-parse", "HEAD") != base {
		t.Fatalf("wrong continuation: %+v", f)
	}

	test.emit(agent.Event{Kind: agent.EventText, Text: "Toolchain unavailable\nCOVE_TEST_FAILED"})
	test.emit(agent.Event{Kind: agent.EventDone})
	tt.Frame()
	if f.State != "revise" || f.RepairOwner != "" {
		t.Fatal(f.State, f.RepairOwner)
	}
	reviewed := f.Reviewed
	click("Retest and review")
	click("Confirm · Retest and review")
	retest := next()
	if retest.req.ThreadID != test.req.ThreadID || f.Phase != "test" || f.Reviewed != reviewed {
		t.Fatal("did not retry unchanged integration test")
	}
	retest.emit(agent.Event{Kind: agent.EventText, Text: "COVE_PASS"})
	retest.emit(agent.Event{Kind: agent.EventDone})
	tt.Frame()
	review := next()
	review.emit(agent.Event{Kind: agent.EventText, Text: "Missing case\nCOVE_REVISE right"})
	review.emit(agent.Event{Kind: agent.EventDone})
	tt.Frame()
	repair := next()
	if _, ok := tt.Find("Retest and review"); ok || f.State != "fix" || f.RepairOwner != "right" || repair.req.WorktreePath != target || !strings.Contains(repair.req.Prompt, "Missing case") {
		t.Fatal("review findings must go through repair")
	}
	finish(repair)
	if f.State != "checkpoint" || len(runner) != 0 {
		t.Fatal("the previous resolution must not authorize this repair")
	}
}
