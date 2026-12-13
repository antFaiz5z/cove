package coveui

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"cove/internal/config"
	"cove/internal/git"
)

type flowWorktree struct {
	id, path, branch, label string
	inspection              git.WorktreeRemoval
	status                  string
	selected                bool
}

func cleanupAllowed(f *config.Flow) bool {
	return (f.State == "done" || f.State == "merged" || f.State == "cancelled") && !flowRunning(f)
}

func (a *App) cleanupBusy(th *Thread) bool {
	if th.sessionRelease != nil {
		// Cancellation can return before the process stops writing.
		select {
		case <-th.sessionRelease:
		default:
			return true
		}
	}
	busy, _ := threadActiveRun(th)
	return busy || th.WorktreeCreating || a.isRemovingWorktree(th) || th.pendingApproval() != nil || len(th.Queue) > 0 ||
		th.AgentTerm != nil || th.Term != nil || th.cancelTUIStart != nil || th.background != nil
}

// Only claim generated checkouts referenced by this run. The source chat
// and unrelated branches matching a prefix must never become cleanup targets.
func (a *App) flowWorktrees(f *config.Flow) []flowWorktree {
	owned := map[string]bool{}
	collectFlowThreads(owned, f, true)
	delete(owned, f.Source)
	shared := map[string]bool{}
	for _, other := range a.flow.runs {
		if other == f {
			continue
		}
		delete(owned, other.Source)
		collectFlowThreads(shared, other, true)
	}
	for id := range shared {
		delete(owned, id)
	}
	labels := map[string]string{}
	for _, i := range append([]int{flowPlan}, workerIndexes(f)...) {
		if th := a.threadByID(stepAt(f, i).ThreadID); th != nil {
			labels[threadWorktreeKey(th)] = taskLabel(a, f, i)
		}
	}
	seen := map[string]bool{}
	var rows []flowWorktree
	for _, th := range a.Threads {
		if !owned[th.ID] || th.IsDemo || !th.isWorktree() || th.RepoID != f.RepoID || th.Branch == f.Base || !strings.HasPrefix(th.Branch, "task/"+f.ID+"-") || th.Branch != "task/"+filepath.Base(th.WorktreePath) {
			continue
		}
		key := threadWorktreeKey(th)
		if seen[key] {
			continue
		}
		seen[key] = true
		row := flowWorktree{id: th.ID, path: th.WorktreePath, branch: th.Branch, label: labels[key]}
		for _, sibling := range a.Threads {
			if filepath.Clean(expandHome(sibling.WorktreePath)) != filepath.Clean(expandHome(th.WorktreePath)) {
				continue
			}
			if !owned[sibling.ID] || sibling.RepoID != f.RepoID || !sibling.isWorktree() || sibling.Branch != th.Branch || sibling.IsDemo || a.cleanupBusy(sibling) {
				row.status = "confirm.worktreeBusy"
				break
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func (a *App) previewFlowCleanup(c *flowConsole) {
	f, d := c.run, &c.cleanup
	repo := a.repoByID(f.RepoID)
	if !a.flowInRuns(f) || !cleanupAllowed(f) || a.flow.cleaning[f] || repo == nil || repo.IsDemo || repo.NonGit {
		return
	}
	rows := a.flowWorktrees(f)
	root, base, ctx := repo.Path, f.Base, a.flowCtx()
	d.preview.Set(nil)
	d.open.Set(true)
	d.request++
	request := d.request
	go func() {
		for j := range rows {
			row := &rows[j]
			if row.status != "" {
				continue
			}
			state, err := git.InspectWorktreeRemoval(ctx, root, row.path, base)
			switch {
			case err != nil || state.Branch != row.branch:
				row.status = "flow.missing"
			case state.Locked:
				row.status = "confirm.worktreeBusy"
			case state.Uncommitted > 0 || state.Ignored > 0:
				row.status = "confirm.worktreeChanged"
			case state.Unmerged < 0:
				row.status = "flow.cleanupUnknown"
			default:
				row.inspection = state
				row.selected = !state.PreserveBranch
			}
		}
		a.runOnUI(func() {
			if d.request == request && d.open.Peek() && a.flowInRuns(f) {
				d.preview.Set(&flowCleanupPreview{root: root, base: base, rows: rows})
			}
		})
	}()
}

func (a *App) cleanFlowWorktrees(f *config.Flow, d *flowCleanupDialog, preview *flowCleanupPreview) {
	if !a.flowInRuns(f) || !cleanupAllowed(f) || a.flow.cleaning[f] || d.preview.Peek() != preview {
		return
	}
	if a.flow.cleaning == nil {
		a.flow.cleaning = map[*config.Flow]bool{}
	}
	a.flow.cleaning[f] = true
	d.preview.Set(&flowCleanupPreview{removing: true})
	bumpSig(a.sig.flowRev)
	rows := slices.Clone(preview.rows)
	ctx := a.flowCtx()
	// Run one removal at a time. Each prior result can change the set of sessions
	// and a worktree may have acquired a new user since preview.
	var next func()
	next = func() {
		if !a.flowInRuns(f) {
			delete(a.flow.cleaning, f)
			return
		}
		for j := range rows {
			row := &rows[j]
			if !row.selected || row.status != "" {
				continue
			}
			row.selected = false
			repo := a.repoByID(f.RepoID)
			if repo == nil || repo.Path != preview.root || f.Base != preview.base || !cleanupAllowed(f) || !slices.ContainsFunc(a.flowWorktrees(f), func(now flowWorktree) bool {
				return now.id == row.id && now.path == row.path && now.branch == row.branch && now.status == ""
			}) {
				row.status = "confirm.worktreeBusy"
				continue
			}
			remove := func(ctx context.Context, root, path, base string) (git.WorktreeRemoval, error) {
				return git.RemoveInspectedWorktree(ctx, root, path, base, row.inspection)
			}
			a.removeThreadWorktree(ctx, a.threadByID(row.id), preview.root, preview.base, remove, func(result git.WorktreeRemoval, err error) {
				switch {
				case err != nil:
					row.status = "flow.cleanupSkipped"
				case result.PreserveBranch:
					row.status = "flow.cleanupKept"
				default:
					row.status = "flow.cleanupRemoved"
				}
				next()
			})
			return
		}
		delete(a.flow.cleaning, f)
		d.preview.Set(&flowCleanupPreview{rows: rows, finished: true})
		bumpSig(a.sig.flowRev)
	}
	next()
}
