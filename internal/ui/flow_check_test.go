package coveui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"cove/internal/agent"
	"cove/internal/config"
)

// The subprocess only contacts the test's loopback recorder.
func TestFlowCheckProbe(t *testing.T) {
	url := os.Getenv("COVE_TEST_CHECK_URL")
	if !strings.HasPrefix(url, "http://127.0.0.1:") {
		return
	}
	resp, err := http.Get(url + "/" + os.Args[len(os.Args)-1])
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatal(strings.Repeat("x", 4200) + "probe failure")
	}
}

func TestFlowCheckChain(t *testing.T) {
	for _, tc := range []struct {
		name, fail string
		want       []string
	}{
		{"ordered", "", []string{"first", "second"}},
		{"short circuit", "first", []string{"first"}},
		{"later failure", "second", []string{"first", "second"}},
		{"legacy", "legacy", []string{"legacy"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := make(chan string, 8)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				name := strings.TrimPrefix(r.URL.Path, "/")
				calls <- name
				if name == tc.fail {
					w.WriteHeader(http.StatusBadRequest)
				}
			}))
			defer server.Close()
			t.Setenv("COVE_TEST_CHECK_URL", server.URL)
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			command := func(name string) string { return fmt.Sprintf("%q -test.run=^TestFlowCheckProbe$ -- %s", exe, name) }
			data := map[string]any{"check_command": command("legacy")}
			if tc.name != "legacy" {
				data["check_commands"] = []string{command("first"), command("second")}
			}
			raw, err := json.Marshal(data)
			if err != nil {
				t.Fatal(err)
			}
			f := new(config.Flow)
			if err := json.Unmarshal(raw, f); err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			runSyntheticGit(t, root, "init", "-b", "main")
			runSyntheticGit(t, root, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "--allow-empty", "-m", "seed")
			a, tt := newHeadlessApp(false, "en")
			defer a.Close()
			a.Repos = []Repo{{ID: "sample", Name: "sample", Path: root, BaseBranch: "main"}}
			runner := make(flowRunner, 2)
			a.Runner = runner
			f.ID, f.RepoID, f.State = "fixture", "sample", "verify"
			for i := range f.Roles {
				f.Roles[i].Provider = "codex"
			}
			a.flow.runs = []*config.Flow{f}
			th := &Thread{ID: "lead", RepoID: f.RepoID, WorktreePath: root, Branch: "main", Workspace: WorkspaceWorktree, Status: StatusReady}
			a.Threads = append(a.Threads, th)
			f.Steps[flowPlan].ThreadID = th.ID
			a.verifyFlow(f)
			frameUntil(t, tt, "checks", func() bool { return f.State != "checking" })
			var got []string
			for len(calls) > 0 {
				got = append(got, <-calls)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("checks %v, want %v (%s)", got, tc.want, f.Error)
			}
			if tc.fail == "" {
				if f.CheckedSHA == "" || f.Phase != "test" {
					t.Fatal(f.State, f.Error)
				}
				frameUntil(t, tt, "tester", func() bool { return len(runner) > 0 || f.Error != "" })
				if len(runner) == 0 {
					t.Fatal(f.State, f.Error)
				}
				turn := <-runner
				turn.emit(agent.Event{Kind: agent.EventText, Text: "blocked\nCOVE_BLOCKED"})
				turn.emit(agent.Event{Kind: agent.EventDone})
				tt.Frame()
				return
			}
			msg := a.flow.verifyErrors[f]
			if f.State != "revise" || !strings.Contains(msg, command(tc.fail)) || !strings.Contains(msg, "probe failure") || len(f.Error) > 4130 || !strings.Contains(a.flowPrompt(f, flowFix), "probe failure") {
				t.Fatal(f.State, len(msg), f.Error)
			}
		})
	}
}

func TestFlowTaskCheck(t *testing.T) {
	for _, scenario := range []string{"pass after repair", "repeat failure", "budget"} {
		t.Run(scenario, func(t *testing.T) {
			repair := scenario == "pass after repair"
			root := t.TempDir()
			runSyntheticGit(t, root, "init", "-b", "main")
			runSyntheticGit(t, root, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "--allow-empty", "-m", "seed")
			a, tt := newHeadlessApp(false, "en")
			defer a.Close()
			a.WorktreeRoot = t.TempDir()
			a.Repos = []Repo{{ID: "sample", Name: "sample", Path: root, BaseBranch: "main"}}
			runner := make(flowRunner, 4)
			a.Runner = runner
			role := config.AgentRole{Provider: "codex"}
			f := a.newFlow(a.Repos[0], "fixture", [4]config.AgentRole{role, role, role, role})
			if err := json.Unmarshal([]byte(`[{"id":"one","role":{"provider":"codex"},"title":"sample","check_command":"git hash-object 'expected file'"}]`), &f.Tasks); err != nil {
				t.Fatal(err)
			}
			a.startFlow(f, "build")
			next := func() flowTurn {
				frameUntil(t, tt, "dispatch", func() bool { return len(runner) > 0 || flowNeedsAction(f.State) })
				if len(runner) == 0 {
					t.Fatal(f.State, f.Error)
				}
				return <-runner
			}
			finish := func(turn flowTurn) {
				turn.emit(agent.Event{Kind: agent.EventText, Text: "result\nCOVE_TASK_DONE"})
				turn.emit(agent.Event{Kind: agent.EventDone})
				tt.Frame()
			}
			first := next()
			task := &f.Tasks[0]
			task.Step.Guidance = "obsolete guidance"
			task.Step.WorkerDiff = "obsolete changes"
			task.DiffStat = "obsolete stat"
			lead := a.flowCheckout(f, flowPlan).Path
			if scenario == "budget" {
				f.TokenBudget = 10
				first.emit(agent.Event{Kind: agent.EventUsage, Usage: &agent.UsageStats{TotalTokens: 10}})
				finish(first)
				frameUntil(t, tt, "budget", func() bool { return len(runner) > 0 || flowNeedsAction(f.State) })
				if f.State != "paused" || len(runner) > 0 || f.Tasks[0].Step.Done || f.Tasks[0].Step.CheckFailure == "" {
					t.Fatal(f.State, f.Error)
				}
				return
			}
			finish(first)
			fix := next()
			if task.Step.Guidance != "" || task.Step.WorkerDiff != "" || task.DiffStat != "" || strings.Contains(fix.req.Prompt, "obsolete guidance") {
				t.Fatal("failed check retained stale handoff")
			}
			if fix.req.WorktreePath != first.req.WorktreePath || fix.req.ThreadID != first.req.ThreadID || fix.req.WorktreePath == lead || !strings.Contains(fix.req.Prompt, "expected file") || f.Tasks[0].Step.Done || f.Tasks[0].Integrated {
				t.Fatal("wrong repair", fix.req.Prompt)
			}
			want := "failed"
			if repair {
				if err := os.WriteFile(filepath.Join(fix.req.WorktreePath, "expected file"), []byte("ok"), 0600); err != nil {
					t.Fatal(err)
				}
				want = "integrate"
			}
			finish(fix)
			frameUntil(t, tt, "recheck", func() bool { return len(runner) > 0 || flowNeedsAction(f.State) })
			if f.State != want || len(runner) > 0 || f.Tasks[0].Step.Done != repair || runSyntheticGit(t, lead, "status", "--porcelain") != "" {
				t.Fatal(f.State, f.Error)
			}
		})
	}
}
