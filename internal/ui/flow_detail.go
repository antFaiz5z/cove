package coveui

import (
	"strings"

	"cove/internal/components"
	"cove/internal/config"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) flowConfirm(p components.Palette, key, label string, action func()) {
	ui.Dynamic(func() {
		a.sig.sidebarRev.Get()
		armed := a.isConfirmArmed(key)
		text := label
		if armed {
			text = a.t("flow.confirmAction") + " · " + label
		}
		components.SecondaryButton(p, text, nil).Key(key).OnClick(func() {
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

func (a *App) renderFlowDetail(p components.Palette, f *config.Flow) {
	if f == nil {
		return
	}
	state := a.flowStatus(f)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
		flowLabel(p, a.flowProjectName(f))
		ui.Text(f.Base).Style(s.Font(p.EffectiveMonoFont()), s.FontSize(12), s.TextColor(p.TextMuted))
		ui.Box().Style(s.Grow(1))
		if f.Source != "" {
			components.GhostButton(p, a.t("flow.source"), icons.chatIcon, p.TextSecondary, false).OnClick(func() { a.openFlowThread(f.Source) })
		}
		color := laneColor(p, flowLane(state))
		components.Badge(color.Alpha(.12), color, a.t("flow."+state))
	})
	ui.Text(f.Goal).Style(s.Width(s.Fill), s.FontSize(16), s.TextColor(p.Text))
	if f.Error != "" {
		ui.Text(truncateRunes(f.Error, 600)).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(p.Danger))
	}
	components.Card(p).Style(s.Padding(16), s.Gap(12)).Children(func() {
		order := append([]int{flowPlan}, workerIndexes(f)...)
		for _, i := range append(order, flowTest, flowReview, flowFix) {
			k := stepSlug(f, i)
			if i < firstTask {
				k = flowSteps[i]
			}
			step := stepAt(f, i)
			if i == flowFix && step.ThreadID == "" {
				continue
			}
			role := stepRole(f, i)
			th := a.threadByID(step.ThreadID)
			ui.Row().Key("step-"+k).Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				renderProviderIcon(Provider(role.Provider), 16, p)
				ui.Text(stepTitle(a, f, i)).Tooltip(stepTitle(a, f, i)).Style(s.TextColor(p.Text), s.FontSize(13), s.SingleLine(true), s.MinWidth(0), s.MaxWidth(310))
				if i >= firstTask && len(f.Tasks[i-firstTask].DependsOn) > 0 {
					ui.Text("← "+strings.Join(f.Tasks[i-firstTask].DependsOn, ", ")).Style(s.TextColor(p.TextMuted), s.FontSize(11), s.SingleLine(true), s.MinWidth(0))
				}
				name := role.Name
				if name == "" {
					name = modelLabelFor(Provider(role.Provider))
				}
				ui.Text(name).Style(s.FontSize(12), s.TextColor(p.TextSecondary), s.SingleLine(true), s.MinWidth(0), s.Grow(1))
				if editableWorker(f, i) {
					a.renderWorkerActions(p, f, i, k)
				}
				if th != nil {
					if !editableWorker(f, i) {
						ui.Text(th.Branch).Style(s.FontSize(11), s.TextColor(p.TextMuted), s.Font(p.EffectiveMonoFont()), s.SingleLine(true), s.MinWidth(0))
					}
					if f.Archived && th.isWorktree() && (i == flowPlan || i == flowFront || i == flowBack || i >= firstTask) {
						components.SecondaryButton(p, a.t("flow.cleanup"), nil).Key("cleanup-" + k).OnClick(func() { a.openFlowThread(th.ID); a.requestDeleteWorktree(th); a.Sync() })
					}
					if step.Done {
						ui.Icon(icons.check).Style(s.FontSize(14), s.TextColor(p.Success))
					}
					if step.Running {
						ui.Icon(icons.terminal).Style(s.FontSize(14), s.TextColor(p.Link))
					}
					components.SecondaryButton(p, a.t("flow.session"), icons.chevronR).Key("flow-chat-" + k).OnClick(func() { a.openFlowThread(th.ID) })
				} else if step.ThreadID != "" {
					ui.Text(a.t("flow.missing")).Style(s.TextColor(p.Warning), s.FontSize(11))
				}
			})
			if step.Skipped && !editableWorker(f, i) {
				ui.Text(a.t("flow.skipped")).Key("skipped-"+k).Style(s.TextColor(p.TextSecondary), s.FontSize(12))
			}
			if step.Problem != "" {
				ui.Text(truncateRunes(step.Problem, 200)).Key("problem-"+k).Style(s.FontSize(12), s.Width(s.Fill), s.TextColor(p.Danger))
			}
			if th != nil && step.Done && ((i == flowPlan && len(f.Tasks) == 0) || i == flowTest || i == flowReview) && len(th.Messages) > 0 {
				ui.Text(truncateRunes(th.Messages[len(th.Messages)-1].Text, 420)).Key("result-"+k).Style(s.Width(s.Fill), s.TextColor(p.TextSecondary), s.FontSize(12))
			}
		}
	})
	a.renderFlowDelivery(p, f, state)
	if f.CheckCommand != "" {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			flowLabel(p, a.t("flow.verify"))
			ui.Text(f.CheckCommand).Style(s.Font(p.EffectiveMonoFont()), s.FontSize(12), s.TextColor(p.TextSecondary), s.MinWidth(0), s.Grow(1), s.SingleLine(true))
			if f.CheckedSHA != "" {
				ui.Text("✓ "+truncateRunes(f.CheckedSHA, 10)).Style(s.TextColor(p.Success), s.FontSize(12))
			}
		})
	}
	if state == "accept" || state == "revise" || state == "ciFail" {
		var opts []flowOption
		for _, i := range workerIndexes(f) {
			opts = append(opts, flowOption{workerID(f, i), stepTitle(a, f, i)})
		}
		id := f.RepairOwner
		if ownerIndex(f, id) < 0 {
			id = a.t("flow.owner")
		}
		flowPicker(p, "repair-owner", id, opts, func(v string) {
			if f.RepairOwner != v {
				f.Steps[flowFix] = config.FlowStep{}
				f.RepairOwner = v
				a.flowChanged()
			}
		})
		flowTextArea(p, "flow-feedback", a.flow.feedback, a.t("flow.feedback"))
	}
	if state == "confirm" || state == "draft" || state == "pending" {
		a.renderRunOptions(p, f)
	}
	if state == "confirm" || state == "quota" || state == "failed" || state == "paused" {
		components.Inset(p).Style(s.Padding(12), s.Gap(7)).Children(func() { a.renderRolePickers(p, &f.Roles, f) })
	}
	switch state {
	case "integrate", "checkpoint", "merge", "conflict", "ciNone":
		ui.Text(a.t("flow.hint."+state)).Style(s.FontSize(13), s.Width(s.Fill), s.TextColor(p.TextSecondary))
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		action := func(key string, fn func()) {
			components.SecondaryButton(p, a.t("flow."+key), nil).Key("action-" + key).OnClick(fn)
		}
		fix := func() {
			if ownerIndex(f, f.RepairOwner) < 0 {
				a.toast(a.t("flow.owner"))
				return
			}
			f.Feedback = strings.TrimSpace(a.flow.feedback.Peek())
			if (state == "ciFail" || f.Phase == "verify") && f.Feedback == "" {
				a.toast(a.t("flow.feedback"))
				return
			}
			a.startFlow(f, "fix")
		}
		start := func() { a.startFlow(f, "build") }
		switch state {
		case "archived", "cancelled":
			action("restore", func() {
				if f.Archived {
					f.Archived = false
				} else {
					f.State = "pending"
					f.Phase = ""
					f.Error = ""
					f.Steps = [6]config.FlowStep{}
					f.PRHead = ""
					f.PRRepo = ""
					f.PRNumber = 0
					f.Tasks = nil
					f.Repairs = 0
					f.RepairOwner = ""
					f.CheckedSHA = ""
					f.BaseSHA = ""
					f.Reviewed = ""
				}
				a.flow.filter = ""
				a.flowChanged()
			})
			return
		case "done", "merged":
			action("reuse", func() { a.editFlow(f, nil) })
			action("archive", func() { f.Archived = true; a.flowChanged() })
			return
		case "draft", "pending":
			action("editPlan", func() { a.editPlan(f) })
			action("edit", func() { a.editFlow(f, nil) })
			action("planFirst", func() { a.startFlow(f, "plan") })
			action("launch", start)
		case "confirm":
			action("editPlan", func() { a.editPlan(f) })
			action("approve", start)
		case "integrate", "checkpoint":
			label := a.t("flow.commitTest")
			if state == "integrate" && len(f.Tasks) > 0 {
				label = a.t("flow.continue")
			}
			a.flowConfirm(p, "integrate-"+f.ID, label, func() { a.integrateFlow(f) })
		case "delivering":
			return
		case "ciPass", "ciNone", "ciWait", "ciFail", "ciClosed":
			action("refresh", func() { a.deliverFlow(f, "refresh") })
			if state == "ciFail" {
				action("requestFix", fix)
			}
			if state == "ciPass" {
				a.flowConfirm(p, "merge-pr-"+f.ID, a.t("flow.mergePR"), func() { a.deliverFlow(f, "mergePR") })
			}
			action("finish", func() { f.State = "done"; a.flowChanged() })
			return
		case "merge":
			a.flowConfirm(p, "retest-"+f.ID, a.t("flow.retest"), func() {
				if a.flowBusy(f) {
					return
				}
				f.State = "verify"
				f.Reviewed = ""
				f.Steps[flowTest].Done = false
				f.Steps[flowReview].Done = false
				a.verifyFlow(f)
			})
			action("finish", func() { f.State = "done"; a.flowChanged() })
			a.flowConfirm(p, "merge-"+f.ID, a.t("flow.localMerge")+" · "+f.Base, func() { a.mergeFlow(f) })
		case "checking":
			action("pause", func() {
				if stop := a.flow.checks[f]; stop != nil {
					stop()
				}
			})
			return
		case "verify":
			a.flowConfirm(p, "check-"+f.ID, a.t("flow.verify"), func() { a.verifyFlow(f) })
		case "accept", "revise":
			if f.Phase == "verify" {
				a.flowConfirm(p, "check-"+f.ID, a.t("flow.verify"), func() { f.State = "verify"; a.verifyFlow(f) })
			}
			action("requestFix", fix)
			if state == "accept" {
				action("signoff", func() { f.State = "merge"; a.flowChanged() })
			}
		case "quota", "failed", "paused", "conflict", "blocked":
			if !a.flowBusy(f) {
				action("retry", func() { a.startFlow(f, f.Phase) })
			}
		}
		if f.State == "queued" || f.State == "merging" {
			return
		}
		if flowRunning(f) {
			action("pause", func() { a.pauseFlow(f, "paused") })
		}
		ui.Box().Style(s.Grow(1))
		a.flowConfirm(p, "cancel-"+f.ID, a.t("flow.cancelRun"), func() { a.pauseFlow(f, "cancelled") })
	})
}

