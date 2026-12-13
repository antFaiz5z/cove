package coveui

import (
	"errors"
	"slices"
	"strings"

	"cove/internal/agent"
	"cove/internal/config"
	"cove/internal/git"
)

func (a *App) flowStatus(f *config.Flow) string {
	if f.Archived {
		return "archived"
	}
	for i := range firstTask + len(f.Tasks) {
		step := stepAt(f, i)
		if !step.Running {
			continue
		}
		th := a.threadByID(step.ThreadID)
		if th == nil {
			return "blocked"
		}
		if state := th.actionState(); state != "" {
			return state
		}
	}
	return f.State
}

func (th *Thread) actionState() string {
	if th.pendingApproval() != nil {
		return "authorize"
	}
	if th.Status == StatusWaiting {
		return "input"
	}
	if m := th.runningMessage; m != nil {
		for _, q := range m.LiveQuestions {
			// Dismissed questions stay in the transcript without a submitted answer.
			if !q.Submitted && (q.backgroundPending || q.Responder != nil && q.Responder.Pending()) {
				return "input"
			}
		}
	}
	return ""
}

func flowRunning(f *config.Flow) bool {
	for i := range firstTask + len(f.Tasks) {
		step := stepAt(f, i)
		if step.Running {
			return true
		}
	}
	return false
}

func (a *App) flowBusy(f *config.Flow) bool {
	if d := a.flow.deliveryDrafts[f]; d != nil && d.loading {
		return true
	}
	for i := range firstTask + len(f.Tasks) {
		s := stepAt(f, i)
		if th := a.threadByID(s.ThreadID); th != nil && (th.RunHandle != nil || th.pendingApproval() != nil || a.isRemovingWorktree(th)) {
			return true
		}
	}
	return f.State == "delivering" || f.State == "checking" || flowRunning(f) || f.State == "queued" || f.State == "merging"
}

func (a *App) flowCheckout(f *config.Flow, i int) git.Checkout {
	if th := a.threadByID(stepAt(f, i).ThreadID); th != nil {
		return git.Checkout{Path: th.WorktreePath, Branch: th.Branch}
	}
	return git.Checkout{}
}

// An unrelated turn can finish before the repair. Checking only for active
// runs at commit time would then silently include the other turn's changes.
func (a *App) invalidateRepairGrants(path string) {
	if path == "" {
		return
	}
	for f := range a.flow.autoFix {
		if a.flowCheckout(f, flowFix).Path == path {
			delete(a.flow.autoFix, f)
			if a.canSyncSignals() {
				bumpSig(a.sig.flowRev)
			}
		}
	}
}

func (a *App) startFlow(f *config.Flow, phase string) {
	a.startFlowTurn(f, phase, "")
}

func (a *App) startFlowTurn(f *config.Flow, phase, approvedHead string) {
	a.prepareFlowTurn(f, phase, approvedHead, nil)
}

