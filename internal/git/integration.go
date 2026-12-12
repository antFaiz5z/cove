package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Checkout identifies the exact directory and local branch approved by the user.
type Checkout struct{ Path, Branch string }

var ErrIntegrationConflict = errors.New("git merge conflict")

func (c Checkout) Validate(ctx context.Context, root string) error {
	for _, path := range []string{root, c.Path} {
		if !filepath.IsAbs(path) {
			return fmt.Errorf("invalid checkout: %q", path)
		}
	}
	top, err := runGit(ctx, c.Path, "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	same := func(a, b string) bool {
		x, e := os.Stat(a)
		y, f := os.Stat(b)
		return e == nil && f == nil && os.SameFile(x, y)
	}
	if !same(strings.TrimSpace(top), c.Path) {
		return fmt.Errorf("unexpected repository at %s", c.Path)
	}
	common := func(p string) string {
		out, err := runGit(ctx, p, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil {
			return ""
		}
		return strings.TrimSpace(out)
	}
	if !same(common(root), common(c.Path)) {
		return fmt.Errorf("unrelated checkout: %s", c.Path)
	}
	branch, err := runGit(ctx, c.Path, "symbolic-ref", "HEAD")
	if err != nil || strings.TrimSpace(branch) != "refs/heads/"+c.Branch {
		return fmt.Errorf("expected branch %s in %s", c.Branch, c.Path)
	}
	return nil
}

func (c Checkout) CleanHead(ctx context.Context) (string, error) {
	status, err := runGit(ctx, c.Path, "status", "--porcelain")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(status) != "" {
		return "", fmt.Errorf("uncommitted changes: %s", c.Path)
	}
	if _, err := runGit(ctx, c.Path, "rev-parse", "--verify", "MERGE_HEAD"); err == nil {
		return "", ErrIntegrationConflict
	}
	rev := HeadSHA(ctx, c.Path)
	if rev == "" {
		return "", fmt.Errorf("missing HEAD: %s", c.Path)
	}
	return rev, nil
}

// Integrate runs only after the user opts into committing the worker trees.
// Leave conflicts intact in the isolated integration checkout for resolution.
func Integrate(ctx context.Context, target Checkout, workers []Checkout) error {
	if err := target.Validate(ctx, target.Path); err != nil {
		return err
	}
	if _, err := target.CleanHead(ctx); err != nil {
		return err
	}
	for _, w := range workers {
		if err := w.Validate(ctx, target.Path); err != nil {
			return err
		}
		if w.Branch == target.Branch {
			return fmt.Errorf("duplicate branch: %s", w.Branch)
		}
		if _, err := runGit(ctx, w.Path, "rev-parse", "--verify", "MERGE_HEAD"); err == nil {
			return ErrIntegrationConflict
		}
	}
	for _, w := range workers {
		if _, err := Commit(ctx, w.Path, w.Branch, "feat: integrate "+w.Branch, false); err != nil {
			return err
		}
		rev, err := w.CleanHead(ctx)
		if err != nil {
			return err
		}
		if _, err = runGit(ctx, target.Path, "merge", "--no-edit", "--no-ff", "-m", "Merge "+w.Branch, rev); err != nil {
			if _, check := runGit(ctx, target.Path, "rev-parse", "--verify", "MERGE_HEAD"); check == nil {
				return fmt.Errorf("%w: %v", ErrIntegrationConflict, err)
			}
			return err
		}
	}
	return nil
}

func FastForward(ctx context.Context, base, source Checkout, reviewed string) error {
	for _, c := range []Checkout{base, source} {
		if err := c.Validate(ctx, base.Path); err != nil {
			return err
		}
		rev, err := c.CleanHead(ctx)
		if err != nil {
			return err
		}
		if c == source && rev != reviewed {
			return errors.New("reviewed commit changed")
		}
	}
	if !IsAncestor(ctx, base.Path, "HEAD", reviewed) {
		return errors.New("base branch has diverged")
	}
	_, err := runGit(ctx, base.Path, "merge", "--ff-only", reviewed)
	return err
}

// BranchHead resolves the explicit local base of an orchestration before
// CreateWorktree's fallback for empty or newly initialized repositories.
func BranchHead(ctx context.Context, root, branch string) (string, error) {
	ref := "refs/heads/" + branch
	if _, err := runGit(ctx, root, "check-ref-format", ref); err != nil {
		return "", err
	}
	sha, err := runGit(ctx, root, "rev-parse", "--verify", ref+"^{commit}")
	return strings.TrimSpace(sha), err
}
