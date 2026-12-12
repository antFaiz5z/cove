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

type flowWorkspace struct {
	plan                                  []planRow
	launches                              map[*config.FlowStep]*int
	prTitle                               *ui.Signal[string]
	check                                 *ui.Signal[string]
	checks                                map[*config.Flow]context.CancelFunc
	roles                                 []config.AgentRole
	runs                                  []*config.Flow
	page                                  string
	selected                              *config.Flow
	detailFromInbox                       bool
	inboxCategory                         *ui.Signal[int]
	name, prompt, model, search, feedback *ui.Signal[string]
	role                                  config.AgentRole
	inlineRole                            bool
	draft                                 config.Flow
	filter, project                       string
	list                                  bool
	closed                                bool
}

func (a *App) savedFlows() []config.Flow {
	out := make([]config.Flow, 0, len(a.flow.runs))
	// Dependency lists are immutable. Snapshot mutable task progress before async writes.
	for _, f := range a.flow.runs {
		snapshot := *f
		snapshot.Tasks = slices.Clone(f.Tasks)
		out = append(out, snapshot)
	}
	return out
}

func (a *App) restoreFlows(p config.Preferences) {
	a.flow = flowWorkspace{roles: slices.Clone(p.AgentRoles)}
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
		a.flow.runs = append(a.flow.runs, &f)
	}
}

func (a *App) newFlow(repo Repo, goal string, roles [4]config.AgentRole) *config.Flow {
	f := &config.Flow{ID: a.nextID("flow"), RepoID: repo.ID, Base: a.preferredBaseBranch(repo), Goal: strings.TrimSpace(goal), Roles: roles, State: "draft"}
	a.flow.runs = append([]*config.Flow{f}, a.flow.runs...)
	return f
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
	a.flowChanged()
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
	instruction := "task"
	if i < firstTask {
		instruction = flowSteps[i]
	}
	parts := []string{a.t("flow.instruction." + instruction), role.Prompt, f.Goal, f.Feedback}
	if i >= firstTask {
		parts[2] = a.t("flow.reference") + "\n" + f.Goal
	}
	dependencies := [6][]int{
		flowFront: {flowPlan}, flowBack: {flowPlan},
		flowReview: {flowTest}, flowFix: {flowTest, flowReview},
	}
	if i == flowTest || i == flowReview || i == flowFix {
		parts = append(parts, taskSummary(f))
		if i == flowFix {
			parts = append(parts, f.RepairOwner)
		} else {
			parts = append(parts, a.t("flow.verdict"))
		}
	}
	if i == flowReview && f.BaseSHA != "" {
		parts = append(parts, "git diff "+f.BaseSHA+"..."+f.Reviewed)
	}
	if f.Phase == "split" {
		parts[0] = a.taskContract()
		dependencies[flowPlan] = []int{flowPlan}
	}
	var deps []int
	if i >= firstTask {
		// The approved plan can differ from the original JSON in the planning session.
		for _, id := range f.Tasks[i-firstTask].DependsOn {
			deps = append(deps, ownerIndex(f, id))
		}
	} else if i == flowTest {
		deps = append(workerIndexes(f), flowFix)
	} else {
		deps = dependencies[i]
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
				if m := th.Messages[k]; !m.IsUser && m.Text != "" {
					parts = append(parts, stepTitle(a, f, j)+"\n"+truncateRunes(m.Text, 10000))
					break
				}
			}
		}
	}
	// Keep the approved assignment last. A sibling's instructions are not this worker's scope.
	if i >= firstTask {
		parts = append(parts, a.t("flow.scope")+"\n"+stepTitle(a, f, i))
	}
	return strings.Join(parts, "\n\n")
}