func (a *App) prepareFlowTurn(f *config.Flow, phase, approvedHead string, selected []int) {
	if f.Archived || f.State == "cancelled" || flowRunning(f) {
		return
	}
	delete(a.flow.autoFix, f)
	if phase == "fix" && !repairable(f, f.RepairOwner) {
		f.RepairOwner = ""
		f.State = "revise"
		a.flowTransition(f)
		return
	}
	if a.flowBusy(f) {
		// A manual turn on a sibling can overlap an automatic handoff.
		// Preserve the next phase so the user can retry without repeating the last one.
		f.State, f.Phase, f.Error = "paused", phase, a.t("confirm.worktreeBusy")
		a.flowTransition(f)
		return
	}
	if f.Advice != "" {
		return
	}
	if phase == "build" && pendingHelp(f) {
		phase = "assist"
	}
	if phase == "assist" {
		if !pendingHelp(f) {
			return
		}
		f.AdviceFor = nil
		f.Phase = phase
	}
	var jobs []int
	switch phase {
	case "plan", "split", "assist":
		if agent.CoordinatorMode(agent.Provider(stepRole(f, flowPlan).Provider)) == "" {
			f.Phase = phase
			a.flowFailure(f, errors.New(a.t("flow.unsupportedCoordinator")))
			return
		}
		jobs = []int{flowPlan}
	case "build":
		// Direct launch from a chat or a saved board draft uses only its roster.
		if len(f.Tasks) == 0 && len(f.Workers) > 0 {
			f.Tasks = a.teamTasks(f.Workers)
		}
		for _, i := range readyWorkers(f) {
			if (selected == nil || slices.Contains(selected, i)) && !workerFinished(stepAt(f, i)) {
				jobs = append(jobs, i)
			}
		}
	case "test":
		jobs = []int{flowTest}
	case "review":
		jobs = []int{flowReview}
	case "fix":
		jobs = []int{flowFix}
	case "integrate", "checkpoint", "merge", "verify":
		// Retrying a Git operation must not reuse authorization from a previous run.
		f.Error = ""
		f.State = phase
		a.flowTransition(f)
		return
	default:
		return
	}
	if a.budgetReached(f) {
		f.State, f.Phase, f.Error = "paused", phase, a.t("flow.budgetHit")
		a.flowTransition(f)
		return
	}
	if len(jobs) == 0 {
		return
	}

	repo := a.repoByID(f.RepoID)
	if repo == nil || repo.IsDemo || repo.NonGit || a.Runner == nil {
		a.flowFailure(f, errors.New(a.t("flow.repoRequired")))
		return
	}
	for _, i := range jobs {
		if !a.canSelectAgent(Provider(stepRole(f, i).Provider)) {
			a.flowFailure(f, errors.New(a.t("flow.agentRequired")))
			return
		}
	}
	if phase == "fix" && f.Phase != "fix" && f.Steps[flowFix].RerunRole != nil {
		rememberFlowThread(f, f.Steps[flowFix].ThreadID)
		f.Steps[flowFix] = config.FlowStep{}
	}
	if phase == "fix" && f.Phase == "verify" && f.Error != "" {
		if a.flow.verifyErrors == nil {
			a.flow.verifyErrors = map[*config.Flow]string{}
		}
		if a.flow.verifyErrors[f] == "" {
			a.flow.verifyErrors[f] = strings.TrimSpace(strings.Join(flowCommands(f), "\n") + "\n" + f.Error)
		}
	}
	// Only clear per-worker pause/error holds after all pre-flight checks pass.
	if phase == "build" {
		for _, i := range jobs {
			stepAt(f, i).Hold, stepAt(f, i).Problem = "", ""
		}
	}
	f.Phase = phase
	root, base, setup := repo.Path, f.Base, a.RunSetupScript
	continuation, diverged := f.ContinueSHA, a.t("team.diverged")
	baseSHA, autonomy := f.BaseSHA, f.Autonomy
	// Pin the checkout separately from permission to commit. A retry after a
	// failed preflight must recheck the same revision before handing it to a worker.
	checkFix := phase == "fix" && (f.Reviewed != "" || approvedHead != "")
	// Check the integration tree only before initial delegation. Later waves
	// intentionally descend from the integrated commits of earlier workers.
	firstWave := phase == "build" && len(f.Tasks) > 0 && !slices.ContainsFunc(f.Tasks, func(t config.FlowTask) bool { return t.Integrated })
	checkPlan := baseSHA != "" && (phase == "plan" || phase == "split" || firstWave)
	planChanged := a.t("flow.planChanged")
	trees := make([]git.Checkout, firstTask+len(f.Tasks))
	create := make([]bool, len(trees))
	for i := range trees {
		if i != 0 && (phase != "build" || !slices.Contains(jobs, i)) {
			continue
		}
		trees[i] = a.flowCheckout(f, i)
		if trees[i].Path == "" {
			if stepAt(f, i).ThreadID != "" {
				a.flowFailure(f, errors.New(a.t("flow.missing")))
				return
			}
			slug := stepSlug(f, i)
			trees[i] = git.Checkout{Path: a.computeWorktreePath(*repo, slug), Branch: "task/" + slug}
			create[i] = true
		}
	}
	f.State = "queued"
	f.Error = ""
	a.flowTransition(f)
	ctx := a.flowCtx()
	go func() {
		var err error
		ready := make([]bool, len(trees))
		starts := make([]string, len(trees))
		var rev, origin string
		for i, t := range trees {
			if t.Path == "" {
				continue
			}
			if create[i] {
				var start string
				if i == flowPlan {
					start, err = git.BranchHead(ctx, root, base)
					if err == nil && continuation != "" {
						switch {
						case git.IsAncestor(ctx, root, continuation, start):
							// The previous result is already in the selected branch.
						case git.IsAncestor(ctx, root, start, continuation):
							start = continuation
						default:
							err = errors.New(diverged)
						}
					}
					origin = start
				} else if checkPlan {
					// Every first-wave checkout must use the same validated commit.
					start = baseSHA
				} else {
					start, err = trees[flowPlan].CleanHead(ctx)
				}
				if err != nil {
					break
				}
				starts[i] = start
				runSetup := setup
				if i != flowPlan {
					approvedBase := baseSHA
					if approvedBase == "" {
						approvedBase = origin
					}
					runSetup = allowFlowWorktreeSetup(setup, autonomy, approvedBase, start)
				}
				trees[i].Branch, trees[i].Path, _, err = git.CreateWorktree(ctx, root, t.Path, t.Branch, start, runSetup)
				if err != nil {
					break
				}
			}
			if err = trees[i].Validate(ctx, root); err != nil {
				break
			}
			if i == flowPlan && checkPlan {
				rev, err = trees[i].CleanHead(ctx)
				if err == nil && rev != baseSHA {
					err = errors.New(planChanged)
				}
				if err != nil {
					break
				}
			}
			ready[i] = true
		}
		if err == nil && (phase == "test" || phase == "review" || checkFix) {
			rev, err = trees[0].CleanHead(ctx)
		}
		var reviewedFiles *int
		if err == nil && phase == "review" && baseSHA != "" {
			if count, e := git.ChangedFileCount(ctx, root, baseSHA, rev); e == nil {
				reviewedFiles = &count
			}
		}
		a.runOnUI(func() {
			if a.flow.closed || f.State != "queued" || !slices.Contains(a.flow.runs, f) {
				return
			}
			if a.repoByID(f.RepoID) == nil {
				a.flowFailure(f, errors.New(a.t("flow.repoRequired")))
				return
			}
			if ready[flowPlan] && create[flowPlan] {
				f.BaseSHA = origin
			}
			for i, ok := range ready {
				if ok && create[i] {
					a.flowThread(f, i, trees[i])
					if i != flowPlan {
						stepAt(f, i).WorkerBase = starts[i]
					}
				}
			}
			if err != nil {
				a.flowFailure(f, err)
				return
			}
			// A user may have opened the same session while Git was preparing a worktree.
			for _, i := range jobs {
				if th := a.threadByID(stepAt(f, i).ThreadID); th != nil && (th.RunHandle != nil || a.isRemovingWorktree(th) || th.pendingApproval() != nil) {
					a.flowFailure(f, errors.New(a.t("confirm.worktreeBusy")))
					return
				}
			}
			if phase == "fix" {
				if checkFix || f.Steps[flowFix].RerunRole != nil {
					for _, other := range a.Threads {
						if other.WorktreePath == trees[0].Path && (other.RunHandle != nil || other.pendingApproval() != nil) {
							a.flowFailure(f, errors.New(a.t("confirm.worktreeBusy")))
							return
						}
					}
				}
				if checkFix && (rev != f.Reviewed || approvedHead != "" && rev != approvedHead) {
					a.flowFailure(f, errors.New(a.t("flow.changed")))
					return
				}
				f.CheckedSHA, f.Reviewed = "", ""
			}
			if phase == "review" && rev != f.Reviewed {
				f.Phase = "test"
				a.flowFailure(f, errors.New(a.t("flow.changed")))
				return
			}
			if phase == "test" && len(flowCommands(f)) > 0 && rev != f.CheckedSHA {
				f.State, f.Phase, f.Error = "verify", "verify", a.t("flow.changed")
				a.flowTransition(f)
				return
			}
			if phase == "test" {
				f.Steps[flowReview].Done = false
				f.Steps[flowReview].ReportID = ""
				f.Reviewed = rev
				f.ReviewedFiles = nil
			}
			if phase == "review" {
				f.ReviewedFiles = reviewedFiles
			}
			f.State = phase
			if phase == "build" {
				a.scheduleWorkers(f)
				return
			}
			i := jobs[0]
			th := a.flowThread(f, i, trees[0])
			stepAt(f, i).Running = true
			if i == flowPlan {
				f.ToolPlan = ""
			}
			if phase != "assist" {
				stepAt(f, i).Done = false
			}
			if phase != "assist" && !(i == flowPlan && phase == "split") {
				stepAt(f, i).ReportID = ""
			}
			recordFlow(f, phase, stepTitle(a, f, i), string(th.Provider))
			msg := QueuedMessage{Text: a.flowPrompt(f, i), flowSplit: i == flowPlan && phase == "split"}
			if phase == "assist" {
				msg.displayGoal = a.t("flow.helpRequest") + "\n" + helpSummary(f)
			}
			if i == flowPlan && phase == "plan" {
				msg.displayGoal = f.Goal
			}
			a.dispatchQueuedMessage(nil, th, msg)
			if approvedHead != "" && th.runningMessage != nil && stepAt(f, i).Running {
				if a.flow.autoFix == nil {
					a.flow.autoFix = make(map[*config.Flow]repairGrant)
				}
				a.flow.autoFix[f] = repairGrant{approvedHead, th.runningMessage}
			}
			a.flowTransition(f)
		})
	}()
}

