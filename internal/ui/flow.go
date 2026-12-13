package coveui

import (
	"context"
	"errors"
	"slices"
	"strings"

	"cove/internal/agent"
	"cove/internal/config"
	"cove/internal/git"

	"github.com/egoist/mygo/ui"
)

const (
	flowPlan = iota
	flowFront
	flowBack
	flowTest
	flowReview
	flowFix
)

var flowSteps = [6]string{"plan", "front", "back", "test", "review", "fix"}
var flowRoles = [6]int{0, 1, 2, 0, 3, 2}

type flowDiffKey struct {
	root, base, reviewed string
}

type flowWorkspace struct {
	initialMember int
	// A single user-authorized repair turn, never restored from preferences.
	autoFix         map[*config.Flow]repairGrant
	workerCap       int
	plan            []planRow
	launches        map[*config.FlowStep]*int
	prTitles        map[string]*ui.Signal[string]
	deliveryDrafts  map[*config.Flow]*deliveryDraft
	diffCache       map[flowDiffKey][]*DiffFile
	diffSelected    map[string]*ui.Signal[string]
	check           *ui.Signal[string]
	checks          map[*config.Flow]context.CancelFunc
	verifyErrors    map[*config.Flow]string
	teams           []config.SavedTeam
	roles           []config.AgentRole
	runs            []*config.Flow
	page            string
	selected        *config.Flow
	detailBack      string
	library         agentLibrary
	inboxCategory   *ui.Signal[int]
	inboxCollapsed  *ui.Signal[bool]
	inboxQuery      *ui.Signal[string]
	agentsCollapsed *ui.Signal[bool]
	boardView       *ui.Signal[int]
	pickers         map[string]*ui.Signal[bool]
	roleForm
	search          *ui.Signal[string]
	inlineRole      bool
	draft           config.Flow
	filter, project string
	list            bool
	closed          bool
	ctx             context.Context
	cancel          context.CancelFunc
}

func (a *App) flowPickerOpen(key string) *ui.Signal[bool] {
	if a.flow.pickers == nil {
		a.flow.pickers = make(map[string]*ui.Signal[bool])
	}
	sig, ok := a.flow.pickers[key]
	if !ok {
		sig = ui.NewSignal(false)
		a.flow.pickers[key] = sig
	}
	return sig
}

func (a *App) closeFlowPickers() bool {
	closed := false
	for _, sig := range a.flow.pickers {
		if sig.Peek() {
			sig.Set(false)
			closed = true
		}
	}
	return closed
}

func (a *App) flowBoardViewSig() *ui.Signal[int] {
	if a.flow.boardView == nil {
		a.flow.boardView = ui.NewSignal(0)
	}
	return a.flow.boardView
}

// Initialize on the UI thread before starting workers so Close always sees the cancel function.
func (a *App) flowCtx() context.Context {
	if a.flow.ctx == nil {
		a.flow.ctx, a.flow.cancel = context.WithCancel(context.Background())
	}
	return a.flow.ctx
}

// pauseUnattachedFlowRuns pauses any restored flow step that stayed Running
// because its backgroundRun was not reattached (e.g., daemon unavailable).
func (a *App) pauseUnattachedFlowRuns() {
	changed := false
	for _, f := range a.flow.runs {
		pausedAny := false
		for i := range firstTask + len(f.Tasks) {
			step := stepAt(f, i)
			if !step.Running {
				continue
			}
			th := a.threadByID(step.ThreadID)
			if th == nil || th.RunHandle == nil {
				step.Running = false
				step.Previous = step.ThreadID
				if f.Phase == "build" {
					step.Hold = "paused"
				}
				pausedAny = true
			}
		}
		if pausedAny {
			if f.Phase == "build" && batchComplete(f) {
				f.State = "integrate"
			} else if !flowRunning(f) {
				f.State = "paused"
			}
			recoverIdlePhase(f)
			changed = true
		}
	}
	if changed {
		a.flowChanged()
	}
}

