package coveui

import (
	"errors"
	"slices"
	"strings"

	"cove/internal/config"
	"cove/internal/git"
)

// Keep previews, retries and approved resolutions scoped to the incoming
// branch even if an earlier task in the array is still unfinished.
func integrationWorkers(f *config.Flow) []int {
	wave := readyWorkers(f)
	if f.IntegrationTask == "" {
		return wave
	}
	i := ownerIndex(f, f.IntegrationTask)
	if i < firstTask || !slices.Contains(wave, i) {
		return nil
	}
	return []int{i}
}

func (a *App) integrateReady(f *config.Flow, wave []int) bool {
	if f.Autonomy != config.AutonomyAutoIntegrate || f.Phase != "build" || len(f.Tasks) == 0 || batchComplete(f) ||
		f.Advice != "" || f.ToolPlan != "" || pendingHelp(f) || f.Steps[flowPlan].Running || a.integrationBusy(f) {
		return false
	}
	// A newly unlocked worker reads CleanHead before creating its checkout.
	// Its launch callback will reconsider any completions that arrive meanwhile.
	for _, i := range wave {
		step := stepAt(f, i)
		if step.ThreadID == "" && a.flow.launches[step] != nil {
			return false
		}
	}
	repo := a.repoByID(f.RepoID)
	if repo == nil {
		return false
	}
	target := a.flowCheckout(f, flowPlan)
	for _, i := range wave {
		step := stepAt(f, i)
		if !step.Done || step.Skipped || step.Running {
			continue
		}
		worker := a.flowCheckout(f, i)
		if a.flowCheckoutBusy(worker.Path) {
			continue
		}
		root, ctx := repo.Path, a.flowCtx()
		base := step.WorkerBase
		f.State = "merging"
		a.flowTransition(f)
		go func() {
			var stat, diff string
			err := target.Validate(ctx, root)
			if err == nil {
				before := git.HeadSHA(ctx, target.Path)
				// Workers leave edits uncommitted. Use the same validated local
				// commit and merge as a batch, scoped to this finished worker.
				err = git.Integrate(ctx, target, []git.Checkout{worker})
				if err == nil {
					stat = git.IntegrationStat(ctx, target, before)
					if base != "" {
						diff = truncateHeadTail(git.WorkerDiff(ctx, worker.Path, base), flowDepReportLimit)
					}
				}
			}
			a.runOnUI(func() {
				if !a.flowInRuns(f) || f.State != "merging" || f.Phase != "build" {
					return
				}
				if err != nil {
					f.IntegrationTask = workerID(f, i)
					f.Phase = "integrate"
					f.Error = err.Error()
					state := "failed"
					if errors.Is(err, git.ErrIntegrationConflict) {
						state = "conflict"
					}
					a.pauseFlow(f, state)
					return
				}
				task := &f.Tasks[i-firstTask]
				task.Integrated = true
				task.DiffStat = stat
				task.Step.WorkerDiff = diff
				f.State = "build"
				a.scheduleBatch(f)
			})
		}()
		return true
	}
	return false
}

// Only fresh worker batches may skip confirmation. A repair checkpoint
// still needs its own turn-specific grant, even under auto integration.
func (a *App) finishBatch(f *config.Flow) {
	f.State = "integrate"
	if f.Autonomy == config.AutonomyAutoIntegrate && f.Phase == "build" &&
		f.Advice == "" && f.ToolPlan == "" && !a.flowBusy(f) {
		a.integrateApproved(f, "")
		return
	}
	a.flowTransition(f)
}

func (a *App) integrateApproved(f *config.Flow, approvedHead string) {
	if f.Autonomy == config.AutonomyAutoIntegrate && a.budgetReached(f) {
		// Resume at the manual gate. Never replay a finished turn or its grant.
		f.State, f.Phase, f.Error = "paused", f.State, a.t("flow.budgetHit")
		a.flowTransition(f)
		return
	}
	a.integrateBatch(f, approvedHead, nil)
}

func (a *App) integrateFlow(f *config.Flow) {
	a.integrateBatch(f, "", nil)
}