func (a *App) flowThread(f *config.Flow, i int, tree git.Checkout) *Thread {
	role := stepRole(f, i)
	provider := Provider(role.Provider)
	if th := a.threadByID(stepAt(f, i).ThreadID); th != nil && th.Provider == provider && th.ModelID == role.Model {
		th.Effort = role.Effort
		return th
	}
	mode := agent.NormalizePermissionMode(agent.Provider(provider), a.DefaultModes[provider])
	if i == flowPlan || i == flowReview {
		// Read-only steps should run in plan/read-only mode when supported by the provider.
		mode = agent.NormalizePermissionMode(agent.Provider(provider), agent.ModePlan)
	} else if mode == agent.ModePlan || mode == agent.ModeCodexReadOnly {
		// Edit/test steps cannot proceed if the user's global default is read-only.
		mode = agent.NormalizePermissionMode(agent.Provider(provider), "")
	}
	th := &Thread{ID: a.nextID("th"), RepoID: f.RepoID, Title: taskLabel(a, f, i) + " · " + truncateRunes(f.Goal, 40),
		Branch: tree.Branch, WorktreePath: tree.Path, BaseBranch: f.Base, Workspace: WorkspaceWorktree, Status: StatusReady,
		Provider: provider, ModelLabel: modelLabelFor(provider), ModelID: role.Model, Effort: role.Effort, Mode: mode}
	a.Threads = append([]*Thread{th}, a.Threads...)
	s := stepAt(f, i)
	if s.ThreadID != "" {
		rememberFlowThread(f, s.ThreadID)
		s.Previous = s.ThreadID
	}
	s.ThreadID = th.ID
	a.publishRemoteEvent("thread.created", map[string]string{"thread_id": th.ID})
	return th
}