func (a *App) savedFlows() []config.Flow {
	out := make([]config.Flow, 0, len(a.flow.runs))
	// Snapshot mutable slices and pointer fields before async preference writes.
	for _, f := range a.flow.runs {
		snapshot := *f
		snapshot.Tasks = slices.Clone(f.Tasks)
		snapshot.Workers = slices.Clone(f.Workers)
		snapshot.Tester = copyTester(f.Tester)
		snapshot.Steps[flowFix].RerunRole = copyTester(f.Steps[flowFix].RerunRole)
		snapshot.PastThreads = slices.Clone(f.PastThreads)
		snapshot.History = slices.Clone(f.History)
		out = append(out, snapshot)
	}
	return out
}

func (a *App) flowPRTitle(f *config.Flow) *ui.Signal[string] {
	if a.flow.prTitles == nil {
		a.flow.prTitles = make(map[string]*ui.Signal[string])
	}
	sig := a.flow.prTitles[f.ID]
	if sig == nil {
		sig = ui.NewSignal(truncateRunes(strings.Split(f.Goal, "\n")[0], 100))
		a.flow.prTitles[f.ID] = sig
	}
	return sig
}

func (a *App) flowDiffSelected(scope string) *ui.Signal[string] {
	if a.flow.diffSelected == nil {
		a.flow.diffSelected = make(map[string]*ui.Signal[string])
	}
	sig := a.flow.diffSelected[scope]
	if sig == nil {
		sig = ui.NewSignal("")
		a.flow.diffSelected[scope] = sig
	}
	return sig
}

func (a *App) restoreFlows(p config.Preferences) {
	a.flow = flowWorkspace{roles: slices.Clone(p.AgentRoles), workerCap: max(0, p.FlowWorkers)}
	for _, team := range cloneTeams(p.Teams) {
		if !validSavedTeam(team) || a.savedTeam(team.ID) != nil {
			continue
		}
		a.bumpSeqFromID(team.ID)
		for _, role := range teamMembers([4]config.AgentRole{0: team.Coordinator, 3: team.Reviewer}, team.Workers, team.Tester) {
			a.bumpSeqFromID(role.ID)
		}
		a.flow.teams = append(a.flow.teams, team)
	}
	for _, r := range a.flow.roles {
		a.bumpSeqFromID(r.ID)
	}
	seen := map[string]bool{}
	for _, f := range p.Flows {
		if f.ID == "" || seen[f.ID] {
			continue
		}
		seen[f.ID] = true
		a.bumpSeqFromID(f.ID)
		if th := a.threadByID(f.Steps[flowPlan].ThreadID); th != nil {
			restoreSplitMessages(th)
		}
		// Only journaled background turns can be reattached after a restart.
		if f.State == "delivering" {
			f.State = "merge"
			if f.PRNumber > 0 && f.PRHead == f.Reviewed {
				f.State = "ciWait"
			}
		}
		if f.State == "checking" {
			f.State = "verify"
		}
		if f.State == "queued" || f.State == "merging" {
			f.State = "paused"
		}
		for i := range firstTask + len(f.Tasks) {
			step := stepAt(&f, i)
			if !step.Running {
				continue
			}
			th := a.threadByID(step.ThreadID)
			if th == nil || !slices.ContainsFunc(th.Messages, func(m *Message) bool { return m.backgroundRun != nil }) {
				step.Running = false
				step.Previous = step.ThreadID
				if f.Phase == "build" {
					step.Hold = "paused"
				}
				f.State = "paused"
			}
		}
		if f.Phase == "build" && (f.State == "build" || f.State == "paused") {
			// A crash between recording the last result and updating the board
			// must not redispatch completed tasks or implicitly authorize integration.
			if batchComplete(&f) {
				f.State = "integrate"
			} else if !flowRunning(&f) {
				f.State = "paused"
				for _, i := range readyWorkers(&f) {
					s := stepAt(&f, i)
					if !workerFinished(s) && s.Hold == "" {
						s.Hold = "paused"
					}
				}
			}
		}
		recoverIdlePhase(&f)
		a.flow.runs = append(a.flow.runs, &f)
	}
}

