package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Checkout identifies the exact directory and local branch approved by the user.
type Checkout struct{ Path, Branch string }

var errDirtyCheckout = errors.New("uncommitted changes")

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
	// A conflicted index is dirty too. Preserve the actionable merge state on retry.
	if _, err := runGit(ctx, c.Path, "rev-parse", "--verify", "MERGE_HEAD"); err == nil {
		return "", ErrIntegrationConflict
	}
	status, err := runGit(ctx, c.Path, "status", "--porcelain")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(status) != "" {
		return "", fmt.Errorf("%w: %s", errDirtyCheckout, c.Path)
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
	return IntegrateWithMessages(ctx, target, workers, nil)
}

// IntegrateWithMessages keeps destinations fixed by the scheduler. A draft can
// only supply prose for the checkout already selected for this batch.
func IntegrateWithMessages(ctx context.Context, target Checkout, workers []Checkout, messages map[Checkout]string) error {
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
		message := strings.TrimSpace(messages[w])
		if message == "" {
			message = "feat: integrate " + w.Branch
		}
		if _, err := Commit(ctx, w.Path, w.Branch, message, false); err != nil {
			return err
		}
		rev, err := w.CleanHead(ctx)
		if err != nil {
			return err
		}
		if err := mergeWorker(ctx, target, w, rev); err != nil {
			return err
		}
	}
	return nil
}

func mergeWorker(ctx context.Context, target, w Checkout, rev string) error {
	if _, err := runGit(ctx, target.Path, "merge", "--no-edit", "--no-ff", "-m", "Merge "+w.Branch, rev); err != nil {
		if _, check := runGit(ctx, target.Path, "rev-parse", "--verify", "MERGE_HEAD"); check == nil {
			return fmt.Errorf("%w: %v", ErrIntegrationConflict, err)
		}
		return err
	}
	return nil
}