func (a *App) flowTurnEnded(th *Thread, m *Message) {
	if a.finishDeliveryDraft(th, m) {
		return
	}
	for _, f := range a.flow.runs {
		for i := range firstTask + len(f.Tasks) {
			step := stepAt(f, i)
			if step.ThreadID != th.ID || !step.Running || a.flow.launches[step] != nil || a.flow.taskChecks[step] != nil {
				continue
			}
			stepAt(f, i).Running = false
			grant := a.flow.autoFix[f]
			delete(a.flow.autoFix, f)
			if f.State == "cancelled" {
				a.flowTransition(f)
				return
			}
			if i == flowFix && f.Phase == "resolve" {
				// Resolution is a proposal, never a normal repair checkpoint (which stages all files).
				step.Done = m.outcome == ""
				f.State, f.Phase = "conflict", "integrate"
				if !step.Done {
					f.Error = m.lastError
					if f.Error == "" {
						f.Error = m.Text
					}
				}
				a.flowTransition(f)
				return
			}
			if i == flowPlan && (f.Phase == "assist" || f.Phase == "build") {
				if m.outcome != "" {
					a.assistanceFailed(f, m.lastError)
				} else {
					a.finishAssistance(f, m)
				}
				return
			}
			if m.outcome != "" {
				a.handleTurnFailure(f, i, m)
				return
			}
			if f.Phase == "build" && step.Help != "" {
				step.Hold = "paused"
				a.scheduleWorkers(f)
				return
			}
			if i == flowTest || i == flowReview {
				a.finishQuality(f, i, m)
				return
			}
			if i == flowPlan && f.Phase == "split" {
				text := m.Text
				if f.ToolPlan != "" {
					text = f.ToolPlan
					f.ToolPlan = ""
				}
				tasks, err := a.parseTasks(f, text)
				if err != nil {
					a.flowFailure(f, err)
					return
				}
				f.Tasks = tasks
			}
			if i >= firstTask && f.Tasks[i-firstTask].CheckCommand != "" {
				a.checkTask(f, i, th)
				return
			}
			recordFlow(f, "done", stepTitle(a, f, i), string(th.Provider))
			stepAt(f, i).Done = true
			step.Previous = ""
			step.Guidance = ""
			switch i {
			case flowPlan:
				if f.Phase == "plan" {
					// Pin the Phase 1 architecture/interface message so planned tasks receive it without split JSON.
					f.Steps[flowPlan].ReportID = m.ID
					a.startFlow(f, "split")
					return
				}
				f.State = "confirm"
			case flowFix:
				// Clear single-round repair feedback once consumed so later turns are not polluted.
				f.Feedback = ""
				f.State = "checkpoint"
				// A queued follow-up has a different message and requires a new confirmation.
				if grant.message == m && !a.flowBusy(f) {
					a.integrateApproved(f, grant.head)
					return
				}
			default:
				a.scheduleWorkers(f)
				return
			}
			a.flowTransition(f)
			return
		}
	}
}