// An older snapshot may have finished the current step without launching the
// next one. Recover to an explicit retry, never start an agent on app launch.
func recoverIdlePhase(f *config.Flow) {
	if flowRunning(f) {
		return
	}
	if f.Phase == "resolve" && (f.State == "paused" || f.State == "fix") {
		f.State, f.Phase = "conflict", "integrate"
		return
	}
	switch f.State {
	case "plan", "split", "assist", "test", "review", "fix":
		f.Phase = f.State
		if f.State == "test" && f.Steps[flowTest].Done {
			f.Phase = "review"
		}
		if f.State == "plan" && f.Steps[flowPlan].Done {
			f.Phase = "split"
		}
		f.State = "paused"
	case "build":
		f.State = "paused"
		if batchComplete(f) {
			f.State = "integrate"
		}
	}
}

func restoreCancelled(f *config.Flow) {
	f.State, f.CancelledFrom = f.CancelledFrom, ""
	if f.State == "" {
		// Old cancellations did not record a gate. Never infer approval from a checkout.
		switch {
		case f.Phase != "":
			f.State = "paused"
		case len(f.Tasks) > 0:
			f.State = "confirm"
		default:
			f.State = "pending"
		}
	}
	recoverIdlePhase(f)
}

func (a *App) newFlow(repo Repo, goal string, roles [4]config.AgentRole) *config.Flow {
	f := &config.Flow{ID: a.nextID("flow"), RepoID: repo.ID, Base: a.preferredBaseBranch(repo), Goal: strings.TrimSpace(goal), Roles: roles, State: "draft"}
	recordFlow(f, f.State, "", "")
	a.flow.runs = append([]*config.Flow{f}, a.flow.runs...)
	return f
}

func (a *App) flowTransition(f *config.Flow) {
	state := f.State
	if f.Archived {
		state = "archived"
	}
	recordFlow(f, state, "", "")
	a.flowChanged()
}

func (a *App) flowChanged() {
	if a.canSyncSignals() {
		bumpSig(a.sig.flowRev)
	}
	a.savePreferences()
	a.Sync()
}

func (a *App) flowFailure(f *config.Flow, err error) {
	f.Error = err.Error()
	f.State = "failed"
	if errors.Is(err, git.ErrIntegrationConflict) {
		f.State = "conflict"
	}
	a.flowTransition(f)
}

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

