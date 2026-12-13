package coveui

import (
	"regexp"
	"slices"

	"cove/internal/agent"
	"cove/internal/config"
	"cove/internal/git"
)

func workerLimit(f *config.Flow) int {
	if f.Parallel < 1 {
		return 2
	}
	return min(12, f.Parallel)
}

func workerFinished(s *config.FlowStep) bool { return s.Done || s.Skipped }

func batchComplete(f *config.Flow) bool {
	wave := readyWorkers(f)
	return len(wave) > 0 && !slices.ContainsFunc(wave, func(i int) bool { return !workerFinished(stepAt(f, i)) })
}

func editableWorker(f *config.Flow, i int) bool {
	if f.Archived || f.Advice != "" || pendingHelp(f) || !slices.Contains(readyWorkers(f), i) {
		return false
	}
	if f.Phase == "integrate" && f.State == "failed" {
		return true
	}
	if f.Phase != "build" {
		return false
	}
	switch f.State {
	case "build", "paused", "failed", "quota", "integrate":
		return true
	}
	return false
}

func canSkipWorker(f *config.Flow, i int) bool {
	if !editableWorker(f, i) || stepAt(f, i).Running || workerFinished(stepAt(f, i)) {
		return false
	}
	for _, t := range f.Tasks {
		if slices.Contains(t.DependsOn, workerID(f, i)) {
			return false
		}
	}
	// Keep at least one real contribution in each integration batch.
	return slices.ContainsFunc(readyWorkers(f), func(j int) bool { return j != i && !stepAt(f, j).Skipped })
}

func (a *App) skipWorker(f *config.Flow, i int) {
	if !canSkipWorker(f, i) {
		return
	}
	step := stepAt(f, i)
	step.Skipped = true
	recordFlow(f, "skipped", stepTitle(a, f, i), stepRole(f, i).Provider)
	step.Hold, step.Problem = "", ""
	a.scheduleWorkers(f)
}

func (a *App) pauseWorker(f *config.Flow, i int) {
	if !editableWorker(f, i) {
		return
	}
	step := stepAt(f, i)
	if workerFinished(step) || step.Hold != "" {
		return
	}
	step.Hold = "paused"
	recordFlow(f, "paused", stepTitle(a, f, i), stepRole(f, i).Provider)
	if step.Running {
		step.Running = false
		step.Previous = step.ThreadID
		a.stopWorker(step)
	}
	a.scheduleWorkers(f)
}

func (a *App) stopWorker(s *config.FlowStep) {
	if a.flow.launches[s] != nil {
		delete(a.flow.launches, s)
		return
	}
	if th := a.threadByID(s.ThreadID); th != nil && th.RunHandle != nil {
		a.stopThreadRun(th, th.runningMessage)
	}
}

func (a *App) resumeWorker(f *config.Flow, i int) {
	if !editableWorker(f, i) {
		return
	}
	step := stepAt(f, i)
	if step.Running {
		return
	}
	if th := a.threadByID(step.ThreadID); th != nil && (th.RunHandle != nil || th.pendingApproval() != nil || a.isRemovingWorktree(th)) {
		a.toast(a.t("confirm.worktreeBusy"))
		return
	}
	if a.budgetReached(f) {
		a.toast(a.t("flow.budgetHit"))
		return
	}
	step.Done, step.Skipped = false, false
	step.Hold, step.Problem = "", ""
	f.Phase = "build"
	if step.ThreadID == "" && a.flowCheckout(f, flowPlan).Path == "" && !flowRunning(f) {
		a.startFlow(f, "build")
		return
	}
	a.scheduleWorkers(f)
}

// Worktrees for the whole batch are prepared together. Only occupy a slot
// while validating or running a job, and refill it as soon as a sibling ends.
func (a *App) scheduleWorkers(f *config.Flow) {
	a.scheduleBatch(f)
	a.refillWorkers(f)
}

func (a *App) refillWorkers(except *config.Flow) {
	for _, other := range a.flow.runs {
		if other != except && other.Phase == "build" && other.State == "build" && !other.Archived && a.workerSlots(other) > 0 {
			a.scheduleBatch(other)
		}
	}
}

func (a *App) workerSlots(f *config.Flow) int {
	slots := workerLimit(f)
	for _, i := range workerIndexes(f) {
		if stepAt(f, i).Running {
			slots--
		}
	}
	if a.flow.workerCap == 0 {
		return slots
	}
	available := a.flow.workerCap
	for _, other := range a.flow.runs {
		for _, i := range workerIndexes(other) {
			if stepAt(other, i).Running {
				available--
			}
		}
	}
	return min(slots, available)
}

