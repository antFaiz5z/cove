package coveui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cove/internal/config"
)

func TestFlowCleanup(t *testing.T) {
	for _, locale := range []string{"en", "zh-Hans"} {
		t.Run(locale, func(t *testing.T) {
			root := t.TempDir()
			runSyntheticGit(t, root, "init", "-b", "main")
			runSyntheticGit(t, root, "commit", "--allow-empty", "-m", "seed")
			a, tt := newHeadlessApp(locale != "en", locale)
			defer a.Close()
			if locale != "en" {
				tt.Resize(880, 580)
			}
			repo := Repo{ID: "repo-test", Path: root, Name: "example", BaseBranch: "main"}
			a.Repos = []Repo{repo}
			f := a.newFlow(repo, "Example", [4]config.AgentRole{})
			f.Base = "main"
			f.Tasks = []config.FlowTask{{ID: "docs", Title: "Write docs"}, {ID: "code", Title: "Add command"}, {ID: "check", Title: "Check command"}}
			add := func(i int) *Thread {
				slug := stepSlug(f, i)
				path := filepath.Join(t.TempDir(), slug)
				branch := "task/" + slug
				runSyntheticGit(t, root, "worktree", "add", "-b", branch, path, "HEAD")
				th := &Thread{ID: "thread-" + slug, RepoID: repo.ID, Workspace: WorkspaceWorktree, WorktreePath: path, Branch: branch, BaseBranch: "main", Status: StatusReady}
				a.Threads = append(a.Threads, th)
				stepAt(f, i).ThreadID = th.ID
				stepAt(f, i).Done = true
				return th
			}
			plan, clean, pending, dirty := add(flowPlan), add(firstTask), add(firstTask+1), add(firstTask+2)
			review := &Thread{ID: "review", RepoID: repo.ID, Workspace: WorkspaceWorktree, WorktreePath: plan.WorktreePath, Branch: plan.Branch, Status: StatusReady}
			a.Threads = append(a.Threads, review)
			f.Steps[flowReview].ThreadID = review.ID
			runSyntheticGit(t, pending.WorktreePath, "commit", "--allow-empty", "-m", "not merged")
			if err := os.WriteFile(filepath.Join(dirty.WorktreePath, "draft"), []byte("local"), 0600); err != nil {
				t.Fatal(err)
			}
			f.State = "merged"
			f.Steps[flowReview].Done = true
			a.showFlow(f)
			tt.Frame()
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			open := func() {
				t.Helper()
				click(a.t("flow.cleanupAll"))
				frameUntil(t, tt, "cleanup preview", func() bool { return tt.HasText(a.t("flow.cleanupSelected")) })
				tt.Advance(300 * time.Millisecond)
			}
			open()
			if dir := os.Getenv("COVE_SCREENSHOT_DIR"); dir != "" {
				savePNG(t, filepath.Join(dir, "cleanup-"+locale+".png"), tt.Image())
			}
			click(a.t("rename.cancel"))
			if _, err := os.Stat(clean.WorktreePath); err != nil {
				t.Fatal("preview removed checkout")
			}
			tt.Advance(300 * time.Millisecond)
			open()
			if locale == "en" {
				click(pending.Branch)
			}
			click(a.t("flow.cleanupSelected"))
			frameUntil(t, tt, "cleanup finished", func() bool {
				return a.threadByID(clean.ID) == nil && a.threadByID(plan.ID) == nil && len(a.removingWorktrees) == 0 && tt.HasText(a.t("menu.close"))
			})
			if a.threadByID(review.ID) != nil || a.threadByID(dirty.ID) == nil || f.State != "merged" || a.flow.selected != f {
				t.Fatal("lost flow, left shared session or removed dirty worktree")
			}
			branches := runSyntheticGit(t, root, "branch", "--format=%(refname:short)")
			for _, th := range []*Thread{plan, clean} {
				if _, err := os.Stat(th.WorktreePath); !os.IsNotExist(err) || strings.Contains(branches, th.Branch) {
					t.Fatal("failed to clean up", th.Branch, branches)
				}
			}
			if !strings.Contains(branches, pending.Branch) || !strings.Contains(branches, dirty.Branch) || !strings.Contains(branches, "main") {
				t.Fatal("lost protected branch", branches)
			}
			if _, err := os.Stat(pending.WorktreePath); os.IsNotExist(err) != (locale == "en") {
				t.Fatal("unmerged checkout selection not respected", err)
			}
			if data, err := os.ReadFile(filepath.Join(dirty.WorktreePath, "draft")); err != nil || string(data) != "local" {
				t.Fatal("lost local changes")
			}
		})
	}
}

func TestFlowCleanupScope(t *testing.T) {
	a, _ := newHeadlessApp(false, "en")
	defer a.Close()
	repo := Repo{ID: "example", Path: t.TempDir(), BaseBranch: "main"}
	a.Repos = []Repo{repo}
	f := a.newFlow(repo, "scope", [4]config.AgentRole{})
	for _, state := range []string{"accept", "merge", "ciWait", "queued", "build", "paused", "failed", "review", "conflict"} {
		f.State = state
		if cleanupAllowed(f) {
			t.Errorf("cleanup allowed in %s", state)
		}
	}
	f.State = "cancelled"
	th := &Thread{ID: "owned", RepoID: repo.ID, WorktreePath: filepath.Join(repo.Path, stepSlug(f, flowPlan)), Branch: "task/" + stepSlug(f, flowPlan), Workspace: WorkspaceWorktree}
	a.Threads = append(a.Threads, th)
	f.Steps[flowPlan].ThreadID = th.ID
	f.Source = th.ID
	if len(a.flowWorktrees(f)) != 0 {
		t.Fatal("included source chat")
	}
	f.Source = ""
	other := a.newFlow(repo, "other", [4]config.AgentRole{})
	other.PastThreads = []string{th.ID}
	if len(a.flowWorktrees(f)) != 0 {
		t.Fatal("included session owned by another run")
	}
	other.PastThreads = nil
	th.Queue = []QueuedMessage{{}}
	if rows := a.flowWorktrees(f); len(rows) != 1 || rows[0].status == "" {
		t.Fatal("allowed queued session")
	}
	th.Queue = nil
	released := make(chan struct{})
	th.sessionRelease = released
	if rows := a.flowWorktrees(f); len(rows) != 1 || rows[0].status == "" {
		t.Fatal("allowed a stopped session still writing")
	}
	close(released)
	sibling := &Thread{ID: "ordinary", RepoID: repo.ID, Workspace: WorkspaceWorktree, Branch: th.Branch, WorktreePath: th.WorktreePath}
	a.Threads = append(a.Threads, sibling)
	if rows := a.flowWorktrees(f); len(rows) != 1 || rows[0].status == "" {
		t.Fatal("allowed unrelated sibling")
	}
	f.PastThreads = []string{sibling.ID}
	if rows := a.flowWorktrees(f); len(rows) != 1 || rows[0].status != "" {
		t.Fatal("did not deduplicate previous handoff")
	}
	th.Branch = "task/unrelated"
	sibling.Branch = th.Branch
	if len(a.flowWorktrees(f)) != 0 {
		t.Fatal("included user branch")
	}
}