func (a *App) flowPrompt(f *config.Flow, i int) string {
	role := stepRole(f, i)
	// A rerun uses the repair checkout and session lifecycle, but the original
	// worker's scope and upstream reports, never the stale quality verdicts.
	assignment := i
	if i == flowFix && f.Steps[flowFix].RerunRole != nil {
		assignment = ownerIndex(f, f.RepairOwner)
		if assignment < 0 {
			return ""
		}
	}
	instruction := "task"
	if assignment < firstTask {
		instruction = flowSteps[assignment]
	}
	feedback := ""
	if i == flowFix {
		feedback = f.Feedback
	}
	parts := []string{a.t("flow.instruction." + instruction), role.Prompt, f.Goal, feedback}
	if assignment >= firstTask {
		parts[2] = a.t("flow.reference") + "\n" + f.Goal
	}
	if i == flowPlan && f.Phase == "assist" {
		parts[0] = assistanceBrief(f)
	}
	if f.Phase == "build" && (i == flowFront || i == flowBack || i >= firstTask) {
		parts = append(parts, "If available, use report_progress for significant milestones. If blocked, use request_help with a specific question and stop. Never claim completion while blocked.")
		if guidance := stepAt(f, i).Guidance; guidance != "" {
			parts = append(parts, a.t("flow.advice")+"\n"+guidance)
		}
	}
	if f.TeamInstructions != "" {
		parts = append(parts, a.t("team.instructions")+"\n"+f.TeamInstructions)
	}
	if f.PreviousRound != "" {
		parts[1] += "\n" + a.t("team.previous") + "\n" + f.PreviousRound + "\n"
	}
	dependencies := [6][]int{
		flowFront: {flowPlan}, flowBack: {flowPlan},
		flowReview: {flowTest}, flowFix: {flowTest, flowReview},
	}
	if assignment == flowTest || assignment == flowReview || assignment == flowFix {
		parts = append(parts, taskSummary(f))
		if i == flowFix {
			if verifyErr := a.flow.verifyErrors[f]; verifyErr != "" {
				parts = append(parts, verifyErr)
			}
			parts = append(parts, f.RepairOwner)
		} else {
			parts = append(parts, a.t("flow.verdict"))
		}
	}
	if i == flowReview && f.BaseSHA != "" {
		parts = append(parts, "git diff "+f.BaseSHA+"..."+f.Reviewed)
	}
	if i == flowPlan && f.Phase == "split" {
		parts[0] = a.taskContract(f)
		dependencies[flowPlan] = []int{flowPlan}
	}
	var deps []int
	if assignment >= firstTask {
		// Include Phase 1 architecture/interface analysis (pinned via ReportID) without leaking split JSON.
		if f.Steps[flowPlan].ReportID != "" {
			deps = append(deps, flowPlan)
		}
		// The approved plan can differ from the original JSON in the planning session.
		for _, id := range f.Tasks[assignment-firstTask].DependsOn {
			if j := ownerIndex(f, id); j >= 0 && !slices.Contains(deps, j) {
				deps = append(deps, j)
			}
		}
	} else if i == flowTest {
		deps = append(workerIndexes(f), flowFix)
	} else {
		deps = dependencies[assignment]
	}
	if previous := stepAt(f, i).Previous; previous != "" {
		parts = append(parts, a.t("flow.handoff"))
		if th := a.threadByID(previous); th != nil {
			for k := len(th.Messages) - 1; k >= 0; k-- {
				m := th.Messages[k]
				if !m.IsUser && m.Text != "" {
					parts = append(parts, truncateRunes(m.Text, 4000))
					break
				}
			}
		}
	}
	for _, j := range deps {
		if stepAt(f, j).Skipped {
			continue
		}
		if th := a.threadByID(stepAt(f, j).ThreadID); th != nil {
			for k := len(th.Messages) - 1; k >= 0; k-- {
				if m := th.Messages[k]; !m.IsUser && !m.flowSplit && m.Text != "" && (stepAt(f, j).ReportID == "" || stepAt(f, j).ReportID == m.ID) {
					parts = append(parts, stepTitle(a, f, j)+"\n"+truncateRunes(m.Text, 10000))
					break
				}
			}
		}
	}
	// Keep the approved assignment last. A sibling's instructions are not this worker's scope.
	if assignment >= firstTask {
		parts = append(parts, a.t("flow.scope")+"\n"+stepTitle(a, f, assignment))
	}
	if i == flowPlan {
		parts = append(parts, a.coordinatorBrief(f))
	}
	if needsTaskReceipt(f.Phase) {
		parts = append(parts, "If blocked or unfinished, explain why and omit the marker. Only when this step is complete, give a short report and end it with this exact standalone line:\n"+taskReceipt)
	}
	return strings.Join(parts, "\n\n")
}

