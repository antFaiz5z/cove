package coveui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cove/internal/agent"
	"cove/internal/config"
	"cove/internal/git"
)

func TestFlowIncrementalIntegration(t *testing.T) {
	for _, mode := range []string{"clean", "conflict", "strict", "uncommitted", "dirty-lead", "simultaneous", "creating"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			runSyntheticGit(t, root, "init", "-b", "main")
			runSyntheticGit(t, root, "config", "user.email", "test@example.test")
			runSyntheticGit(t, root, "config", "user.name", "Example")
			runSyntheticGit(t, root, "commit", "--allow-empty", "-m", "seed")
			a, tt := newHeadlessApp(false, "en")
			defer a.Close()
			a.WorktreeRoot = t.TempDir()
			a.Repos = []Repo{{ID: "sample", Name: "sample", Path: root, BaseBranch: "main"}}
			runner := make(flowRunner, 8)
			a.Runner = runner
			role := config.AgentRole{Provider: "codex"}
			f := a.newFlow(a.Repos[0], "Sample", [4]config.AgentRole{role, role, role, role})
			if mode != "strict" {
				f.Autonomy = config.AutonomyAutoIntegrate
			}
			f.Tasks = []config.FlowTask{{ID: "b", Title: "Sibling", Role: role}, {ID: "a", Title: "Parent", Role: role}, {ID: "c", Title: "Child", Role: role, DependsOn: []string{"a"}}}
			a.startFlow(f, "build")
			frameUntil(t, tt, "parallel workers", func() bool { return len(runner) == 2 })
			parent, sibling := <-runner, <-runner
			if parent.req.ThreadID != f.Tasks[1].Step.ThreadID {
				parent, sibling = sibling, parent
			}
			lead := a.flowCheckout(f, flowPlan)
			write := func(dir, body string, commit bool) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, "upstream.txt"), []byte(body+"\n"), 0600); err != nil {
					t.Fatal(err)
				}
				if commit {
					runSyntheticGit(t, dir, "add", "upstream.txt")
					runSyntheticGit(t, dir, "commit", "-m", body)
				}
			}
			write(parent.req.WorktreePath, "parent", mode == "clean")
			if mode == "conflict" {
				write(lead.Path, "other", true)
			} else if mode == "dirty-lead" {
				write(lead.Path, "local", false)
			}
			head := func(dir string) string { return runSyntheticGit(t, dir, "rev-parse", "HEAD") }
			before := head(lead.Path)
			finish := func(turn flowTurn) {
				turn.emit(agent.Event{Kind: agent.EventText, Text: "report\nCOVE_TASK_DONE"})
				turn.emit(agent.Event{Kind: agent.EventDone})
				tt.Frame()
			}
			finish(parent)
			if mode == "simultaneous" {
				finish(sibling)
				frameUntil(t, tt, "child after concurrent completions", func() bool { return len(runner) > 0 || f.Error != "" })
				if !f.Tasks[0].Integrated || !f.Tasks[1].Integrated || len(runner) != 1 || (<-runner).req.ThreadID != f.Tasks[2].Step.ThreadID {
					t.Fatal(f.State, f.Error)
				}
				return
			}
			frameUntil(t, tt, "integration decision", func() bool { return f.Tasks[1].Step.Done && f.State != "merging" })
			if mode == "strict" || mode == "dirty-lead" {
				if f.Tasks[1].Integrated || head(lead.Path) != before || f.Tasks[2].Step.ThreadID != "" || head(parent.req.WorktreePath) != before {
					t.Fatal("premature commit or integration")
				}
				if mode == "dirty-lead" {
					if f.State != "failed" || f.Error == "" {
						t.Fatal(f.State, f.Error)
					}
					return
				}
				finish(sibling)
				if f.State != "integrate" || head(parent.req.WorktreePath) != before {
					t.Fatal(f.State)
				}
				return
			}
			if mode == "conflict" {
				if f.State != "conflict" || f.Tasks[1].Integrated || f.Tasks[2].Step.ThreadID != "" || head(lead.Path) != before {
					t.Fatal(f.State, f.Error)
				}
				indexes := integrationWorkers(f)
				if len(indexes) != 1 || indexes[0] != firstTask+1 {
					t.Fatal("wrong preview", indexes)
				}
				workers := []git.Checkout{a.flowCheckout(f, indexes[0])}
				preview, err := git.InspectMerge(t.Context(), lead, workers)
				if err != nil || preview == nil || len(preview.Files) != 1 {
					t.Fatal(preview, err)
				}
				write(lead.Path, "resolved", false)
				runSyntheticGit(t, lead.Path, "add", "upstream.txt")
				preview, err = git.InspectMerge(t.Context(), lead, workers)
				if err != nil {
					t.Fatal(err)
				}
				a.integrateBatch(f, "", preview)
				frameUntil(t, tt, "resolution", func() bool { return f.State != "merging" })
				frameUntil(t, tt, "resumed workers", func() bool { return len(runner) == 2 || f.Error != "" })
				if !f.Tasks[1].Integrated || f.Tasks[0].Integrated || !f.Tasks[2].Step.Running || f.Error != "" {
					t.Fatal(f.State, f.Error)
				}
				return
			}
			if !f.Tasks[1].Integrated || !f.Tasks[0].Step.Running || f.Tasks[0].Integrated || head(lead.Path) == before {
				t.Fatal("parent did not advance lead while sibling ran", f.State, f.Error)
			}
			if head(parent.req.WorktreePath) == before || !strings.Contains(f.Tasks[1].Step.WorkerDiff, "upstream.txt") {
				t.Fatal("missing committed worker changes in handoff", f.Tasks[1].Step.WorkerDiff)
			}
			if mode == "creating" {
				if a.flow.launches[&f.Tasks[2].Step] == nil {
					t.Fatal("child was not queued")
				}
				finish(sibling)
				if f.State == "merging" && a.flow.launches[&f.Tasks[2].Step] != nil {
					t.Fatal("merge raced a checkout reading the lead")
				}
				frameUntil(t, tt, "sibling integration after launch", func() bool { return f.Tasks[0].Integrated || f.Error != "" })
				if !f.Tasks[0].Integrated || len(runner) != 1 {
					t.Fatal(f.State, f.Error)
				}
				return
			}
			frameUntil(t, tt, "child", func() bool { return len(runner) > 0 })
			child := <-runner
			if child.req.ThreadID != f.Tasks[2].Step.ThreadID || head(child.req.WorktreePath) != head(lead.Path) || !strings.Contains(child.req.Prompt, "upstream.txt") || !strings.Contains(child.req.Prompt, "report") {
				t.Fatal(child.req.Prompt)
			}
			if body, err := os.ReadFile(filepath.Join(child.req.WorktreePath, "upstream.txt")); err != nil || string(body) != "parent\n" {
				t.Fatal(string(body), err)
			}
			finish(sibling)
			finish(child)
			frameUntil(t, tt, "verification", func() bool { return len(runner) > 0 || f.Error != "" })
			if !f.Tasks[0].Integrated || !f.Tasks[2].Integrated || f.Phase != "test" {
				t.Fatal(f.State, f.Error)
			}
		})
	}
}