// IntegrationStat describes only the change introduced on the lead checkout.
func IntegrationStat(ctx context.Context, target Checkout, before string) string {
	if before == "" {
		return ""
	}
	out, err := runGit(ctx, target.Path, "diff", "--stat=100,72,30", before, "HEAD", "--")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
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

// FastForwardBranch never switches the user's main checkout. Git also rejects
// a concurrent checkout when we temporarily attach an unused local branch.
func FastForwardBranch(ctx context.Context, root, branch string, source Checkout, reviewed string) (err error) {
	if _, err = BranchHead(ctx, root, branch); err != nil {
		return err
	}
	if err = source.Validate(ctx, root); err != nil {
		return err
	}
	list, err := runGit(ctx, root, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return err
	}
	base := Checkout{Branch: branch}
	var path string
	for _, field := range strings.Split(list, "\x00") {
		if p, ok := strings.CutPrefix(field, "worktree "); ok {
			path = p
		}
		if field == "branch refs/heads/"+branch {
			if base.Path != "" {
				return fmt.Errorf("multiple checkouts for %s", branch)
			}
			base.Path = path
		}
	}
	if base.Path == "" {
		base.Path, err = os.MkdirTemp("", "cove-merge-*")
		if err != nil {
			return err
		}
		if _, err = runGit(ctx, root, "worktree", "add", "--no-guess-remote", "--", base.Path, branch); err != nil {
			os.Remove(base.Path)
			return err
		}
		defer func() {
			_, cleanup := runGit(context.WithoutCancel(ctx), root, "worktree", "remove", "--", base.Path)
			err = errors.Join(err, cleanup)
		}()
	}
	return FastForward(ctx, base, source, reviewed)
}

// ChangedFileCount reads only names, including those containing newlines.
// Loading the full patches is deferred until the user opens Results.
func ChangedFileCount(ctx context.Context, root, base, head string) (int, error) {
	out, err := runGit(ctx, root, "diff", "--name-only", "-z", base, head, "--")
	if err != nil {
		return 0, err
	}
	return strings.Count(out, "\x00"), nil
}

// WorkerDiff is optional handoff context. A missing revision must not undo
// a successful integration or substitute a different baseline.
func WorkerDiff(ctx context.Context, path, base string) string {
	if base == "" {
		return ""
	}
	diff := func(args ...string) string {
		flags := []string{"-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", "--no-textconv"}
		flags = append(flags, args...)
		out, err := runGit(ctx, path, append(flags, "--end-of-options", base, "HEAD", "--")...)
		if err != nil {
			return ""
		}
		return strings.TrimSuffix(out, "\n")
	}
	stat := diff("--stat")
	if stat == "" {
		return ""
	}
	files := diff("--name-status", "--diff-filter=AM", "--no-renames")
	if files == "" {
		return stat
	}
	return stat + "\n" + files
}

// MergeBase returns the common ancestor commit of two refs, or "" on error.
func MergeBase(ctx context.Context, dir, refA, refB string) string {
	out, err := runGit(ctx, dir, "merge-base", "--end-of-options", refA, refB)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// ChangedPaths returns the sorted, deduplicated repository-relative paths
// touched in a worker checkout since base (committed edits, staged/unstaged
// tracked changes, and untracked non-ignored files).
func ChangedPaths(ctx context.Context, dir, base string) ([]string, error) {
	seen := map[string]struct{}{}
	addNul := func(out string) {
		for item := range strings.SplitSeq(out, "\x00") {
			if p, ok := normalizeRepoPath(item); ok && p != "." {
				seen[p] = struct{}{}
			}
		}
	}
	if strings.TrimSpace(base) != "" {
		out, err := runGit(ctx, dir, "-c", "core.quotePath=false", "diff", "--name-only", "-z", "--end-of-options", base, "HEAD", "--")
		if err != nil {
			return nil, err
		}
		addNul(out)
	}
	out, err := runGit(ctx, dir, "-c", "core.quotePath=false", "diff", "--name-only", "-z", "HEAD", "--")
	if err != nil {
		return nil, err
	}
	addNul(out)
	out, err = runGit(ctx, dir, "-c", "core.quotePath=false", "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	addNul(out)
	paths := make([]string, 0, len(seen))
	for p := range seen {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	return paths, nil
}

// TouchesSetupScripts returns sorted paths that match any repository worktree
// setup script (case-insensitively so macOS/Windows variants cannot bypass it).
func TouchesSetupScripts(paths []string) []string {
	var hits []string
	for _, raw := range paths {
		p, ok := normalizeRepoPath(raw)
		if !ok || p == "." {
			continue
		}
		for _, script := range SetupScriptPaths {
			if strings.EqualFold(p, script) {
				if !slices.Contains(hits, p) {
					hits = append(hits, p)
				}
				break
			}
		}
	}
	slices.Sort(hits)
	return hits
}

// OutOfScopePaths returns sorted changed paths that fall outside all declared
// scopePaths. An empty (or whitespace-only) scopePaths list is unrestricted.
func OutOfScopePaths(changed, scopePaths []string) []string {
	hasConstraint := false
	type rule struct {
		pattern string
		glob    bool
		any     bool
	}
	var rules []rule
	for _, raw := range scopePaths {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		hasConstraint = true
		s = strings.ReplaceAll(s, "\\", "/")
		if strings.HasPrefix(s, "/") {
			continue
		}
		if s == "*" || s == "**" || s == "." || s == "./" {
			rules = append(rules, rule{any: true})
			continue
		}
		dirGlob := false
		if trimmed, ok := strings.CutSuffix(s, "/**"); ok {
			s = trimmed
			dirGlob = true
		}
		clean := path.Clean(s)
		if clean == "." {
			rules = append(rules, rule{any: true})
			continue
		}
		if clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
			continue
		}
		hasGlob := !dirGlob && strings.ContainsAny(clean, "*?[")
		rules = append(rules, rule{pattern: clean, glob: hasGlob})
	}
	if !hasConstraint {
		return nil
	}
	var violations []string
	for _, raw := range changed {
		p, ok := normalizeRepoPath(raw)
		if !ok || p == "." {
			continue
		}
		allowed := false
		for _, r := range rules {
			if r.any {
				allowed = true
				break
			}
			if r.glob {
				if matched, err := path.Match(r.pattern, p); err == nil && matched {
					allowed = true
					break
				}
				continue
			}
			if p == r.pattern || strings.HasPrefix(p, r.pattern+"/") {
				allowed = true
				break
			}
		}
		if !allowed && !slices.Contains(violations, p) {
			violations = append(violations, p)
		}
	}
	slices.Sort(violations)
	return violations
}

func normalizeRepoPath(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false
	}
	s = strings.ReplaceAll(s, "\\", "/")
	if strings.HasPrefix(s, "/") {
		return "", false
	}
	clean := path.Clean(s)
	if clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", false
	}
	return clean, true
}
