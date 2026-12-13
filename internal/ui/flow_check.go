package coveui

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

	"cove/internal/agent"
	"cove/internal/config"
)

func (a *App) verifyFlow(f *config.Flow) {
	if f.State != "verify" || f.Archived || a.flowBusy(f) {
		return
	}
	if f.CheckCommand == "" {
		a.startFlow(f, "test")
		return
	}
	repo := a.repoByID(f.RepoID)
	if repo == nil {
		a.flowFailure(f, errors.New(a.t("flow.repoRequired")))
		return
	}
	tree, root, command := a.flowCheckout(f, flowPlan), repo.Path, f.CheckCommand
	ctx, cancel := context.WithTimeout(a.flowCtx(), 15*time.Minute)
	if a.flow.checks == nil {
		a.flow.checks = map[*config.Flow]context.CancelFunc{}
	}
	a.flow.checks[f] = cancel
	f.State, f.Phase, f.CheckedSHA, f.Error = "checking", "verify", "", ""
	a.flowTransition(f)
	go func() {
		defer cancel()
		err := tree.Validate(ctx, root)
		var rev, output string
		if err == nil {
			rev, err = tree.CleanHead(ctx)
		}
		if err == nil {
			output, err = agent.RunCheck(ctx, tree.Path, command)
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