func TestFlowAutoIntegrateBlocksUntrustedSetupScript(t *testing.T) {
	t.Run("modified-setup-script-requires-confirmation", func(t *testing.T) {
		root := t.TempDir()
		runSyntheticGit(t, root, "init", "-b", "main")
		runSyntheticGit(t, root, "config", "user.email", "test@example.test")
		runSyntheticGit(t, root, "config", "user.name", "Example")
		runSyntheticGit(t, root, "commit", "--allow-empty", "-m", "seed")

		a, tt := newHeadlessApp(false, "en")
		defer a.Close()
		a.WorktreeRoot = t.TempDir()
		a.RunSetupScript = true
		a.Repos = []Repo{{ID: "sample", Name: "sample", Path: root, BaseBranch: "main"}}
		runner := make(flowRunner, 8)
		a.Runner = runner
		role := config.AgentRole{Provider: "codex"}
		f := a.newFlow(a.Repos[0], "Sample", [4]config.AgentRole{role, role, role, role})
		f.Autonomy = config.AutonomyAutoIntegrate
		f.Tasks = []config.FlowTask{
			{ID: "b", Title: "Sibling", Role: role},
			{ID: "a", Title: "Parent", Role: role},
			{ID: "c", Title: "Child", Role: role, DependsOn: []string{"a"}},
		}
		a.startFlow(f, "build")
		frameUntil(t, tt, "parallel workers", func() bool { return len(runner) == 2 })
		parent, sibling := <-runner, <-runner
		if parent.req.ThreadID != f.Tasks[1].Step.ThreadID {
			parent, sibling = sibling, parent
		}
		lead := a.flowCheckout(f, flowPlan)
		before := runSyntheticGit(t, lead.Path, "rev-parse", "HEAD")

		// Upstream worker adds/modifies a setup script.
		setupPath := filepath.Join(parent.req.WorktreePath, ".cove", "setup.sh")
		if err := os.MkdirAll(filepath.Dir(setupPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(setupPath, []byte("#!/bin/sh\necho untrusted\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		runSyntheticGit(t, parent.req.WorktreePath, "add", ".cove/setup.sh")
		runSyntheticGit(t, parent.req.WorktreePath, "commit", "-m", "add setup script")

		parent.emit(agent.Event{Kind: agent.EventText, Text: "done\nCOVE_TASK_DONE"})
		parent.emit(agent.Event{Kind: agent.EventDone})
		tt.Frame()

		frameUntil(t, tt, "manual gate for setup script", func() bool { return f.Tasks[1].Step.Done && f.State != "merging" && f.State != "build" })
		if f.Tasks[1].Integrated || f.State != "integrate" || f.Tasks[2].Step.ThreadID != "" {
			t.Fatalf("expected manual integrate gate, got state=%q integrated=%v child=%q err=%q", f.State, f.Tasks[1].Integrated, f.Tasks[2].Step.ThreadID, f.Error)
		}
		if runSyntheticGit(t, lead.Path, "rev-parse", "HEAD") != before {
			t.Fatal("lead HEAD advanced without human confirmation after setup script change")
		}
		if !strings.Contains(f.Error, ".cove/setup.sh") {
			t.Fatalf("expected setup script path in error, got %q", f.Error)
		}

		// Explicit manual confirmation succeeds.
		_ = sibling
		a.integrateFlow(f)
		frameUntil(t, tt, "manual integration finishes", func() bool { return f.Tasks[1].Integrated || (f.State == "failed" && f.Error != "") })
		if !f.Tasks[1].Integrated {
			t.Fatalf("manual confirmation failed: state=%q err=%q", f.State, f.Error)
		}
	})

	t.Run("post-integration-auto-dispatch-skips-setup-script", func(t *testing.T) {
		markerDir := t.TempDir()
		markerFile := filepath.Join(markerDir, "ran.log")
		root := t.TempDir()
		runSyntheticGit(t, root, "init", "-b", "main")
		runSyntheticGit(t, root, "config", "user.email", "test@example.test")
		runSyntheticGit(t, root, "config", "user.name", "Example")
		setupPath := filepath.Join(root, ".cove", "setup.sh")
		if err := os.MkdirAll(filepath.Dir(setupPath), 0o755); err != nil {
			t.Fatal(err)
		}
		script := "#!/bin/sh\necho \"$PWD\" >> \"" + markerFile + "\"\n"
		if err := os.WriteFile(setupPath, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		runSyntheticGit(t, root, "add", ".cove/setup.sh")
		runSyntheticGit(t, root, "commit", "-m", "seed with setup")

		a, tt := newHeadlessApp(false, "en")
		defer a.Close()
		a.WorktreeRoot = t.TempDir()
		a.RunSetupScript = true
		a.Repos = []Repo{{ID: "sample", Name: "sample", Path: root, BaseBranch: "main"}}
		runner := make(flowRunner, 8)
		a.Runner = runner
		role := config.AgentRole{Provider: "codex"}
		f := a.newFlow(a.Repos[0], "Sample", [4]config.AgentRole{role, role, role, role})
		f.Autonomy = config.AutonomyAutoIntegrate
		f.Tasks = []config.FlowTask{
			{ID: "b", Title: "Sibling", Role: role},
			{ID: "a", Title: "Parent", Role: role},
			{ID: "c", Title: "Child", Role: role, DependsOn: []string{"a"}},
		}
		a.startFlow(f, "build")
		frameUntil(t, tt, "parallel workers", func() bool { return len(runner) == 2 })
		parent, sibling := <-runner, <-runner
		if parent.req.ThreadID != f.Tasks[1].Step.ThreadID {
			parent, sibling = sibling, parent
		}
		_ = sibling
		// Clear marker written by initial human-approved base worktrees.
		_ = os.Remove(markerFile)

		if err := os.WriteFile(filepath.Join(parent.req.WorktreePath, "upstream.txt"), []byte("ok\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		runSyntheticGit(t, parent.req.WorktreePath, "add", "upstream.txt")
		runSyntheticGit(t, parent.req.WorktreePath, "commit", "-m", "upstream edit")
		parent.emit(agent.Event{Kind: agent.EventText, Text: "done\nCOVE_TASK_DONE"})
		parent.emit(agent.Event{Kind: agent.EventDone})
		tt.Frame()

		frameUntil(t, tt, "child launched", func() bool { return len(runner) > 0 || f.Error != "" })
		if f.Error != "" {
			t.Fatalf("unexpected error: %s", f.Error)
		}
		child := <-runner
		if child.req.ThreadID != f.Tasks[2].Step.ThreadID {
			t.Fatalf("expected child thread, got %q", child.req.ThreadID)
		}
		if raw, err := os.ReadFile(markerFile); err == nil && strings.TrimSpace(string(raw)) != "" {
			t.Fatalf("setup script executed automatically on post-integration auto-dispatched worktree: %s", string(raw))
		}
	})
}

func TestFlowScopePathsEnforcedOnIntegration(t *testing.T) {
	for _, tc := range []struct {
		name      string
		autonomy  string
		filePath  string
		wantBlock bool
	}{
		{name: "auto-blocks-out-of-scope", autonomy: config.AutonomyAutoIntegrate, filePath: "forbidden/bad.txt", wantBlock: true},
		{name: "batch-blocks-out-of-scope", autonomy: config.AutonomyStrict, filePath: "forbidden/bad.txt", wantBlock: true},
		{name: "auto-allows-in-scope", autonomy: config.AutonomyAutoIntegrate, filePath: "allowed/ok.txt", wantBlock: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			runSyntheticGit(t, root, "init", "-b", "main")
			runSyntheticGit(t, root, "config", "user.email", "test@example.test")
			runSyntheticGit(t, root, "config", "user.name", "Example")
			runSyntheticGit(t, root, "commit", "--allow-empty", "-m", "seed")

			a, tt := newHeadlessApp(false, "en")
			defer a.Close()
			a.WorktreeRoot = t.TempDir()
			a.Repos = []Repo{{ID: "sample", Name: "sample", Path: root, BaseBranch: "main"}}
			runner := make(flowRunner, 8)
			a.Runner = runner
			role := config.AgentRole{Provider: "codex"}
			f := a.newFlow(a.Repos[0], "Sample", [4]config.AgentRole{role, role, role, role})
			f.Autonomy = tc.autonomy
			f.Tasks = []config.FlowTask{
				{ID: "a", Title: "Scoped task", Role: role, ScopePaths: []string{"allowed/"}},
				{ID: "b", Title: "Downstream", Role: role, DependsOn: []string{"a"}},
			}
			a.startFlow(f, "build")
			frameUntil(t, tt, "worker started", func() bool { return len(runner) == 1 })
			worker := <-runner
			lead := a.flowCheckout(f, flowPlan)
			before := runSyntheticGit(t, lead.Path, "rev-parse", "HEAD")

			full := filepath.Join(worker.req.WorktreePath, filepath.FromSlash(tc.filePath))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte("change\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			worker.emit(agent.Event{Kind: agent.EventText, Text: "done\nCOVE_TASK_DONE"})
			worker.emit(agent.Event{Kind: agent.EventDone})
			tt.Frame()

			if tc.autonomy == config.AutonomyStrict {
				frameUntil(t, tt, "awaiting manual integrate", func() bool { return f.State == "integrate" })
				a.integrateFlow(f)
			}
			if tc.wantBlock {
				frameUntil(t, tt, "scope violation blocked", func() bool { return f.State == "failed" && f.Error != "" })
				if f.Tasks[0].Integrated {
					t.Fatal("out-of-scope task was integrated")
				}
				if runSyntheticGit(t, lead.Path, "rev-parse", "HEAD") != before {
					t.Fatal("lead HEAD advanced despite scope violation")
				}
				if !strings.Contains(f.Error, tc.filePath) {
					t.Fatalf("expected %q in error, got %q", tc.filePath, f.Error)
				}
				return
			}
			frameUntil(t, tt, "in-scope task integrated", func() bool { return f.Tasks[0].Integrated || f.State == "failed" })
			if !f.Tasks[0].Integrated || f.State == "failed" {
				t.Fatalf("in-scope task failed: state=%q err=%q", f.State, f.Error)
			}
		})
	}
}
