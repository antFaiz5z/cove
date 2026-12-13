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

func TestFlowRecoverySingleTask(t *testing.T) {
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	runSyntheticGit(t, root, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "--allow-empty", "-m", "seed")
	a, tt := newHeadlessApp(false, "zh-Hans")
	defer a.Close()
	a.WorktreeRoot = t.TempDir()
	repo := Repo{ID: "repo-801", Name: "fixture", Path: root, BaseBranch: "main"}
	a.Repos = []Repo{repo}
	runner := make(flowRunner, 8)
	a.Runner = runner
	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(repo, "Sample task", [4]config.AgentRole{role, role, role, role})
	for _, id := range []string{"alpha", "beta", "gamma"} {
		f.Tasks = append(f.Tasks, config.FlowTask{ID: id, Title: "Sample " + id, Role: role})
	}
	f.Parallel = 3
	a.showFlow(f)
	a.startFlow(f, "build")
	frameUntil(t, tt, "workers", func() bool { return len(runner) == 3 })
	turns := map[string]flowTurn{}
	for range 3 {
		turn := <-runner
		for _, task := range f.Tasks {
			if task.Step.ThreadID == turn.req.ThreadID {
				turns[task.ID] = turn
			}
		}
	}
	first := turns["alpha"]
	file := filepath.Join(first.req.WorktreePath, "partial.txt")
	if err := os.WriteFile(file, []byte("saved"), 0600); err != nil {
		t.Fatal(err)
	}
	first.emit(agent.Event{Kind: agent.EventText, Text: "Partial result\nUnexpected service interruption"})
	first.emit(agent.Event{Kind: agent.EventDone})
	turns["beta"].emit(agent.Event{Kind: agent.EventText, Text: "Updated quota checks\nCOVE_TASK_DONE"})
	turns["beta"].emit(agent.Event{Kind: agent.EventDone})
	turns["gamma"].emit(agent.Event{Kind: agent.EventDone, Outcome: agent.TurnInterrupted, Text: "max_tokens"})
	tt.Frame()
	x, y, z := &f.Tasks[0].Step, &f.Tasks[1].Step, &f.Tasks[2].Step
	if x.Done || x.Hold == "" || !y.Done || z.Hold == "" || z.Problem != a.t("reply.turnTokenLimit") {
		t.Fatalf("unexpected recovery: %+v %+v %+v", x, y, z)
	}
	if !strings.Contains(first.req.Prompt, "COVE_TASK_DONE") || !tt.HasText(a.t("reply.turnTokenLimit")) {
		t.Fatal("missing completion contract or interruption reason")
	}
	for _, mode := range []int{1, 2} {
		a.ThemeMode = mode
		a.Sync()
		tt.Advance(350 * time.Millisecond)
		if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
			savePNG(t, filepath.Join(dir, []string{"", "recover-light.png", "recover-dark.png"}[mode]), tt.Image())
		}
	}
	if err := tt.Click(a.t("flow.retry") + " · alpha"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, tt, "only one retry", func() bool { return len(runner) > 0 })
	retry := <-runner
	if retry.req.ThreadID != first.req.ThreadID || retry.req.WorktreePath != first.req.WorktreePath || !strings.Contains(retry.req.Prompt, "Partial result") || len(runner) != 0 || !y.Done || z.Running || z.Hold == "" {
		t.Fatal("retry lost context or started other tasks")
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "saved" {
		t.Fatal("partial edits lost")
	}
	retry.emit(agent.Event{Kind: agent.EventError, Err: "Sample connection failed"})
	retry.emit(agent.Event{Kind: agent.EventDone, Outcome: agent.TurnFailed})
	tt.Frame()
	th := a.threadByID(retry.req.ThreadID)
	a.openFlowThread(th.ID)
	tt.Frame()
	tab := a.activeTab()
	tab.ComposerInput = "unsent note"
	a.retryLastPrompt(a.focusedPane(), tab, th)
	if !x.Running || tab.ComposerInput != "unsent note" || z.Running {
		t.Fatal("chat retry bypassed orchestration")
	}
	frameUntil(t, tt, "chat retry", func() bool { return len(runner) > 0 })
	retry = <-runner
	retry.emit(agent.Event{Kind: agent.EventText, Text: "Finished\nCOVE_TASK_DONE"})
	retry.emit(agent.Event{Kind: agent.EventDone})
	tt.Frame()
	if !x.Done || f.State == "integrate" || z.Hold == "" || len(runner) > 0 {
		t.Fatal("advanced past held sibling")
	}
}

func TestFlowRecoveryMissingCompletion(t *testing.T) {
	for _, phase := range []string{"build", "fix", "plan"} {
		for _, reply := range []string{"", "partial", "COVE_TASK_DONE\n⚠ Service unavailable", "⚠ Sample quota exhausted"} {
			a, _ := newHeadlessApp(false, "en")
			th := a.Threads[0]
			f := a.newFlow(a.Repos[0], "Sample", [4]config.AgentRole{})
			f.State, f.Phase = phase, phase
			i := map[string]int{"build": flowFront, "fix": flowFix, "plan": flowPlan}[phase]
			f.Steps[flowBack].Done = true
			f.Steps[i] = config.FlowStep{Running: true, ThreadID: th.ID}
			msg := &Message{Text: reply}
			th.runningMessage = msg
			a.applyAgentEvent(th, msg, agent.Event{Kind: agent.EventDone}, nil, false)
			if f.Steps[i].Done || f.State != "paused" || f.Error == "" || f.Phase != phase {
				t.Errorf("unexpected %s transition to %s %s for %q", phase, f.Phase, f.State, reply)
			}
			a.Close()
		}
	}
}

