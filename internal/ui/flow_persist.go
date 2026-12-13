package coveui

import (
	"errors"
	"slices"

	"cove/internal/config"
	"cove/internal/git"
)

func cloneRoles(roles [4]config.AgentRole) [4]config.AgentRole {
	for i := range roles {
		roles[i] = roles[i].Clone()
	}
	return roles
}

func cloneWorkers(workers []config.TeamWorker) []config.TeamWorker {
	out := slices.Clone(workers)
	for i := range out {
		out[i].Role = out[i].Role.Clone()
	}
	return out
}

func cloneTasks(tasks []config.FlowTask) []config.FlowTask {
	out := slices.Clone(tasks)
	for i, t := range tasks {
		out[i].Role = t.Role.Clone()
		out[i].ScopePaths = slices.Clone(t.ScopePaths)
		out[i].DependsOn = slices.Clone(t.DependsOn)
	}
	return out
}

// cloneFlow isolates editor drafts and asynchronous preference writes from live state.
func cloneFlow(f *config.Flow) config.Flow {
	snapshot := *f
	snapshot.CheckCommands = slices.Clone(f.CheckCommands)
	snapshot.Roles = cloneRoles(f.Roles)
	snapshot.Tasks = cloneTasks(f.Tasks)
	snapshot.Workers = cloneWorkers(f.Workers)
	snapshot.Steps[flowFix].RerunRole = copyTester(f.Steps[flowFix].RerunRole)
	snapshot.Tester = copyTester(f.Tester)
	if f.ReviewedFiles != nil {
		count := *f.ReviewedFiles
		snapshot.ReviewedFiles = &count
	}
	snapshot.PastThreads = slices.Clone(f.PastThreads)
	snapshot.History = slices.Clone(f.History)
	return snapshot
}

func (a *App) savedFlows() []config.Flow {
	out := make([]config.Flow, 0, len(a.flow.runs))
	for _, f := range a.flow.runs {
		out = append(out, cloneFlow(f))
	}
	return out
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