func (a *App) integrateBatch(f *config.Flow, approvedHead string, resolution *git.MergePreview) {
	if a.flowBusy(f) || f.Archived {
		return
	}
	if resolution != nil {
		if f.State != "conflict" || f.Phase != "integrate" || a.integrationBusy(f) {
			return
		}
	} else if f.State != "integrate" && f.State != "checkpoint" {
		return
	}
	repo := a.repoByID(f.RepoID)
	if repo == nil {
		a.flowFailure(f, errors.New(a.t("flow.repoRequired")))
		return
	}
	root := repo.Path
	target := a.flowCheckout(f, 0)
	var workers []git.Checkout
	var workerSteps []int
	var bases []string
	wave := integrationWorkers(f)
	if f.State == "checkpoint" {
		f.Phase = "checkpoint"
	} else {
		if len(wave) == 0 {
			return
		}
		for _, i := range wave {
			if stepAt(f, i).Skipped {
				continue
			}
			if !stepAt(f, i).Done {
				return
			}
			workers = append(workers, a.flowCheckout(f, i))
			workerSteps = append(workerSteps, i)
			bases = append(bases, stepAt(f, i).WorkerBase)
		}
		if len(workers) == 0 {
			return
		}
		f.Phase = "integrate"
	}
	messages := map[git.Checkout]string{}
	if d := a.flow.deliveryDrafts[f]; d != nil && (d.matches(f) || resolution != nil && d.state == "integrate") {
		for _, entry := range d.commits {
			message := strings.TrimSpace(entry.text.Peek())
			if message == "" {
				a.toast(a.t("flow.commitMessage"))
				return
			}
			messages[entry.tree] = message
		}
	}
	f.State = "merging"
	f.Error = ""
	a.flowTransition(f)
	ctx := a.flowCtx()
	go func() {
		err := target.Validate(ctx, root)
		if err == nil && approvedHead != "" && git.HeadSHA(ctx, target.Path) != approvedHead {
			a.runOnUI(func() {
				if a.flowInRuns(f) {
					f.State, f.Error = "checkpoint", a.t("flow.changed")
					a.flowTransition(f)
				}
			})
			return
		}
		var before, stat string
		if err == nil && len(workers) == 1 {
			before = git.HeadSHA(ctx, target.Path)
		}
		if err == nil && resolution != nil {
			err = git.CommitResolution(ctx, target, workers, resolution)
		}
		resolutionFailed := resolution != nil && err != nil
		if err == nil {
			if workers == nil {
				message := messages[target]
				if message == "" {
					message = repairSubject
				}
				_, err = git.Commit(ctx, target.Path, target.Branch, message, false)
			} else {
				remaining := workers
				if resolution != nil {
					remaining = workers[resolution.Worker+1:]
				}
				err = git.IntegrateWithMessages(ctx, target, remaining, messages)
			}
		}
		if err == nil && before != "" {
			stat = git.IntegrationStat(ctx, target, before)
		}
		// Integration commits untracked files. Compare each worker with its
		// own starting revision so earlier waves never appear in its report.
		diffs := make([]string, len(workers))
		if err == nil {
			for n, w := range workers {
				if bases[n] != "" {
					diffs[n] = truncateHeadTail(git.WorkerDiff(ctx, w.Path, bases[n]), flowDepReportLimit)
				}
			}
		}
		a.runOnUI(func() {
			if !a.flowInRuns(f) {
				return
			}
			if resolutionFailed {
				f.State, f.Error = "conflict", err.Error()
				if errors.Is(err, git.ErrIntegrationConflict) {
					f.Error = a.t("flow.resolutionChanged")
				}
				a.flowTransition(f)
				return
			}
			if err != nil {
				a.flowFailure(f, err)
				return
			}
			for n, i := range workerSteps {
				stepAt(f, i).WorkerDiff = diffs[n]
			}
			delete(a.flow.deliveryDrafts, f)
			if len(workers) > 0 && f.Steps[flowFix].ThreadID != "" {
				rememberFlowThread(f, f.Steps[flowFix].ThreadID)
				f.Steps[flowFix] = config.FlowStep{}
				f.RepairOwner = ""
			}
			f.State = "integrate"
			if len(workers) > 0 && len(f.Tasks) > 0 {
				for _, i := range wave {
					f.Tasks[i-firstTask].Integrated = true
					f.Tasks[i-firstTask].DiffStat = stat
				}
				if f.IntegrationTask != "" {
					f.IntegrationTask = ""
					f.State, f.Phase = "build", "build"
					a.scheduleWorkers(f)
					return
				}
				if len(readyWorkers(f)) > 0 {
					a.startFlow(f, "build")
					return
				}
			}
			// Reset single-round quota fallbacks before entering a fresh verification cycle.
			f.Steps[flowTest].Backup = ""
			f.Steps[flowReview].Backup = ""
			f.State = "verify"
			a.verifyFlow(f)
		})
	}()
}

func (a *App) mergeFlow(f *config.Flow) {
	if a.flowBusy(f) || f.State != "merge" || f.Reviewed == "" {
		return
	}
	repo := a.repoByID(f.RepoID)
	if repo == nil {
		a.flowFailure(f, errors.New(a.t("flow.repoRequired")))
		return
	}
	root, base := repo.Path, f.Base
	target, rev := a.flowCheckout(f, 0), f.Reviewed
	f.State = "merging"
	f.Phase = "merge"
	f.Error = ""
	a.flowTransition(f)
	ctx := a.flowCtx()
	go func() {
		err := git.FastForwardBranch(ctx, root, base, target, rev)
		a.runOnUI(func() {
			if !a.flowInRuns(f) {
				return
			}
			if err != nil {
				a.flowFailure(f, err)
				return
			}
			f.State = "merged"
			a.flowTransition(f)
		})
	}()
}