func TestFlowRecoveryVerdict(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	f := a.newFlow(a.Repos[0], "Sample", [4]config.AgentRole{})
	f.Phase = "review"
	for reply, want := range map[string]string{
		"COVE_REVISE front back\nSeveral findings\nCOVE_REVISE front back": "revise",
		"COVE_REVISE front back\nCOVE_PASS":                                "failed",
		"COVE_REVISE front\nCOVE_REVISE back":                              "failed",
		"COVE_REVISE front unknown":                                        "failed",
	} {
		f.State = "review"
		a.finishQuality(f, flowReview, &Message{Text: reply})
		if f.State != want || f.RepairOwner != "" {
			t.Errorf("unexpected %s %q for %q", f.State, f.RepairOwner, reply)
		}
	}
}

func TestFlowRecoveryBeforeCheckout(t *testing.T) {
	for _, action := range []string{"retry", "advice"} {
		t.Run(action, func(t *testing.T) {
			root := t.TempDir()
			runSyntheticGit(t, root, "init", "-b", "main")
			runSyntheticGit(t, root, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "--allow-empty", "-m", "seed")
			a, tt := newHeadlessApp(false, "en")
			defer a.Close()
			a.WorktreeRoot = t.TempDir()
			repo := Repo{ID: "repo-900", Name: "fixture", Path: root, BaseBranch: "main"}
			a.Repos = []Repo{repo}
			runner := make(flowRunner, 4)
			a.Runner = runner
			role := config.AgentRole{Provider: "codex"}
			f := a.newFlow(repo, "Sample task", [4]config.AgentRole{role, role, role, role})
			f.State, f.Phase = "paused", "build"
			f.Steps[flowFront].Hold = "paused"
			f.Steps[flowBack].Hold = "failed"
			f.Steps[flowBack].Problem = "Sample failure"
			if action == "advice" {
				f.Steps[flowFront].Help = "Sample question"
				f.Advice = "Sample answer"
				a.resolveAssistance(f, true)
			} else {
				a.resumeWorker(f, flowFront)
			}
			frameUntil(t, tt, "first checkout", func() bool { return len(runner) > 0 })
			turn := <-runner
			if f.Steps[flowBack].Hold != "failed" || f.Steps[flowBack].Running || f.Steps[flowBack].ThreadID != "" || turn.req.ThreadID != f.Steps[flowFront].ThreadID {
				t.Fatal("retry started another interrupted task")
			}
			turn.emit(agent.Event{Kind: agent.EventDone, Outcome: agent.TurnCancelled})
			tt.Frame()
		})
	}
}

func TestFlowRecoveryStage(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	for phase, node := range map[string]int{"plan": flowPlan, "split": flowPlan, "test": flowReview, "review": flowReview, "fix": flowReview} {
		f := &config.Flow{Phase: phase, State: "failed", BaseSHA: "sample"}
		if nodeState(f, node) != "failed" {
			t.Errorf("failed %s appears as %s", phase, nodeState(f, node))
		}
	}
}

func TestFlowWorkerCompletion(t *testing.T) {
	root := t.TempDir()
	runSyntheticGit(t, root, "init", "-b", "main")
	runSyntheticGit(t, root, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "--allow-empty", "-m", "seed")
	a, tt := newHeadlessApp(false, "en")
	defer a.Close()
	a.WorktreeRoot = t.TempDir()
	repo := Repo{ID: "repo-801", Name: "fixture", Path: root, BaseBranch: "main"}
	a.Repos = []Repo{repo}
	role := config.AgentRole{Provider: "codex"}
	f := a.newFlow(repo, "Sample task", [4]config.AgentRole{role, role, role, role})
	cases := []struct {
		id, reply  string
		tool, done bool
	}{
		{"tool", "", true, true},
		{"conflict", "COVE_BLOCKED", true, false},
		{"fallback", "Report\nCOVE_TASK_DONE", false, true},
		{"suffix", "Report\n**COVE_TASK_DONE**。\nThanks!\n\n", false, true},
		{"inline", "Mention COVE_TASK_DONE.", false, false},
		{"stale", "Report\nCOVE_TASK_DONE\na\nb\nc", false, false},
	}
	runner := make(flowRunner, len(cases))
	a.Runner = runner
	for _, tc := range cases {
		f.Tasks = append(f.Tasks, config.FlowTask{ID: tc.id, Title: tc.id, Role: role})
	}
	f.Parallel = len(cases)
	a.showFlow(f)
	a.startFlow(f, "build")
	for range cases {
		frameUntil(t, tt, "worker", func() bool { return len(runner) > 0 })
		turn := <-runner
		for i, tc := range cases {
			if f.Tasks[i].Step.ThreadID != turn.req.ThreadID {
				continue
			}
			if tc.tool {
				turn.emit(agent.Event{Kind: agent.EventFlowTool, ToolID: "finish_task", Text: `{"summary":"Sample result","changed_files":["sample.go"],"verification_notes":"Synthetic check"}`})
			}
			if tc.reply != "" {
				turn.emit(agent.Event{Kind: agent.EventText, Text: tc.reply})
			}
			turn.emit(agent.Event{Kind: agent.EventDone})
			tt.Frame()
			if step := f.Tasks[i].Step; step.Done != tc.done || !tc.done && step.Hold == "" {
				t.Errorf("%s: %+v", tc.id, step)
			}
			break
		}
	}
	prompt := a.flowPrompt(f, flowTest)
	for _, want := range []string{"Sample result", "sample.go", "Synthetic check"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("missing handoff %q", want)
		}
	}
}
