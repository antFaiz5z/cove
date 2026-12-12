package git

import (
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
