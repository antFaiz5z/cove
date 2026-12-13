package coveui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"cove/internal/components"
	"cove/internal/config"
	"cove/internal/git"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func deliveryTimeout(action string) time.Duration {
	if action == "publish" {
		// Allow extra time for the push. Updating the same ref to the same SHA
		// is idempotent, so retrying the push after a timeout is safe.
		return 5 * time.Minute
	}
	return 2 * time.Minute
}

func (a *App) deliverFlow(f *config.Flow, action string) {
	if a.flowBusy(f) || f.Archived || f.Reviewed == "" {
		return
	}
	repo := a.repoByID(f.RepoID)
	if repo == nil || repo.RemoteHost != "github.com" || repo.RemoteSlug == "" {
		return
	}
	if action == "publish" && f.State != "merge" || action == "mergePR" && f.State != "ciPass" {
		return
	}
	d := git.Delivery{
		Root:     repo.Path,
		Repo:     repo.RemoteSlug,
		Base:     f.Base,
		Tree:     a.flowCheckout(f, 0),
		SHA:      f.Reviewed,
		Previous: f.PRHead,
		Title:    strings.TrimSpace(a.flowPRTitle(f).Peek()),
		Body:     a.flowPRBody(f),
		Number:   f.PRNumber,
	}
	if action == "publish" && d.Number == 0 && (d.Title == "" || strings.ContainsAny(d.Title, "\n\r\x00")) {
		a.toast(a.t("flow.prTitle"))
		return
	}
	if f.PRRepo != "" {
		d.Repo = f.PRRepo
	}
	f.State, f.Phase, f.Error = "delivering", "merge", ""
	a.flowTransition(f)
	ctx, cancel := context.WithTimeout(a.flowCtx(), deliveryTimeout(action))
	go func() {
		defer cancel()
		number, state, err := d.Run(ctx, action)
		a.runOnUI(func() {
			if !a.flowInRuns(f) {
				return
			}
			if number > 0 {
				f.PRNumber, f.PRRepo, f.PRHead = number, d.Repo, d.SHA
			}
			if err != nil {
				f.State = "merge"
				if f.PRNumber > 0 && f.PRHead == d.SHA {
					f.State = "ciWait"
				}
				f.Error = err.Error()
			} else {
				f.State = state
			}
			a.flowTransition(f)
		})
	}()
}

// flowPRBody intentionally keeps the section headings ("## Goal", "## Tasks",
// "## Verification", "## Review") in English rather than following the local UI
// locale: a PR description is a shared GitHub collaboration artifact read by
// reviewers across locales, while the body content itself may be in any language.
func (a *App) flowPRBody(f *config.Flow) string {
	if d := a.flow.deliveryDrafts[f]; d.matches(f) && d.body != nil {
		return strings.TrimSpace(d.body.Peek())
	}
	return a.defaultPRBody(f)
}

func (a *App) defaultPRBody(f *config.Flow) string {
	var parts []string
	if goal := strings.TrimSpace(f.Goal); goal != "" {
		parts = append(parts, "## Goal\n\n"+truncateRunes(goal, 1500))
	}
	if summary := strings.TrimSpace(taskSummary(f)); summary != "" {
		parts = append(parts, "## Tasks\n\n"+summary)
	}
	if report := strings.TrimSpace(a.flowReport(f, flowTest)); report != "" {
		parts = append(parts, "## Verification\n\n"+truncateRunes(report, 1000))
	}
	if report := strings.TrimSpace(a.flowReport(f, flowReview)); report != "" {
		parts = append(parts, "## Review\n\n"+truncateRunes(report, 1000))
	}
	return strings.Join(parts, "\n\n")
}

