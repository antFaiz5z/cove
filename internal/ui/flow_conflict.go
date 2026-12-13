package coveui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"cove/internal/components"
	"cove/internal/config"
	"cove/internal/git"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) integrationBusy(f *config.Flow) bool {
	return a.flowCheckoutBusy(a.flowCheckout(f, flowPlan).Path)
}

func (a *App) flowCheckoutBusy(path string) bool {
	for _, th := range a.Threads {
		if th.WorktreePath == path && (th.RunHandle != nil || th.pendingApproval() != nil || a.isRemovingWorktree(th)) {
			return true
		}
	}
	return false
}

func (a *App) resolveConflict(f *config.Flow, owner int, preview *git.MergePreview, workers []git.Checkout) {
	if f.State != "conflict" || f.Phase != "integrate" || f.Archived || a.flowBusy(f) || a.integrationBusy(f) ||
		!slices.Contains(integrationWorkers(f), owner) || !workerFinished(stepAt(f, owner)) || stepAt(f, owner).Skipped {
		return
	}
	if a.budgetReached(f) {
		a.toast(a.t("flow.budgetHit"))
		return
	}
	role := stepRole(f, owner)
	if a.Runner == nil || !a.canSelectAgent(Provider(role.Provider)) {
		a.toast(a.t("flow.agentRequired"))
		return
	}
	repo := a.repoByID(f.RepoID)
	if repo == nil {
		return
	}
	target, root, ctx := a.flowCheckout(f, flowPlan), repo.Path, a.flowCtx()
	f.State, f.Phase, f.Error = "queued", "resolve", ""
	a.flowTransition(f)
	go func() {
		var current *git.MergePreview
		err := target.Validate(ctx, root)
		if err == nil {
			current, err = git.InspectMerge(ctx, target, workers)
		}
		a.runOnUI(func() {
			if a.flow.closed || !slices.Contains(a.flow.runs, f) || f.State != "queued" || f.Phase != "resolve" {
				return
			}
			f.State, f.Phase = "conflict", "integrate"
			changed := current == nil || current.Tree != "" || current.Head != preview.Head || current.Incoming != preview.Incoming
			if err != nil || changed || a.flowBusy(f) || a.integrationBusy(f) || a.flowCheckout(f, flowPlan) != target {
				if err != nil {
					f.Error = err.Error()
				} else {
					f.Error = a.t("confirm.worktreeRefresh")
				}
				a.flowTransition(f)
				return
			}
			var names []string
			for _, file := range current.Files {
				names = append(names, fmt.Sprintf("%q", file.Path))
			}
			delete(a.flow.autoFix, f)
			rememberFlowThread(f, f.Steps[flowFix].ThreadID)
			f.Steps[flowFix] = config.FlowStep{Backup: stepAt(f, owner).Backup}
			f.RepairOwner = workerID(f, owner)
			f.State, f.Phase = "fix", "resolve"
			th := a.flowThread(f, flowFix, target)
			f.Steps[flowFix].Running = true
			recordFlow(f, "fix", a.t("flow.conflict"), role.Provider)
			prompt := strings.Join([]string{role.Prompt, f.Goal, f.TeamInstructions, taskSummary(f), a.t("flow.resolvePrompt"), strings.Join(names, "\n")}, "\n\n")
			a.dispatchPromptToThread(nil, th, prompt, nil, nil)
			a.flowTransition(f)
		})
	}()
}

