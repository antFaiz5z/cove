package coveui

import (
	"slices"

	"cove/internal/config"
)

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
