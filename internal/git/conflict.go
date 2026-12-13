package git

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
)

// MergePreview identifies both parents and, once resolved, the exact staged tree.
type MergePreview struct {
	Head, Incoming, Tree string
	Worker               int
	Files                []FileChange
}

// InspectMerge returns nil after a manual commit or abort. Only a merge from
// the current worker batch can be delegated or committed by the orchestrator.
func InspectMerge(ctx context.Context, target Checkout, workers []Checkout) (*MergePreview, error) {
	incoming, err := runGit(ctx, target.Path, "rev-parse", "--verify", "--quiet", "MERGE_HEAD")
	if err != nil {
		if _, err = target.CleanHead(ctx); err != nil {
			return nil, err
		}
		return nil, nil
	}
	m := &MergePreview{Incoming: strings.TrimSpace(incoming), Head: HeadSHA(ctx, target.Path), Worker: -1}
	for i, w := range workers {
		if err := w.Validate(ctx, target.Path); err != nil {
			return nil, err
		}
		// Earlier workers were already committed. Never fold later edits into
		// the resumed batch or skip a contribution that is no longer present.
		head, err := w.CleanHead(ctx)
		if err != nil {
			return nil, err
		}
		if w.Branch != target.Branch && head == m.Incoming {
			m.Worker = i
			break
		}
		if !IsAncestor(ctx, target.Path, head, m.Head) {
			return nil, errors.New("integration worker changed: " + w.Branch)
		}
	}
	if m.Worker < 0 || m.Head == "" {
		return nil, errors.New("unexpected integration merge parents")
	}
	names, err := runGit(ctx, target.Path, "diff", "--name-only", "--diff-filter=U", "-z", "--")
	if err != nil {
		return nil, err
	}
	if names != "" {
		for _, name := range strings.Split(strings.TrimSuffix(names, "\x00"), "\x00") {
			// Read index stages, never follow a conflicted symlink outside the checkout.
			ours, _ := readDiffBlob(ctx, target.Path, ":2:"+name)
			theirs, _ := readDiffBlob(ctx, target.Path, ":3:"+name)
			m.Files = append(m.Files, FileChange{Name: filepath.Base(name), Path: name, ChangeKind: "U", OldContent: ours, NewContent: theirs})
		}
		return m, ctx.Err()
	}
	if _, err = runGit(ctx, target.Path, "diff", "--cached", "--check", m.Head, "--"); err != nil {
		return nil, err
	}
	// An untracked file would leave the checkout dirty immediately after commit.
	status, err := runGit(ctx, target.Path, "status", "--porcelain", "-z", "--no-renames", "--untracked-files=normal")
	if err != nil {
		return nil, err
	}
	for entry := range strings.SplitSeq(status, "\x00") {
		if len(entry) >= 3 && entry[1] != ' ' {
			return nil, errors.New("unstaged changes in integration worktree: " + entry[3:])
		}
	}
	tree, err := runGit(ctx, target.Path, "write-tree")
	if err != nil {
		return nil, err
	}
	m.Tree = strings.TrimSpace(tree)
	m.Files, err = DiffBetweenRefs(ctx, target.Path, m.Head, m.Tree)
	return m, err
}

func CommitResolution(ctx context.Context, target Checkout, workers []Checkout, approved *MergePreview) error {
	current, err := InspectMerge(ctx, target, workers)
	if err != nil {
		return err
	}
	if current == nil || approved == nil || current.Tree == "" ||
		current.Worker != approved.Worker || current.Tree != approved.Tree ||
		current.Head != approved.Head || current.Incoming != approved.Incoming {
		return ErrIntegrationConflict
	}
	// Commit only the reviewed index. Commit() stages everything in the checkout.
	_, err = runGit(ctx, target.Path, "commit", "--no-edit")
	return err
}