func (a *App) startFlow(f *config.Flow, phase string) {
	if a.flowBusy(f) || f.Archived || f.State == "cancelled" {
		return
	}
	var jobs []int
	switch phase {
	case "plan", "split":
		jobs = []int{flowPlan}
	case "build":
		for _, i := range readyWorkers(f) {
			if !workerFinished(stepAt(f, i)) {
				stepAt(f, i).Hold, stepAt(f, i).Problem = "", ""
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
		a.flowChanged()
		return
	default:
		return
	}
	if len(jobs) == 0 {
		return
	}
	f.Phase = phase
	if phase == "fix" {
		f.CheckedSHA = ""
		f.Reviewed = ""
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
	root, base, setup := repo.Path, f.Base, a.RunSetupScript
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
	a.flowChanged()
	go func() {
		ctx := context.Background()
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
					origin = start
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
			ready[i] = true
		}
		if err == nil && (phase == "test" || phase == "review") {
			rev, err = trees[0].CleanHead(ctx)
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
			if phase == "review" && rev != f.Reviewed {
				f.Phase = "test"
				a.flowFailure(f, errors.New(a.t("flow.changed")))
				return
			}
			if phase == "test" && f.CheckCommand != "" && rev != f.CheckedSHA {
				f.State, f.Phase, f.Error = "verify", "verify", a.t("flow.changed")
				a.flowChanged()
				return
			}
			if phase == "test" {
				f.Steps[flowReview].Done = false
				f.Reviewed = rev
			}
			f.State = phase
			if phase == "build" {
				a.scheduleWorkers(f)
				return
			}
			i := jobs[0]
			th := a.flowThread(f, i, trees[0])
			stepAt(f, i).Running = true
			stepAt(f, i).Done = false
			a.dispatchPromptToThread(nil, th, a.flowPrompt(f, i), nil, nil)
			a.flowChanged()
		})
	}()
}

func (a *App) flowThread(f *config.Flow, i int, tree git.Checkout) *Thread {
	role := stepRole(f, i)
	provider := Provider(role.Provider)
	if th := a.threadByID(stepAt(f, i).ThreadID); th != nil && th.Provider == provider && th.ModelID == role.Model {
		return th
	}
	th := &Thread{ID: a.nextID("th"), RepoID: f.RepoID, Title: stepTitle(a, f, i) + " · " + truncateRunes(f.Goal, 40),
		Branch: tree.Branch, WorktreePath: tree.Path, BaseBranch: f.Base, Workspace: WorkspaceWorktree, Status: StatusReady,
		Provider: provider, ModelLabel: modelLabelFor(provider), ModelID: role.Model, Mode: agent.NormalizePermissionMode(agent.Provider(provider), a.DefaultModes[provider])}
	a.Threads = append([]*Thread{th}, a.Threads...)
	s := stepAt(f, i)
	if s.ThreadID != "" {
		s.Previous = s.ThreadID
	}
	s.ThreadID = th.ID
	a.publishRemoteEvent("thread.created", map[string]string{"thread_id": th.ID})
	return th
}

func (a *App) flowTurnEnded(th *Thread, m *Message) {
	for _, f := range a.flow.runs {
		for i := range firstTask + len(f.Tasks) {
			step := stepAt(f, i)
			if step.ThreadID != th.ID || !step.Running {
				continue
			}
			stepAt(f, i).Running = false
			if f.State == "cancelled" {
				a.flowChanged()
				return
			}
			if m.outcome != "" {
				a.handleTurnFailure(f, i, m)
				return
			}
			if i == flowTest || i == flowReview {
				a.finishQuality(f, i, m.Text)
				return
			}
			if i == flowPlan && f.Phase == "split" {
				tasks, err := a.parseTasks(f, m.Text)
				if err != nil {
					a.flowFailure(f, err)
					return
				}
				f.Tasks = tasks
			}
			stepAt(f, i).Done = true
			step.Previous = ""
			switch i {
			case flowPlan:
				if f.Phase == "plan" {
					a.startFlow(f, "split")
					return
				}
				f.State = "confirm"
			case flowFix:
				f.State = "checkpoint"
			default:
				a.scheduleWorkers(f)
				return
			}
			a.flowChanged()
			return
		}
	}
}

func (a *App) pauseFlow(f *config.Flow, state string) {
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
	a.flowChanged()
}

func (a *App) integrateFlow(f *config.Flow) {
	if (f.State != "integrate" && f.State != "checkpoint") || a.flowBusy(f) {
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
	f.State = "merging"
	f.Error = ""
	a.flowChanged()
	go func() {
		ctx := context.Background()
		err := target.Validate(ctx, root)
		if err == nil {
			if workers == nil {
				_, err = git.Commit(ctx, target.Path, target.Branch, "fix: address review feedback", false)
			} else {
				err = git.Integrate(ctx, target, workers)
			}
		}
		a.runOnUI(func() {
			if a.flow.closed {
				return
			}
			if err != nil {
				a.flowFailure(f, err)
				return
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
	base := git.Checkout{Path: repo.Path, Branch: f.Base}
	target, rev := a.flowCheckout(f, 0), f.Reviewed
	f.State = "merging"
	f.Phase = "merge"
	f.Error = ""
	a.flowChanged()
	go func() {
		err := git.FastForward(context.Background(), base, target, rev)
		a.runOnUI(func() {
			if a.flow.closed {
				return
			}
			if err != nil {
				a.flowFailure(f, err)
				return
			}
			f.State = "merged"
			a.flowChanged()
		})
	}()
}