func (a *App) renderWorkerActions(p components.Palette, f *config.Flow, i int, key string) {
	step := stepAt(f, i)
	if step.Skipped {
		components.Badge(p.SurfaceMuted, p.TextMuted, a.t("flow.skipped"))
	} else if step.Hold != "" {
		components.Badge(p.SurfaceMuted, p.TextSecondary, a.t("flow."+step.Hold))
	} else if !step.Running && !step.Done {
		flowLabel(p, a.t("flow.queued"))
	}
	if step.Running || (!workerFinished(step) && step.Hold == "") {
		components.SecondaryButton(p, a.t("flow.pause"), nil).Key("pause-" + key).OnClick(func() { a.pauseWorker(f, i) })
	} else {
		label := "resumeTask"
		if step.Done {
			label = "rerun"
		}
		components.SecondaryButton(p, a.t("flow."+label), nil).Key("resume-" + key).OnClick(func() { a.resumeWorker(f, i) })
	}
	if step.Hold != "" && flowRunning(f) {
		a.pickFlowRole(p, "reassign-"+key, roleSlot(f, i), func() { step.Backup = ""; a.savePreferences() })
	}
	if canSkipWorker(f, i) {
		a.flowConfirm(p, "skip-"+key, a.t("flow.skipTask"), func() { a.skipWorker(f, i) })
	}
}
