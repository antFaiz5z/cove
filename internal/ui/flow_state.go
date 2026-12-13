package coveui

import (
	"slices"
	"strings"

	"cove/internal/config"
)

func (a *App) newFlow(repo Repo, goal string, roles [4]config.AgentRole) *config.Flow {
	f := &config.Flow{ID: a.nextID("flow"), RepoID: repo.ID, Base: a.preferredBaseBranch(repo), Goal: strings.TrimSpace(goal), Roles: cloneRoles(roles), State: "draft", Autonomy: config.AutonomyStrict}
	recordFlow(f, f.State, "", "")
	a.flow.runs = append([]*config.Flow{f}, a.flow.runs...)
	return f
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

// UI callbacks can arrive after deletion. Only the original run may accept its result.
func (a *App) flowInRuns(f *config.Flow) bool {
	return !a.flow.closed && slices.Contains(a.flow.runs, f)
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
	a.cancelFlowCheck(f)
	a.dropFlowDiffs(f)
	delete(a.flow.prTitles, f.ID)
	delete(a.flow.deliveryDrafts, f)
	for _, prefix := range []string{"detail-" + f.ID, "inspector-" + f.ID} {
		for scope := range a.flow.diffSelected {
			if scope == prefix || strings.HasPrefix(scope, prefix+"-") {
				delete(a.flow.diffSelected, scope)
			}
		}
	}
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
