package coveui

import (
	"errors"
	"slices"

	"cove/internal/config"
	"cove/internal/git"
)

// cloneFlow isolates editor drafts and asynchronous preference writes from live state.
func cloneFlow(f *config.Flow) config.Flow {
	snapshot := *f
	snapshot.CheckCommands = slices.Clone(f.CheckCommands)
	snapshot.Tasks = slices.Clone(f.Tasks)
	for i, task := range f.Tasks {
		snapshot.Tasks[i].DependsOn = slices.Clone(task.DependsOn)
	}
	snapshot.Workers = slices.Clone(f.Workers)
	snapshot.Steps[flowFix].RerunRole = copyTester(f.Steps[flowFix].RerunRole)
	if f.Tester != nil {
		tester := *f.Tester
		snapshot.Tester = &tester
	}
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