func (a *App) renderFlowDelivery(p components.Palette, f *config.Flow, state, scope string) {
	if f.PRNumber > 0 {
		url := fmt.Sprintf("https://github.com/%s/pull/%d", f.PRRepo, f.PRNumber)
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			components.SecondaryButton(p, fmt.Sprintf("PR #%d", f.PRNumber), icons.external).Key(scope + "-open-pr").Tooltip(url).OnClick(func() { a.openExternalURL(url) })
			if state == "merge" {
				a.flowConfirm(p, scope+"-update-pr", a.t("flow.updatePR"), func() { a.deliverFlow(f, "publish") })
			}
		})
		return
	}
	if state != "merge" {
		return
	}
	repo := a.repoByID(f.RepoID)
	if repo == nil || repo.RemoteHost != "github.com" || repo.RemoteSlug == "" {
		return
	}
	branch := a.flowCheckout(f, 0).Branch
	if branch == "" {
		branch = f.Base
	}
	meta := repo.RemoteSlug + " · " + branch + " → " + f.Base + " · " + truncateRunes(f.Reviewed, 10)
	components.Inset(p).Style(s.Padding(12), s.Gap(8)).Children(func() {
		ui.Text(meta).Tooltip(meta).Style(s.Width(s.Fill), s.MinWidth(0), s.SingleLine(true), s.Font(p.EffectiveMonoFont()), s.FontSize(12), s.TextColor(p.TextSecondary))
		d := a.deliveryDraft(f)
		if a.renderDraftHeader(p, f, d, scope, a.t("flow.prDraft")) {
			return
		}
		components.TextField(p, scope+"-pr-title", d.title, a.t("flow.prTitle")).Label(a.t("flow.prTitle"))
		flowTextArea(p, scope+"-pr-body", d.body, a.t("flow.prBody")).Lines(2, 5)
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			a.flowConfirm(p, scope+"-publish-"+f.ID, a.t("flow.publish"), func() { a.deliverFlow(f, "publish") })
		})
	})
}

func (a *App) renderCommitDraft(p components.Palette, f *config.Flow, scope string) {
	d := a.deliveryDraft(f)
	if len(d.commits) == 0 || a.renderDraftHeader(p, f, d, scope, a.t("flow.commitMessage")) {
		return
	}
	ui.ScrollView().Key(scope+"-messages").Style(s.Width(s.Fill), s.MaxHeight(192), s.Gap(8)).Children(func() {
		for _, entry := range d.commits {
			ui.Row().Key(scope+"-entry-"+entry.id).Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(entry.id).Tooltip(entry.tree.Branch).Style(s.Width(s.Percent(20)), s.MinWidth(0), s.SingleLine(true), s.FontSize(12), s.Font(p.EffectiveMonoFont()), s.TextColor(p.TextSecondary))
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					flowTextArea(p, scope+"-subject-"+entry.id, entry.text, a.t("flow.commitMessage")+" · "+entry.id).Lines(1, 4)
				})
			})
		}
	})
}

func (a *App) renderDraftHeader(p components.Palette, f *config.Flow, d *deliveryDraft, scope, label string) bool {
	busy := d.loading || d.reply != nil
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
		flowLabel(p, label)
		ui.Box().Style(s.Grow(1))
		if busy {
			ui.Spinner().Label(a.t("flow.drafting")).Style(s.Width(14), s.Height(14), s.TextColor(p.TextSecondary))
			agentCaption(p, a.t("flow.drafting"))
			if th := a.threadByID(f.Steps[flowPlan].ThreadID); th != nil && d.reply != nil && th.runningMessage == d.reply {
				components.GhostButton(p, a.t("chat.stop"), icons.stopSquare, p.TextSecondary, false).Key(scope + "-stop-draft").OnClick(func() {
					if d.reply != nil && th.runningMessage == d.reply && th.RunHandle != nil {
						a.stopThreadRun(th, d.reply)
					}
				})
			}
			return
		}
		components.SecondaryButton(p, a.t("flow.draftWithLead"), icons.sparkles).Key(scope + "-draft").OnClick(func() { a.draftDelivery(f, d) })
	})
	if d.problem != "" {
		agentHintText(p, d.problem)
	}
	return busy
}
