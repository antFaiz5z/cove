package coveui

import (
	"regexp"
	"slices"
	"strings"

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

func heldWorkers(f *config.Flow) []int {
	if f.Phase != "build" || f.Archived || f.Advice != "" || pendingHelp(f) {
		return nil
	}
	switch f.State {
	case "build", "failed", "paused", "quota":
	default:
		return nil
	}
	var held []int
	for _, i := range readyWorkers(f) {
		s := stepAt(f, i)
		if s.Hold != "" && !workerFinished(s) && !s.Running {
			held = append(held, i)
		}
	}
	return held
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
	if cancel := a.flow.taskChecks[s]; cancel != nil {
		delete(a.flow.taskChecks, s)
		(*cancel)()
		return
	}
	if a.flow.launches[s] != nil {
		delete(a.flow.launches, s)
		return
	}
	if th := a.threadByID(s.ThreadID); th != nil && th.RunHandle != nil {
		a.stopThreadRun(th, th.runningMessage)
	}
}

// Replaying a failed worker prompt as an ordinary chat message would leave
// the scheduler waiting, even if the retry completes successfully.
func (a *App) retryInterruptedStep(th *Thread) bool {
	for _, f := range a.flow.runs {
		if f.Archived || f.State == "cancelled" {
			continue
		}
		if f.Phase == "build" {
			for _, i := range heldWorkers(f) {
				if stepAt(f, i).ThreadID == th.ID {
					a.resumeWorker(f, i)
					return true
				}
			}
			continue
		}
		if f.State != "failed" && f.State != "quota" && f.State != "paused" || f.PausedFinding {
			continue
		}
		i := slices.Index(flowSteps[:], f.Phase)
		if f.Phase == "split" || f.Phase == "assist" {
			i = flowPlan
		}
		if i >= 0 && f.Steps[i].ThreadID == th.ID {
			if a.flowBusy(f) {
				a.toast(a.t("confirm.worktreeBusy"))
			} else {
				a.startFlow(f, f.Phase)
			}
			return true
		}
	}
	return false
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
	f.Phase = "build"
	if step.ThreadID == "" && a.flowCheckout(f, flowPlan).Path == "" && !flowRunning(f) {
		// Preparation normally clears every hold. A restart before the first
		// checkout still needs the base validation, scoped to this one task.
		a.prepareFlowTurn(f, "build", "", []int{i})
		return
	}
	step.Hold, step.Problem = "", ""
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

// allowFlowWorktreeSetup disables repository setup scripts for downstream
// checkouts auto-dispatched from unreviewed commits under auto_integrate so
// upstream worker edits cannot execute arbitrary shell commands unattended.
func allowFlowWorktreeSetup(runSetup bool, autonomy, baseSHA, startSHA string) bool {
	if !runSetup {
		return false
	}
	if autonomy == config.AutonomyAutoIntegrate && (baseSHA == "" || startSHA != baseSHA) {
		return false
	}
	return true
}

// A previous validation can return after pause and immediate resume.
func (a *App) beginFlowLaunch(s *config.FlowStep) *int {
	s.Running = true
	if a.flow.launches == nil {
		a.flow.launches = map[*config.FlowStep]*int{}
	}
	ticket := new(int)
	a.flow.launches[s] = ticket
	return ticket
}

func (a *App) scheduleBatch(f *config.Flow) {
	// Siblings can finish during a merge. The merge callback recomputes readiness
	// before any new checkout can read the lead HEAD.
	if f.State == "merging" || f.State == "conflict" {
		a.flowTransition(f)
		return
	}
	if f.State == "cancelled" || f.Archived || a.flow.closed {
		return
	}
	// A proposal or an uncertain answer must survive later sibling completions.
	if f.Advice != "" && f.State == "paused" {
		a.flowTransition(f)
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
	if a.integrateReady(f, wave) {
		return
	}
	if pendingHelp(f) && f.Advice == "" && !f.Steps[flowPlan].Running {
		a.startAssistance(f)
		if f.State == "paused" {
			return
		}
	}
	for _, i := range wave {
		s := stepAt(f, i)
		if s.Help != "" || s.Running || workerFinished(s) || s.Hold != "" || slots <= 0 {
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
		autonomy, baseSHA := f.Autonomy, f.BaseSHA
		slots--
		ticket := a.beginFlowLaunch(s)
		ctx := a.flowCtx()
		go func() {
			var err error
			var start string
			if needsCreate {
				start, err = leadTree.CleanHead(ctx)
				if err == nil {
					runSetup := allowFlowWorktreeSetup(setup, autonomy, baseSHA, start)
					tree.Branch, tree.Path, _, err = git.CreateWorktree(ctx, root, tree.Path, tree.Branch, start, runSetup)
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
					s.WorkerBase = start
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
					if needsCreate && f.State == "build" && f.Autonomy == config.AutonomyAutoIntegrate {
						a.scheduleBatch(f)
						return
					}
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
		a.finishBatch(f)
		return
	}
	if !flowRunning(f) {
		for _, i := range wave {
			step := stepAt(f, i)
			if !workerFinished(step) && step.Help == "" && step.Hold == "" {
				// Waiting for a global slot. A held sibling must not hide this run from refill.
				a.flowTransition(f)
				return
			}
		}
		if f.Advice != "" {
			f.State = "paused"
			a.flowTransition(f)
			return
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

// Free-form reports need a positive completion signal. A CLI can exit
// successfully with only a service notice or a truncated response.
func needsTaskReceipt(phase string) bool {
	switch phase {
	case "plan", "build", "fix", "assist":
		return true
	}
	return false
}

const taskReceipt = "COVE_TASK_DONE"

func (a *App) checkFlowCompletion(th *Thread, m *Message) {
	f, i := a.runningFlowStep(th)
	if f == nil || !needsTaskReceipt(f.Phase) || (f.Phase == "build" && stepAt(f, i).Help != "") {
		return
	}
	text := strings.TrimSpace(m.Text)
	lines := strings.Split(text, "\n")
	last := strings.Trim(strings.TrimSpace(lines[len(lines)-1]), "*_`")
	if f.Phase == "build" && i != flowPlan {
		// A tool call is provisional until the turn exits without a blocker or failure.
		report, receipt, conflict := workerReceipt(lines)
		if !conflict && (m.taskResult != nil || receipt) {
			stepAt(f, i).Result = m.taskResult
			m.Text = report
			if m.Text == "" && m.taskResult != nil {
				m.Text = m.taskResult.Summary
			}
			return
		}
	} else if last == taskReceipt && len(lines) > 1 {
		m.Text = strings.TrimSpace(strings.Join(lines[:len(lines)-1], "\n"))
		return
	}
	m.outcome = agent.TurnInterrupted
	m.lastError = a.t("flow.unconfirmed")
	if last != "" && last != taskReceipt {
		m.lastError += "\n" + truncateRunes(last, 180)
	}
}

func workerReceipt(lines []string) (report string, receipt, conflict bool) {
	marker := -1
	for i, line := range lines {
		if verdict := parseVerdictLine(line); len(verdict) > 0 && verdict[0] != "COVE_PASS" {
			return "", false, true
		}
		if i < len(lines)-3 {
			continue
		}
		clean := strings.TrimSpace(line)
		if strings.HasPrefix(clean, "⚠") {
			return "", false, true
		}
		if strings.TrimRight(strings.TrimLeft(clean, "*_`"), "*_`.!。！") == taskReceipt {
			marker = i
		}
	}
	if marker >= 0 {
		// Keep the short report requirement for text-only clients.
		receipt = strings.TrimSpace(strings.Join(lines[:marker], "\n")) != ""
		lines = slices.Delete(lines, marker, marker+1)
	}
	return strings.TrimSpace(strings.Join(lines, "\n")), receipt, false
}

var quotaStatus = regexp.MustCompile(`(?i)\b(?:http|status|error|rejected|code)[ :()=]*429\b|^429\b|\bquota\b|\brate[ _-]?limit|usage limit|额度|配额|too many requests`)

func (a *App) handleTurnFailure(f *config.Flow, i int, m *Message) {
	s := stepAt(f, i)
	reason := m.lastError
	// A cancelled split can end halfway through a JSON object.
	if reason == "" && !m.flowSplit {
		reason = m.Text
		if reason == "" {
			reason = a.t("reply.turnFailed")
		}
	}
	s.Previous = s.ThreadID
	state := "failed"

	if m.outcome == agent.TurnCancelled || m.outcome == agent.TurnInterrupted {
		state = "paused"
	} else if m.lastError != "" && quotaStatus.MatchString(m.lastError) {
		state = "quota"
		// Only the explicitly selected provider may receive a handoff, once.
		if f.Fallback != "" && s.Backup == "" && f.Fallback != stepRole(f, i).Provider && a.canSelectAgent(Provider(f.Fallback)) {
			recordFlow(f, "quota", stepTitle(a, f, i), stepRole(f, i).Provider)
			s.Backup = f.Fallback
			if f.Phase == "build" {
				a.scheduleWorkers(f)
			} else {
				a.startFlow(f, f.Phase)
			}
			return
		}
	}
	if f.Phase == "build" {
		recordFlow(f, state, stepTitle(a, f, i), stepRole(f, i).Provider)
		s.Hold, s.Problem = state, reason
		a.scheduleWorkers(f)
		return
	}
	f.State, f.Error = state, reason
	a.flowTransition(f)
}