func (a *App) scheduleBatch(f *config.Flow) {
	if f.State == "cancelled" || f.Archived || a.flow.closed {
		return
	}
	// Coalesce requests at a safe boundary. Do not start queued siblings
	// while an active worker is waiting for the coordinator.
	if pendingHelp(f) {
		if flowRunning(f) {
			a.flowTransition(f)
			return
		}
		a.startFlow(f, "assist")
		return
	}
	wave := readyWorkers(f)
	slots := a.workerSlots(f)
	// A budget is a dispatch gate. Do not interrupt work already in flight.
	if !batchComplete(f) && a.budgetReached(f) {
		if !flowRunning(f) {
			f.State, f.Error = "paused", a.t("flow.budgetHit")
		}
		a.flowTransition(f)
		return
	}
	f.State, f.Error = "build", ""
	for _, i := range wave {
		s := stepAt(f, i)
		if s.Running || workerFinished(s) || s.Hold != "" || slots <= 0 {
			continue
		}
		repo := a.repoByID(f.RepoID)
		tree := a.flowCheckout(f, i)
		leadTree := a.flowCheckout(f, flowPlan)
		needsCreate := false
		if tree.Path == "" {
			if s.ThreadID == "" && repo != nil && leadTree.Path != "" {
				slug := stepSlug(f, i)
				tree = git.Checkout{Path: a.computeWorktreePath(*repo, slug), Branch: "task/" + slug}
				needsCreate = true
			} else {
				s.Hold, s.Problem = "failed", a.t("flow.missing")
				continue
			}
		} else if repo == nil {
			s.Hold, s.Problem = "failed", a.t("flow.missing")
			continue
		}
		root, setup := repo.Path, a.RunSetupScript
		s.Running = true
		slots--
		// An old validation can return after pause and immediate resume.
		if a.flow.launches == nil {
			a.flow.launches = map[*config.FlowStep]*int{}
		}
		ticket := new(int)
		a.flow.launches[s] = ticket
		ctx := a.flowCtx()
		go func() {
			var err error
			if needsCreate {
				var start string
				start, err = leadTree.CleanHead(ctx)
				if err == nil {
					tree.Branch, tree.Path, _, err = git.CreateWorktree(ctx, root, tree.Path, tree.Branch, start, setup)
				}
			}
			if err == nil {
				err = tree.Validate(ctx, root)
			}
			a.runOnUI(func() {
				if a.flow.closed || a.flow.launches[s] != ticket {
					return
				}
				delete(a.flow.launches, s)
				var th *Thread
				if needsCreate && err == nil {
					th = a.flowThread(f, i, tree)
				} else {
					th = a.threadByID(s.ThreadID)
				}
				switch {
				case err != nil:
					s.Problem = err.Error()
				case th == nil || a.flowCheckout(f, i) != tree:
					s.Problem = a.t("flow.missing")
				case th.RunHandle != nil || th.pendingApproval() != nil || a.isRemovingWorktree(th):
					s.Problem = a.t("confirm.worktreeBusy")
				case a.Runner == nil || !a.canSelectAgent(Provider(stepRole(f, i).Provider)):
					s.Problem = a.t("flow.agentRequired")
				default:
					th = a.flowThread(f, i, tree)
					recordFlow(f, "build", stepTitle(a, f, i), string(th.Provider))
					a.dispatchPromptToThread(nil, th, a.flowPrompt(f, i), nil, nil)
					a.flowTransition(f)
					return
				}
				s.Running = false
				s.Hold = "failed"
				a.scheduleWorkers(f)
			})
		}()
	}
	if batchComplete(f) {
		f.State = "integrate"
	} else if !flowRunning(f) {
		for _, i := range wave {
			step := stepAt(f, i)
			if !workerFinished(step) && step.Hold == "" {
				// Waiting for a global slot. A held sibling must not hide this run from refill.
				a.flowTransition(f)
				return
			}
		}
		for _, i := range wave {
			s := stepAt(f, i)
			if s.Hold != "" && (f.State == "build" || f.State == "paused") {
				f.State, f.Error = s.Hold, s.Problem
			}
		}
	}
	a.flowTransition(f)
}

var quotaStatus = regexp.MustCompile(`(?i)\b(?:http|status|error|rejected|code)[ :()=]*429\b|^429\b|\bquota\b|\brate[ _-]?limit|usage limit|额度|配额|too many requests`)

func (a *App) handleTurnFailure(f *config.Flow, i int, m *Message) {
	s := stepAt(f, i)
	reason := m.lastError
	// A cancelled split can end halfway through a JSON object.
	if reason == "" && !m.flowSplit {
		reason = m.Text
	}
	state := "failed"

	if m.outcome == agent.TurnCancelled || m.outcome == agent.TurnInterrupted {
		state = "paused"
		s.Previous = s.ThreadID
	} else if m.lastError != "" && quotaStatus.MatchString(m.lastError) {
		state = "quota"
		// Only the explicitly selected provider may receive a handoff, once.
		if f.Fallback != "" && s.Backup == "" && f.Fallback != stepRole(f, i).Provider && a.canSelectAgent(Provider(f.Fallback)) {
			recordFlow(f, "quota", stepTitle(a, f, i), stepRole(f, i).Provider)
			s.Backup = f.Fallback
			s.Previous = s.ThreadID
			if f.Phase == "build" {
				a.scheduleWorkers(f)
			} else {
				a.startFlow(f, f.Phase)
			}
			return
		}
	}
	if f.Phase == "build" {
		s.Hold, s.Problem = state, reason
		a.scheduleWorkers(f)
		return
	}
	f.State, f.Error = state, reason
	a.flowTransition(f)
}
