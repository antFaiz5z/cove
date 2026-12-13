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
