package coveui

import (
	"strings"

	"cove/internal/components"
	"cove/internal/config"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) flowConfirm(p components.Palette, key, label string, action func()) {
	a.flowConfirmStyled(p, key, label, false, false, action)
}

func (a *App) flowConfirmPrimary(p components.Palette, key, label string, action func()) {
	a.flowConfirmStyled(p, key, label, true, false, action)
}

func (a *App) flowConfirmDanger(p components.Palette, key, label string, action func()) {
	a.flowConfirmStyled(p, key, label, false, true, action)
}

func (a *App) flowConfirmStyled(p components.Palette, key, label string, primary, danger bool, action func()) {
	ui.Dynamic(func() {
		a.sig.sidebarRev.Get()
		armed := a.isConfirmArmed(key)
		text := label
		if armed {
			text = a.t("flow.confirmAction") + " · " + label
		}
		var btn ui.Element
		if armed && danger {
			btn = components.DangerButton(p, text, nil)
		} else if primary || armed {
			btn = components.PrimaryButton(p, text, nil)
		} else {
			btn = components.SecondaryButton(p, text, nil)
		}
		btn.Key(key).OnClick(func() {
			if !a.isConfirmArmed(key) {
				a.armConfirm(key)
				return
			}
			a.clearConfirm(key)
			action()
		})
	})
}

func (a *App) openFlowThread(id string) {
	if a.threadByID(id) == nil {
		a.toast(a.t("flow.missing"))
		return
	}
	a.goFlow("")
	a.selectThread(id)
}

func canEditAssignments(state string) bool {
	return state == "confirm" || state == "quota" || state == "failed" || state == "paused"
}

func (a *App) renderFlowDetail(p components.Palette, f *config.Flow, panel *flowConsole) {
	if f == nil {
		return
	}
	state := a.flowStatus(f)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		projectName := a.flowProjectName(f)
		ui.Text(projectName).Tooltip(projectName).Style(s.FontSize(13), s.FontWeight(components.WeightMedium), s.TextColor(p.Text), s.SingleLine(true), s.MinWidth(0))
		ui.Icon(icons.branch).Style(s.FontSize(13), s.TextColor(p.TextMuted), s.NoShrink(true))
		ui.Text(f.Base).Tooltip(f.Base).Style(s.Font(p.EffectiveMonoFont()), s.FontSize(12), s.TextColor(p.TextMuted), s.SingleLine(true), s.MinWidth(0))
		ui.Box().Style(s.Grow(1))
		if f.Source != "" {
			components.GhostButton(p, a.t("flow.source"), icons.chatIcon, p.TextSecondary, false).Key("detail-source-" + f.ID).OnClick(func() { a.openFlowThread(f.Source) })
		}
		// Keep the quick member switcher accessible in the detail header whenever the
		// bottom coordinator composer bar is hidden.
		leadTh := a.threadByID(f.Steps[flowPlan].ThreadID)
		if leadTh == nil || !canMessageStep(f, flowPlan) {
			a.renderMemberPicker(p, f, panel)
		}
		ui.Show(func() bool { return !panel.open.Get() }, func() {
			components.SecondaryButton(p, a.t("flow.showMember"), icons.split).Key("detail-show-member-" + f.ID).OnClick(func() { panel.open.Set(true) })
		})
		color := flowStateColor(p, state)
		components.Badge(flowStateBg(p, state), color, a.t("flow."+state))
	})
	goal := strings.TrimSpace(f.Goal)
	line, _, multiline := strings.Cut(goal, "\n")
	short := truncateRunes(line, 44)
	if !multiline && short == line {
		ui.Text(goal).Style(s.Width(s.Fill), s.FontSize(17), s.FontWeight(components.WeightMedium), s.TextColor(p.Text))
	} else {
		ui.Dynamic(func() {
			open := panel.goalOpen.Get()
			label := a.t("goal.expand")
			if open {
				label = a.t("goal.collapse")
			}
			ui.ButtonBase().Key("detail-goal-"+f.ID).Label(label).Tooltip(label).Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Radius(components.RadiusControl), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.SurfaceHover)), s.Focused(s.Background(p.SurfaceActive))).OnClick(func() { panel.goalOpen.Set(!open) }).Children(func() {
				if open {
					ui.Text(f.Goal).Style(s.Grow(1), s.MinWidth(0), s.FontSize(14), s.TextColor(p.Text))
				} else {
					ui.Text(short).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(17), s.FontWeight(components.WeightMedium), s.TextColor(p.Text))
				}
				components.AnimatedChevron(icons.chevronR, panel.goalOpen, 14, p.TextSecondary)
			})
		})
	}
	a.renderFlowCardBody(p, f, panel)
	// Keep the budget picker directly accessible when it blocks the next step.
	if state == "draft" || state == "paused" && a.budgetReached(f) {
		a.renderRunOptions(p, f)
	} else if a.canToggleRunOptions(f, state) {
		ui.Show(panel.options.Get, func() { a.renderRunOptions(p, f) })
	}
	if canEditAssignments(state) && f.Advice == "" {
		components.Inset(p).Style(s.Padding(12), s.Gap(7)).Children(func() { a.renderRolePickers(p, &f.Roles, f) })
	}
}