type repairGrant struct {
	head    string
	message *Message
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
			a.flow.verifyErrors[f] = strings.TrimSpace(f.CheckCommand + "\n" + f.Error)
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
	baseSHA := f.BaseSHA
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
				trees[i].Branch, trees[i].Path, _, err = git.CreateWorktree(ctx, root, t.Path, t.Branch, start, setup)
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
		if err == nil && (phase == "test" || phase == "review" || approvedHead != "") {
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
				if approvedHead != "" || f.Steps[flowFix].RerunRole != nil {
					for _, other := range a.Threads {
						if other.WorktreePath == trees[0].Path && (other.RunHandle != nil || other.pendingApproval() != nil) {
							a.flowFailure(f, errors.New(a.t("confirm.worktreeBusy")))
							return
						}
					}
				}
				if approvedHead != "" && (rev != approvedHead || rev != f.Reviewed) {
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
			if phase == "test" && f.CheckCommand != "" && rev != f.CheckedSHA {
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
		Provider: provider, ModelLabel: modelLabelFor(provider), ModelID: role.Model, Mode: mode}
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
			if step.ThreadID != th.ID || !step.Running {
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
			if m.outcome != "" {
				a.handleTurnFailure(f, i, m)
				return
			}
			if i == flowPlan && f.Phase == "assist" {
				a.finishAssistance(f, m)
				return
			}
			if f.Phase == "build" && step.Help != "" {
				step.Hold = "paused"
				a.scheduleWorkers(f)
				return
			}
			if i == flowTest || i == flowReview {
				// Later manual replies must not replace the report used for acceptance.
				step.ReportID = m.ID
				a.finishQuality(f, i, m.Text)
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

func (a *App) clearFlowThreadRefs(threadID string) {
	if threadID == "" {
		return
	}
	changed := false
	for _, f := range a.flow.runs {
		if f.Source == threadID {
			f.Source = ""
			changed = true
		}
		for i := range firstTask + len(f.Tasks) {
			st := stepAt(f, i)
			if st.ThreadID == threadID {
				st.ThreadID = ""
				st.Running = false
				changed = true
			}
			if st.Previous == threadID {
				st.Previous = ""
				changed = true
			}
		}
	}
	if changed {
		a.flowChanged()
	}
}

func (a *App) deleteFlow(f *config.Flow) {
	if f == nil {
		return
	}
	for i := range firstTask + len(f.Tasks) {
		st := stepAt(f, i)
		if st.Running {
			st.Running = false
			a.stopWorker(st)
		}
	}
	delete(a.flow.autoFix, f)
	delete(a.flow.prTitles, f.ID)
	delete(a.flow.deliveryDrafts, f)
	a.flow.runs = slices.DeleteFunc(a.flow.runs, func(x *config.Flow) bool { return x == f })
	if a.flow.selected == f {
		a.flow.selected = nil
		if a.flow.page == "detail" || a.flow.page == "editPlan" {
			a.flow.page = "center"
		}
	}
	a.flowChanged()
}

func (a *App) removeFlowsForRepo(repoID string) {
	if repoID == "" {
		return
	}
	var toRemove []*config.Flow
	for _, f := range a.flow.runs {
		if f.RepoID == repoID {
			toRemove = append(toRemove, f)
		}
	}
	for _, f := range toRemove {
		a.deleteFlow(f)
	}
}

func (a *App) pauseFlow(f *config.Flow, state string) {
	delete(a.flow.autoFix, f)
	if state == "paused" {
		// Resuming a pending decision must not rerun the review or authorize a fix.
		f.PausedFinding = f.State == "revise"
	}
	if state == "cancelled" && f.State != "cancelled" {
		f.CancelledFrom = f.State
	}
	f.State = state
	for i := range firstTask + len(f.Tasks) {
		s := stepAt(f, i)
		if f.Phase == "build" && slices.Contains(readyWorkers(f), i) && !workerFinished(s) && s.Hold == "" {
			s.Hold = "paused"
		}
		if !s.Running {
			continue
		}
		// Detach before Stop emits cancellation so a sibling that completed independently stays done.
		s.Running = false
		s.Previous = s.ThreadID
		a.stopWorker(s)
	}
	if state == "paused" && f.Phase == "resolve" {
		recoverIdlePhase(f)
	}
	a.flowTransition(f)
	a.refillWorkers(f)
}

func (a *App) integrateFlow(f *config.Flow) {
	a.integrateApproved(f, "")
}

func (a *App) integrateApproved(f *config.Flow, approvedHead string) {
	a.integrateBatch(f, approvedHead, nil)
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
	wave := readyWorkers(f)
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
				if !a.flow.closed {
					f.State, f.Error = "checkpoint", a.t("flow.changed")
					a.flowTransition(f)
				}
			})
			return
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
		a.runOnUI(func() {
			if a.flow.closed {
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
			if a.flow.closed {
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
