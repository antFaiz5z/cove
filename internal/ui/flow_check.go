package coveui

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"time"

	"cove/internal/agent"
	"cove/internal/config"
)

const flowCheckTimeout = 15 * time.Minute

func flowCommands(f *config.Flow) []string {
	if len(f.CheckCommands) > 0 {
		return f.CheckCommands
	}
	if f.CheckCommand != "" {
		return []string{f.CheckCommand}
	}
	return nil
}

func (a *App) verifyFlow(f *config.Flow) {
	if f.State != "verify" || f.Archived || a.flowBusy(f) {
		return
	}
	commands := slices.Clone(flowCommands(f))
	if len(commands) == 0 {
		a.startFlow(f, "test")
		return
	}
	repo := a.repoByID(f.RepoID)
	if repo == nil {
		a.flowFailure(f, errors.New(a.t("flow.repoRequired")))
		return
	}
	tree, root := a.flowCheckout(f, flowPlan), repo.Path
	ctx, cancel := context.WithTimeout(a.flowCtx(), flowCheckTimeout)
	if a.flow.checks == nil {
		a.flow.checks = map[*config.Flow]context.CancelFunc{}
	}
	a.flow.checks[f] = cancel
	f.State, f.Phase, f.CheckedSHA, f.Error = "checking", "verify", "", ""
	a.flowTransition(f)
	go func() {
		defer cancel()
		err := tree.Validate(ctx, root)
		var rev, output, command string
		if err == nil {
			rev, err = tree.CleanHead(ctx)
		}
		if err == nil {
			for _, command = range commands {
				output, err = agent.RunCheck(ctx, tree.Path, command)
				if err != nil {
					break
				}
			}
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		a.runOnUI(func() {
			a.finishFlowCheck(f, command, rev, output, err)
		})
	}()
}

func (a *App) cancelFlowCheck(f *config.Flow) {
	if cancel := a.flow.checks[f]; cancel != nil {
		cancel()
	}
	delete(a.flow.checks, f)
	delete(a.flow.verifyErrors, f)
}

func (a *App) finishFlowCheck(f *config.Flow, command, rev, output string, err error) {
	if !a.flowInRuns(f) {
		return
	}
	delete(a.flow.checks, f)
	if err != nil {
		var exit *exec.ExitError
		f.Error = strings.TrimSpace(err.Error() + "\n" + output)
		if a.flow.verifyErrors == nil {
			a.flow.verifyErrors = map[*config.Flow]string{}
		}
		a.flow.verifyErrors[f] = strings.TrimSpace(command + "\n" + f.Error)
		f.State = "verify"
		if errors.As(err, &exit) {
			f.State = "revise"
		}
		a.flowTransition(f)
		return
	}
	delete(a.flow.verifyErrors, f)
	f.CheckedSHA = rev
	f.State = "verify"
	a.startFlow(f, "test")
}

// Keep the worker slot until the check passes. A paused worker may resume
// before its old check exits, so only the current ticket can complete it.
func (a *App) checkTask(f *config.Flow, i int, th *Thread) {
	task := &f.Tasks[i-firstTask]
	step := &task.Step
	repo := a.repoByID(f.RepoID)
	tree := a.flowCheckout(f, i)
	if repo == nil || tree.Path == "" || tree.Path == a.flowCheckout(f, flowPlan).Path {
		step.Hold, step.Problem = "failed", a.t("flow.missing")
		a.scheduleWorkers(f)
		return
	}
	root, command := repo.Path, task.CheckCommand
	ctx, cancel := context.WithTimeout(a.flowCtx(), flowCheckTimeout)
	if a.flow.taskChecks == nil {
		a.flow.taskChecks = map[*config.FlowStep]*context.CancelFunc{}
	}
	a.flow.taskChecks[step] = &cancel
	step.Running = true
	a.flowTransition(f)
	go func() {
		defer cancel()
		err := tree.Validate(ctx, root)
		var output string
		validated := err == nil
		if validated {
			output, err = agent.RunCheck(ctx, tree.Path, command)
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		a.runOnUI(func() {
			if a.flow.taskChecks[step] != &cancel {
				return
			}
			delete(a.flow.taskChecks, step)
			if !a.flowInRuns(f) || !step.Running {
				return
			}
			step.Running = false
			switch {
			case a.flowCheckout(f, i) != tree || th.RunHandle != nil || th.pendingApproval() != nil || a.isRemovingWorktree(th):
				step.Hold, step.Problem = "failed", a.t("confirm.worktreeBusy")
			case err != nil:
				step.Result = nil
				step.Guidance, step.WorkerDiff, task.DiffStat = "", "", ""
				failure := strings.TrimSpace(command + "\n" + err.Error() + "\n" + output)
				var exit *exec.ExitError
				// Only a nonzero exit gets one automatic retry through the normal budget and slot gates.
				if !validated || step.CheckFailure != "" || !errors.As(err, &exit) || exit.ExitCode() <= 0 {
					step.Hold, step.Problem = "failed", failure
				}
				step.CheckFailure = failure
			default:
				step.Done = true
				step.Previous, step.Guidance, step.CheckFailure = "", "", ""
				recordFlow(f, "done", stepTitle(a, f, i), string(th.Provider))
			}
			a.scheduleWorkers(f)
		})
	}()
}