func (a *App) renderIntegrationConflict(p components.Palette, f *config.Flow, scope string) {
	repo := a.repoByID(f.RepoID)
	if repo == nil {
		flowLabel(p, a.t("flow.repoRequired"))
		return
	}
	root, target := repo.Path, a.flowCheckout(f, flowPlan)
	var indexes []int
	var workers []git.Checkout
	for _, i := range integrationWorkers(f) {
		if !stepAt(f, i).Skipped {
			indexes = append(indexes, i)
			workers = append(workers, a.flowCheckout(f, i))
		}
	}
	refresh := ui.NewSignal(0)
	ui.Dynamic(func() {
		refresh.Get()
		ctx, cancel := context.WithCancel(a.flowCtx())
		ui.OnCleanup(cancel)
		type result struct {
			preview *git.MergePreview
			files   []*DiffFile
			err     error
		}
		loaded := ui.NewSignal[*result](nil)
		go func() {
			res := &result{err: target.Validate(ctx, root)}
			if res.err == nil {
				res.preview, res.err = git.InspectMerge(ctx, target, workers)
			}
			if res.preview != nil {
				for _, ch := range res.preview.Files {
					res.files = append(res.files, newDiffFile(ch.Name, ch.Path, ch.ChangeKind, ch.OldContent, ch.NewContent))
				}
			}
			a.postOnUI(func() {
				if ctx.Err() == nil && !a.flow.closed {
					loaded.Set(res)
				}
			})
		}()
		ui.Dynamic(func() {
			res := loaded.Get()
			if res == nil {
				agentCaption(p, a.t("flow.loadingDiff"))
				return
			}
			m := res.preview
			if res.err == nil && m == nil {
				components.SecondaryButton(p, a.t("flow.retry"), nil).Key(scope + "-retry-merge").OnClick(func() { a.startFlow(f, "integrate") })
				return
			}
			if res.err != nil {
				a.renderFlowError(p, scope+"-inspect-err", res.err)
			} else {
				a.renderMergePreview(p, f, scope, m, indexes, res.files)
			}
			if f.Error != "" && !strings.HasPrefix(f.Error, git.ErrIntegrationConflict.Error()) && (res.err == nil || f.Error != res.err.Error()) {
				a.renderFlowError(p, scope+"-flow-err", errors.New(f.Error))
			}
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
				if target.Path != "" {
					components.SecondaryButton(p, a.t("flow.manualResolve"), icons.external).Key(scope + "-manual").Tooltip(target.Path).OnClick(func() { a.openLocalFileInEditor(target.Path, 0, 0) })
				}
				components.SecondaryButton(p, a.t("confirm.worktreeRefresh"), nil).Key(scope + "-refresh-merge").OnClick(func() { bumpSig(refresh) })
				if res.err != nil || a.flowBusy(f) || a.integrationBusy(f) {
					return
				}
				a.renderResolutionActions(p, f, scope, m, indexes, workers)
			})
		})
	})
}

func (a *App) renderMergePreview(p components.Palette, f *config.Flow, scope string, m *git.MergePreview, indexes []int, files []*DiffFile) {
	hint := a.t("flow.resolutionReady")
	if m.Tree == "" {
		var names []string
		for _, i := range indexes[:m.Worker+1] {
			names = append(names, providerDisplayName(Provider(stepRole(f, i).Provider))+" · "+taskLabel(a, f, i))
		}
		line := strings.Join(names, "  ↔  ")
		ui.Text(line).Tooltip(line).Style(s.Width(s.Fill), s.SingleLine(true), s.FontSize(12), s.TextColor(p.Warning))
		hint = a.tf("flow.conflictFiles", map[string]any{"count": len(m.Files)})
	}
	ui.Text(hint).Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(p.TextSecondary))
	if len(files) > 0 {
		ui.ScrollView().Key(scope+"-conflicts").Style(s.Width(s.Fill), s.MaxHeight(210)).Children(func() {
			renderFlowFiles(p, scope+"-conflict", a.flowDiffSelected(scope+"-conflict"), files)
		})
	}
}

func (a *App) renderResolutionActions(p components.Palette, f *config.Flow, scope string, m *git.MergePreview, indexes []int, workers []git.Checkout) {
	if m.Tree != "" {
		a.flowConfirmPrimary(p, scope+"-resolve-"+m.Tree, a.t("flow.commitResolution"), func() { a.integrateBatch(f, "", m) })
		return
	}
	owner := ui.NewSignal(indexes[m.Worker])
	var opts []flowOption
	for _, i := range indexes {
		opts = append(opts, flowOption{workerID(f, i), providerDisplayName(Provider(stepRole(f, i).Provider)) + " · " + taskLabel(a, f, i)})
	}
	ui.Dynamic(func() {
		i := owner.Get()
		a.flowPicker(p, scope+"-resolver", workerID(f, i), opts, func(id string) { owner.Set(ownerIndex(f, id)) })
		label := a.tf("flow.assignFix", map[string]any{"name": providerDisplayName(Provider(stepRole(f, i).Provider))})
		components.PrimaryButton(p, label, nil).Key(scope + "-delegate").OnClick(func() { a.resolveConflict(f, i, m, workers) })
	})
}