func (a *App) renderFlowGate(p components.Palette, f *config.Flow, panel *flowConsole, state string) {
	scope := panel.scope
	if scope == "" {
		scope = f.ID
	}
	if a.flow.cleaning[f] {
		agentHintText(p, a.t("confirm.worktreeRemoving"))
		return
	}
	if state == "authorize" || state == "input" {
		a.renderFlowDecision(p, f, panel, state)
		return
	}
	if state == "conflict" && f.Phase == "integrate" {
		a.renderIntegrationConflict(p, f, scope)
		return
	}
	if pendingHelp(f) {
		agentHintText(p, a.t("flow.helpRequest")+" · "+helpSummary(f))
	}
	// The results view already shows the full finding alongside its report.
	if state == "revise" && (panel.view.Get() != 2 || f.Phase == "verify") {
		a.renderFlowFinding(p, f, panel)
	}

	held := heldWorkers(f)
	showError := f.Error != "" && state != "revise"
	for _, i := range held {
		step := stepAt(f, i)
		if step.Problem == f.Error {
			showError = false
		}
		key := scope + "-held-" + stepSlug(f, i)
		ui.Column().Key(key).Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				renderProviderIcon(Provider(stepRole(f, i).Provider), 16, p)
				ui.Text(taskLabel(a, f, i)).Tooltip(stepTooltip(a, f, i)).Style(s.FontSize(13), s.TextColor(p.Text), s.MinWidth(90), s.Grow(1), s.SingleLine(true))
				a.pickWorkerRole(p, "reassign-"+key, roleSlot(f, i), f, func() { step.Backup = ""; a.savePreferences() })
				components.SecondaryButton(p, a.t("flow.retry")+" · "+workerID(f, i), nil).Key(key + "-retry").OnClick(func() { a.resumeWorker(f, i) })
			})
			if step.Problem != "" {
				ui.Text(truncateRunes(step.Problem, 240)).Tooltip(tooltipText(step.Problem)).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(p.Danger))
			}
		})
	}
	if showError {
		ui.Text(truncateRunes(f.Error, 600)).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(p.Danger))
	}
	if state == "integrate" || state == "checkpoint" {
		a.renderCommitDraft(p, f, scope)
	} else {
		a.renderFlowDelivery(p, f, state, scope)
	}
	if d := a.flow.deliveryDrafts[f]; d.matches(f) && (d.loading || d.reply != nil) {
		return
	}
	if f.CheckCommand != "" && state != "revise" {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			flowLabel(p, a.t("flow.verify"))
			ui.Text(f.CheckCommand).Style(s.Font(p.EffectiveMonoFont()), s.FontSize(12), s.TextColor(p.TextSecondary), s.MinWidth(0), s.Grow(1), s.SingleLine(true))
			if f.CheckedSHA != "" {
				ui.Text("✓ "+truncateRunes(f.CheckedSHA, 10)).Tooltip(f.CheckedSHA).Style(s.Font(p.EffectiveMonoFont()), s.TextColor(p.Success), s.FontSize(12), s.NoShrink(true))
			}
		})
	}
	// A previously integrated worker cannot safely be replayed in its old
	// checkout. Allow a manual repair on the tested tree without passing review.
	manualRepair := state == "failed" && (f.Phase == "test" || f.Phase == "review") && f.Reviewed != "" && !a.flowBusy(f)
	autoAvailable := state == "revise" && f.Phase != "verify" && repairable(f, f.RepairOwner) && f.Reviewed != ""
	fix := func() {
		if !repairable(f, f.RepairOwner) {
			a.toast(a.t("flow.owner"))
			return
		}
		// Preserve any user-entered guidance even when an automatic repair owner is selected.
		f.Feedback = strings.TrimSpace(panel.feedback.Peek())
		if (manualRepair || state == "ciFail" || f.Phase == "verify") && f.Feedback == "" {
			a.toast(a.t("flow.feedback"))
			return
		}
		head := ""
		if autoAvailable && panel.autoFix.Peek() {
			head = f.Reviewed
		}
		panel.autoFix.Set(false)
		panel.request.Set(false)
		panel.feedback.Set("")
		a.startFlowTurn(f, "fix", head)
	}
	assign := func() {
		label := a.tf("flow.assignFix", map[string]any{"name": a.flowOwnerName(f)})
		components.PrimaryButton(p, label, nil).Key(scope + "-repair-now").OnClick(fix)
	}
	if ((state == "accept" || manualRepair) && panel.request.Get()) || state == "revise" || state == "ciFail" {
		var opts []flowOption
		for _, i := range workerIndexes(f) {
			if stepAt(f, i).Skipped {
				continue
			}
			opts = append(opts, flowOption{workerID(f, i), providerDisplayName(Provider(stepRole(f, i).Provider)) + " · " + stepTitle(a, f, i)})
		}
		id := f.RepairOwner
		if !repairable(f, id) {
			id = a.t("flow.owner")
		}
		controls := ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Wrap(true), s.Align(s.Center))
		if autoAvailable {
			controls.Style(s.Justify(s.End))
		}
		controls.Children(func() {
			a.flowPicker(p, scope+"-repair-owner", id, opts, func(v string) {
				if f.RepairOwner != v {
					panel.autoFix.Set(false)
					rememberFlowThread(f, f.Steps[flowFix].ThreadID)
					f.Steps[flowFix] = config.FlowStep{}
					f.RepairOwner = v
					a.flowTransition(f)
				}
			})
			if autoAvailable {
				ui.Row().Style(s.Grow(1), s.MinWidth(210), s.Align(s.Center), s.Gap(10)).Children(func() {
					label := a.t("flow.autoFix")
					components.Switch(p, scope+"-auto-fix", panel.autoFix, label)
					ui.Text(label).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(p.TextSecondary))
				})
				assign()
			}
		})
		if autoAvailable {
			components.TextField(p, scope+"-flow-feedback", panel.feedback, a.t("flow.feedback")).OnSubmit(fix)
			return
		}
		if state != "revise" || f.Phase == "verify" || !repairable(f, f.RepairOwner) {
			components.TextField(p, scope+"-flow-feedback", panel.feedback, a.t("flow.feedback")).OnSubmit(fix)
		}

	}
	if state == "accept" || state == "merged" || state == "done" {
		a.renderFlowAcceptance(p, f, panel)
	}
	if flowRunning(f) {
		a.renderFlowActivity(p, f, panel)
	}
	switch state {
	case "integrate", "checkpoint", "merge", "conflict", "ciNone":
		ui.Text(a.t("flow.hint."+state)).Style(s.FontSize(13), s.Width(s.Fill), s.TextColor(p.TextSecondary))
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
		action := func(key string, fn func()) {
			components.SecondaryButton(p, a.t("flow."+key), nil).Key(scope + "-action-" + key).OnClick(fn)
		}
		primaryAction := func(key string, fn func()) {
			components.PrimaryButton(p, a.t("flow."+key), nil).Key(scope + "-action-" + key).OnClick(fn)
		}
		retest := func() {
			a.flowConfirm(p, scope+"-retest", a.t("flow.retest"), func() {
				if a.flowBusy(f) {
					return
				}
				f.State = "verify"
				f.Reviewed = ""
				f.Steps[flowTest].Done = false
				f.Steps[flowTest].Backup = ""
				f.Steps[flowReview].Done = false
				f.Steps[flowReview].Backup = ""
				a.verifyFlow(f)
			})
		}
		start := func() { a.startFlow(f, "build") }
		edit := func() {
			if panel.inline {
				if a.canEditPlan(f) {
					a.preparePlan(f)
					panel.editing.Set(true)
				}
				return
			}
			a.editPlan(f)
		}
		if (state == "accept" || manualRepair) && panel.request.Get() {
			ui.Box().Style(s.Grow(1))
			components.GhostButton(p, a.t("rename.cancel"), nil, p.TextSecondary, false).Key(scope + "-cancel-request").OnClick(func() { panel.request.Set(false) })
			if repairable(f, f.RepairOwner) {
				assign()
			} else {
				action("requestFix", fix)
			}
			return
		}
		if cleanupAllowed(f) && len(a.flowWorktrees(f)) > 0 {
			action("cleanupAll", func() { a.previewFlowCleanup(panel) })
		}
		switch state {
		case "archived", "cancelled":
			action("restore", func() {
				if f.Archived {
					f.Archived = false
				} else {
					restoreCancelled(f)
				}
				a.flow.filter = ""
				a.flowTransition(f)
			})
			a.flowConfirmDanger(p, scope+"-delete-flow-"+f.ID, a.t("approval.delete"), func() { a.deleteFlow(f) })
			return
		case "done", "merged":
			action("reuse", func() { a.editFlow(f, nil) })
			action("archive", func() { f.Archived = true; panel.view.Set(1); a.flowTransition(f) })
			a.flowConfirmDanger(p, scope+"-delete-flow-"+f.ID, a.t("approval.delete"), func() { a.deleteFlow(f) })
			return
		case "draft", "pending":
			action("editPlan", edit)
			action("edit", func() { a.editFlow(f, nil) })
			if len(f.Tasks) == 0 {
				action("planFirst", func() { a.startFlow(f, "plan") })
			}
			primaryAction("launch", start)
			a.flowConfirmDanger(p, scope+"-delete-flow-"+f.ID, a.t("approval.delete"), func() { a.deleteFlow(f) })
		case "confirm":
			action("editPlan", edit)
			primaryAction("approve", start)
		case "integrate", "checkpoint":
			label := a.t("flow.commitTest")
			if state == "integrate" && len(f.Tasks) > 0 {
				label = a.t("flow.continue")
			}
			a.flowConfirmPrimary(p, scope+"-integrate-"+f.ID, label, func() { a.integrateFlow(f) })
		case "delivering":
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Spinner().Label(a.t("flow.delivering")).Style(s.Width(13), s.Height(13), s.TextColor(p.Link))
				flowLabel(p, a.t("flow.delivering"))
			})
			return
		case "ciPass", "ciNone", "ciWait", "ciFail", "ciClosed":
			action("refresh", func() { a.deliverFlow(f, "refresh") })
			if state == "ciFail" {
				action("requestFix", fix)
			}
			if state == "ciPass" {
				a.flowConfirmPrimary(p, "merge-pr-"+f.ID, a.t("flow.mergePR"), func() { a.deliverFlow(f, "mergePR") })
			}
			action("finish", func() { f.State = "done"; a.flowTransition(f) })
			return
		case "merge":
			retest()
			action("finish", func() { f.State = "done"; a.flowTransition(f) })
			ui.Box().Style(s.Grow(1))
			a.flowConfirmPrimary(p, "merge-"+f.ID, a.t("flow.localMerge")+" · "+f.Base, func() { a.mergeFlow(f) })
		case "checking":
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Spinner().Label(a.t("flow.checking")).Style(s.Width(13), s.Height(13), s.TextColor(p.Link))
				flowLabel(p, a.t("flow.checking"))
			})
			return
		case "verify":
			a.flowConfirmPrimary(p, "check-"+f.ID, a.t("flow.verify"), func() { a.verifyFlow(f) })
		case "accept", "revise":
			// An unavailable test environment can recover without a code change.
			if state == "revise" && f.Phase == "test" && f.RepairOwner == "" {
				retest()
			}
			if f.Phase == "verify" {
				a.flowConfirmPrimary(p, "check-"+f.ID, a.t("flow.verify"), func() { f.State = "verify"; a.verifyFlow(f) })
			}
			if state == "accept" {
				action("requestFix", func() { panel.request.Set(true) })
				ui.Box().Style(s.Grow(1))
				action("signoff", func() { f.State = "merge"; a.flowTransition(f) })
				a.flowConfirmPrimary(p, scope+"-accept-merge-"+f.ID, a.t("flow.acceptMerge")+" · "+f.Base, func() {
					if f.State != "accept" || a.flowBusy(f) || f.Reviewed == "" {
						return
					}
					f.State = "merge"
					a.mergeFlow(f)
				})
			} else if repairable(f, f.RepairOwner) {
				ui.Box().Style(s.Grow(1))
				assign()
			} else {
				action("requestFix", fix)
			}
		case "quota", "failed", "paused", "conflict", "blocked":
			if state == "paused" && f.PausedFinding {
				primaryAction("resumeTask", func() { f.State = "revise"; f.PausedFinding = false; a.flowTransition(f) })
				return
			}
			if !a.flowBusy(f) {
				if pendingHelp(f) {
					action("dismissAdvice", func() { a.resolveAssistance(f, false) })
				} else if pausedPlan(f) {
					action("editPlan", edit)
				}
				if manualRepair {
					action("requestFix", func() { panel.autoFix.Set(false); panel.request.Set(true) })
				}
				if len(held) == 0 {
					if f.Phase != "build" && f.Phase != "" {
						flowLabel(p, a.t("flow."+f.Phase))
					}
					primaryAction("retry", func() { a.startFlow(f, f.Phase) })
				} else if len(held) > 1 {
					action("retryAll", func() { a.startFlow(f, "build") })
				}
			}
		}
		if flowRunning(f) || state == "build" || state == "queued" || state == "merging" {
			if !flowRunning(f) {
				flowLabel(p, a.t("flow."+state))
			}
		}
		if !panel.inline && panel.view.Get() == 0 && panel.open.Get() {
			i := panel.member.Get()
			if i >= 0 && i < firstTask+len(f.Tasks) && editableWorker(f, i) && stepAt(f, i).Hold == "" {
				a.renderWorkerActions(p, f, i, stepSlug(f, i)+"-active")
			}
		}
	})
}

