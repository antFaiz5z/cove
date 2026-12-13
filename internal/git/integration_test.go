package git

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestIntegrateWorktrees(t *testing.T) {
	ctx := t.Context()
	root := initSyntheticRepo(t)
	t.Setenv("GIT_AUTHOR_NAME", "Example")
	t.Setenv("GIT_COMMITTER_NAME", "Example")
	t.Setenv("GIT_AUTHOR_EMAIL", "dev@example.test")
	t.Setenv("GIT_COMMITTER_EMAIL", "dev@example.test")
	create := func(branch string) Checkout {
		b, p, _, err := CreateWorktree(ctx, root, filepath.Join(t.TempDir(), "tree"), branch, "main", false)
		if err != nil {
			t.Fatal(err)
		}
		return Checkout{Path: p, Branch: b}
	}
	target, one, two := create("integration"), create("task-one"), create("task-two")
	base := Checkout{Path: root, Branch: "main"}
	for _, wt := range []Checkout{one, two} {
		if err := os.WriteFile(filepath.Join(wt.Path, wt.Branch), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	wrong := two
	wrong.Branch = "other"
	if err := Integrate(ctx, target, []Checkout{one, wrong}); err == nil {
		t.Fatal("accepted swapped checkout")
	}
	if HeadSHA(ctx, one.Path) != HeadSHA(ctx, root) {
		t.Fatal("committed before preflight")
	}
	if err := Integrate(ctx, target, []Checkout{one, two}); err != nil {
		t.Fatal(err)
	}
	for _, wt := range []Checkout{one, two} {
		if _, err := os.Stat(filepath.Join(target.Path, wt.Branch)); err != nil {
			t.Fatal(err)
		}
	}
	rev := HeadSHA(ctx, target.Path)
	if err := FastForward(ctx, base, target, rev); err == nil {
		t.Fatal("dirty target accepted")
	}
	if err := os.Remove(filepath.Join(root, ".env")); err != nil {
		t.Fatal(err)
	}
	if err := FastForward(ctx, base, target, "incorrect"); err == nil {
		t.Fatal("unreviewed head accepted")
	}
	if err := FastForward(ctx, base, target, rev); err != nil || HeadSHA(ctx, root) != rev {
		t.Fatalf("fast forward: %v", err)
	}
}

// A stale selection must never silently fall back to the current branch.
func TestFlowBaseRequiresExactLocalBranch(t *testing.T) {
	root := initSyntheticRepo(t)
	if _, err := BranchHead(t.Context(), root, "missing"); err == nil {
		t.Fatal("missing branch accepted")
	}
	head, err := BranchHead(t.Context(), root, "main")
	if err != nil || head != HeadSHA(t.Context(), root) {
		t.Fatalf("wrong base %q %v", head, err)
	}
}

func TestFastForwardBranch(t *testing.T) {
	ctx := t.Context()
	root := initSyntheticRepo(t)
	main := HeadSHA(ctx, root)
	gitCmd := func(dir string, args ...string) {
		t.Helper()
		if _, err := runGit(ctx, dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	wt := filepath.Join(t.TempDir(), "feature checkout")
	gitCmd(root, "worktree", "add", "-b", "feature/sample", wt)
	gitCmd(root, "branch", "unattached")
	src := Checkout{Path: filepath.Join(t.TempDir(), "source"), Branch: "integration"}
	gitCmd(root, "worktree", "add", "-b", src.Branch, src.Path)
	gitCmd(src.Path, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "--allow-empty", "-m", "sample")
	rev := HeadSHA(ctx, src.Path)
	dirty := filepath.Join(wt, "pending")
	if err := os.WriteFile(dirty, []byte("example"), 0600); err != nil {
		t.Fatal(err)
	}
	if FastForwardBranch(ctx, root, "feature/sample", src, rev) == nil {
		t.Fatal("dirty branch accepted")
	}
	if err := os.Remove(dirty); err != nil {
		t.Fatal(err)
	}
	for _, branch := range []string{"feature/sample", "unattached"} {
		if err := FastForwardBranch(ctx, root, branch, src, rev); err != nil {
			t.Fatal(err)
		}
		if head, err := BranchHead(ctx, root, branch); err != nil || head != rev || HeadSHA(ctx, root) != main {
			t.Fatal("wrong branch updated", branch)
		}
	}
}

func TestIntegrationConflictRetry(t *testing.T) {
	ctx := t.Context()
	root := initSyntheticRepo(t)
	create := func(branch string) Checkout {
		b, path, _, err := CreateWorktree(ctx, root, filepath.Join(t.TempDir(), "tree"), branch, "main", false)
		if err != nil {
			t.Fatal(err)
		}
		return Checkout{Path: path, Branch: b}
	}
	target := create("integration")
	workers := []Checkout{create("first"), create("second")}
	for _, tree := range workers {
		if err := os.WriteFile(filepath.Join(tree.Path, "shared sample.txt"), []byte(tree.Branch+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 2 {
		if err := Integrate(ctx, target, workers); !errors.Is(err, ErrIntegrationConflict) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}

	preview, err := InspectMerge(ctx, target, workers)
	if err != nil || preview.Tree != "" || preview.Incoming != HeadSHA(ctx, workers[1].Path) || len(preview.Files) != 1 || preview.Files[0].Path != "shared sample.txt" {
		t.Fatalf("unexpected conflict: %+v %v", preview, err)
	}
	if err := CommitResolution(ctx, target, workers, preview); err == nil {
		t.Fatal("committed unresolved index")
	}
	stage := func(text string) {
		t.Helper()
		if text != "" {
			if err := os.WriteFile(filepath.Join(target.Path, "shared sample.txt"), []byte(text+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := runGit(ctx, target.Path, "add", "shared sample.txt"); err != nil {
			t.Fatal(err)
		}
	}
	stage("")
	if _, err = InspectMerge(ctx, target, workers); err == nil {
		t.Fatal("accepted staged conflict markers")
	}
	stage("both")
	preview, err = InspectMerge(ctx, target, workers)
	if err != nil || preview.Tree == "" || len(preview.Files) != 1 || preview.Files[0].NewContent != "both\n" {
		t.Fatalf("bad preview %+v: %v", preview, err)
	}
	stage("later")
	if err := CommitResolution(ctx, target, workers, preview); err == nil {
		t.Fatal("accepted stale confirmation")
	}
	if _, err = InspectMerge(ctx, target, workers[:1]); err == nil {
		t.Fatal("unrelated merge accepted")
	}
	stage("both")
	for _, tree := range []Checkout{workers[0], target} {
		extra := filepath.Join(tree.Path, "unrelated.txt")
		if err := os.WriteFile(extra, []byte("later"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := CommitResolution(ctx, target, workers, preview); err == nil {
			t.Fatalf("continued with unrelated edits on %s", tree.Branch)
		}
		if err := os.Remove(extra); err != nil {
			t.Fatal(err)
		}
	}
	if err := CommitResolution(ctx, target, workers, preview); err != nil {
		t.Fatal(err)
	}
	if err := Integrate(ctx, target, workers); err != nil {
		t.Fatal(err)
	}
	if !IsAncestor(ctx, target.Path, preview.Incoming, "HEAD") {
		t.Fatal("missing worker commit")
	}
}

func TestChangedPathsTouchesSetupAndScopePaths(t *testing.T) {
	ctx := t.Context()
	root := initSyntheticRepo(t)
	base := HeadSHA(ctx, root)
	b, wt, _, err := CreateWorktree(ctx, root, filepath.Join(t.TempDir(), "worker"), "task-scope", "main", false)
	if err != nil {
		t.Fatal(err)
	}
	_ = b
	// Committed file + staged/unstaged file + untracked file + setup script.
	mustWrite := func(rel, body string) {
		t.Helper()
		full := filepath.Join(wt, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("pkg/api/handler.go", "package api\n")
	if _, err := runGit(ctx, wt, "add", "pkg/api/handler.go"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, wt, "-c", "user.name=Example", "-c", "user.email=dev@example.test", "commit", "-m", "add handler"); err != nil {
		t.Fatal(err)
	}
	mustWrite("pkg/api/util.go", "package api\n")
	if _, err := runGit(ctx, wt, "add", "pkg/api/util.go"); err != nil {
		t.Fatal(err)
	}
	mustWrite(".cove/setup.sh", "#!/bin/sh\necho hi\n")
	mustWrite("other/outside.txt", "outside\n")

	changed, err := ChangedPaths(ctx, wt, base)
	if err != nil {
		t.Fatal(err)
	}
	wantChanged := []string{".cove/setup.sh", "other/outside.txt", "pkg/api/handler.go", "pkg/api/util.go"}
	if len(changed) != len(wantChanged) {
		t.Fatalf("ChangedPaths = %v, want %v", changed, wantChanged)
	}
	for i := range wantChanged {
		if changed[i] != wantChanged[i] {
			t.Fatalf("ChangedPaths[%d] = %q, want %q (all=%v)", i, changed[i], wantChanged[i], changed)
		}
	}

	touched := TouchesSetupScripts(changed)
	if len(touched) != 1 || touched[0] != ".cove/setup.sh" {
		t.Fatalf("TouchesSetupScripts = %v, want [.cove/setup.sh]", touched)
	}
	if got := TouchesSetupScripts([]string{"Setup.sh", "README.md"}); len(got) != 1 || got[0] != "Setup.sh" {
		t.Fatalf("TouchesSetupScripts case-insensitive = %v", got)
	}

	if got := OutOfScopePaths(changed, nil); len(got) != 0 {
		t.Fatalf("empty scope should allow all, got %v", got)
	}
	got := OutOfScopePaths(changed, []string{"pkg/api/", "./other/*.txt"})
	if len(got) != 1 || got[0] != ".cove/setup.sh" {
		t.Fatalf("OutOfScopePaths = %v, want [.cove/setup.sh]", got)
	}
	if got := OutOfScopePaths([]string{"pkg/api/sub/file.go", "pkg/api2/file.go"}, []string{"pkg/api"}); len(got) != 1 || got[0] != "pkg/api2/file.go" {
		t.Fatalf("directory boundary failed: %v", got)
	}
	if got := OutOfScopePaths([]string{"pkg/api/sub/file.go"}, []string{"pkg/api/**"}); len(got) != 0 {
		t.Fatalf("glob ** failed: %v", got)
	}
	if got := OutOfScopePaths([]string{"secret.txt"}, []string{"../secret.txt"}); len(got) != 1 {
		t.Fatalf("parent traversal scope must never match: %v", got)
	}
}
