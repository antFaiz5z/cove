package git

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRemoveInspectedWorktree(t *testing.T) {
	ctx := context.Background()
	root := initSyntheticRepo(t)
	branch, path, _, err := CreateWorktree(ctx, root, filepath.Join(t.TempDir(), "worker"), "task/sample", "main", false)
	if err != nil {
		t.Fatal(err)
	}
	inspect := func() WorktreeRemoval {
		t.Helper()
		state, err := InspectWorktreeRemoval(ctx, root, path, "main")
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	rejected := func(expected WorktreeRemoval) {
		t.Helper()
		if _, err := RemoveInspectedWorktree(ctx, root, path, "main", expected); err == nil {
			t.Fatal("removed changed worktree")
		}
		if _, err := os.Stat(path); err != nil || !branchExists(ctx, root, branch) {
			t.Fatal("lost worktree or branch")
		}
	}
	run := func(args ...string) {
		t.Helper()
		if _, err := runGit(ctx, path, args...); err != nil {
			t.Fatal(err)
		}
	}
	before := inspect()
	run("switch", "-c", "other")
	rejected(before)
	run("switch", branch)
	run("commit", "--allow-empty", "-m", "one")
	before = inspect()
	run("commit", "--allow-empty", "-m", "two")
	rejected(before)
	before = inspect()
	if err := os.WriteFile(filepath.Join(path, "local"), []byte("draft"), 0600); err != nil {
		t.Fatal(err)
	}
	rejected(before)
}