func (a *App) renderFlowList(p components.Palette, f *config.Flow, panel *flowConsole) {
	scope := panel.scope
	if scope == "" {
		scope = f.ID
	}
	ui.ScrollView().Key(scope+"-tasks-scroll").Style(s.Width(s.Fill), s.MaxHeight(240), s.Padding(12), s.Gap(8)).Children(func() {
		order := append([]int{flowPlan}, workerIndexes(f)...)
		for _, i := range append(order, flowTest, flowReview, flowFix) {
			k := scope + "-" + stepSlug(f, i)
			step := stepAt(f, i)
			if i == flowFix && step.ThreadID == "" {
				continue
			}
			role := stepRole(f, i)
			th := a.threadByID(step.ThreadID)
			ui.Row().Key("step-"+k).Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
				renderProviderIcon(Provider(role.Provider), 16, p)
				title := taskLabel(a, f, i)
				ui.ButtonBase().Key("inspect-"+k).Label(title).Tooltip(stepTooltip(a, f, i)).Disabled(i >= firstTask && panel.run != f).Style(s.MinWidth(0), s.MaxWidth(270), s.Cursor(s.CursorPointer)).OnClick(func() { panel.inspect(i) }).Children(func() {
					ui.Text(title).Style(s.FontSize(13), s.TextColor(p.Text), s.SingleLine(true), s.MinWidth(0))
				})
				if i >= firstTask && len(f.Tasks[i-firstTask].DependsOn) > 0 {
					ui.Text("← "+strings.Join(f.Tasks[i-firstTask].DependsOn, ", ")).Style(s.TextColor(p.TextMuted), s.FontSize(11), s.SingleLine(true), s.MinWidth(0))
				}
				name := role.Name
				if name == "" {
					name = modelLabelFor(Provider(role.Provider))
				}
				ui.Text(name).Style(s.FontSize(12), s.TextColor(p.TextSecondary), s.SingleLine(true), s.MinWidth(0), s.Grow(1))
				state := nodeState(f, i)
				color := flowStateColor(p, state)
				components.Badge(flowStateBg(p, state), color, a.t("flow."+state))
				if editableWorker(f, i) {
					a.renderWorkerActions(p, f, i, k)
				} else if panel.run == f && canRerunIntegrated(f, i) {
					a.renderRerunButton(p, panel, i, "rerun-"+k, a.t("flow.rerun")+" · "+workerID(f, i))
				}
				if th != nil {
					if !editableWorker(f, i) {
						ui.Text(th.Branch).Style(s.FontSize(11), s.TextColor(p.TextMuted), s.Font(p.EffectiveMonoFont()), s.SingleLine(true), s.MinWidth(0))
					}
					if (f.Archived || f.State == "cancelled") && th.isWorktree() && (i == flowPlan || i == flowFront || i == flowBack || i >= firstTask) {
						components.SecondaryButton(p, a.t("flow.cleanup"), nil).Key("cleanup-" + k).OnClick(func() { a.requestDeleteWorktree(th); a.Sync() })
					}
					components.SecondaryButton(p, a.t("flow.session"), icons.chevronR).Key("flow-chat-" + k).OnClick(func() { a.openFlowThread(th.ID) })
				} else if step.ThreadID != "" {
					ui.Text(a.t("flow.missing")).Style(s.TextColor(p.Warning), s.FontSize(11))
				}
			})
			if step.Problem != "" {
				ui.Text(truncateRunes(step.Problem, 200)).Key("problem-"+k).Style(s.FontSize(12), s.Width(s.Fill), s.TextColor(p.Danger))
			}

		}
	})

}

func (a *App) renderWorkerActions(p components.Palette, f *config.Flow, i int, key string) {
	step := stepAt(f, i)
	if step.Running || (!workerFinished(step) && step.Hold == "") {
		components.SecondaryButton(p, a.t("flow.pause"), nil).Key("pause-" + key).OnClick(func() { a.pauseWorker(f, i) })
	} else {
		label := "resumeTask"
		if step.Done {
			label = "rerun"
		}
		components.SecondaryButton(p, a.t("flow."+label), nil).Key("resume-" + key).OnClick(func() { a.resumeWorker(f, i) })
	}
	if canSkipWorker(f, i) {
		a.flowConfirm(p, "skip-"+key, a.t("flow.skipTask"), func() { a.skipWorker(f, i) })
	}
}
