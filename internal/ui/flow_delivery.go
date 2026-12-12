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
)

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
		Number:   f.PRNumber,
	}
	if action == "publish" && d.Number == 0 && d.Title == "" {
		a.toast(a.t("flow.prTitle"))
		return
	}
	if f.PRRepo != "" {
		d.Repo = f.PRRepo
	}
	f.State, f.Phase, f.Error = "delivering", "merge", ""
	a.flowTransition(f)
	ctx, cancel := context.WithTimeout(a.flowCtx(), 2*time.Minute)
	go func() {
		defer cancel()
		number, state, err := d.Run(ctx, action)
		a.runOnUI(func() {
			if a.flow.closed {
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

func (a *App) renderFlowDelivery(p components.Palette, f *config.Flow, state string) {
	if f.PRNumber > 0 {
		url := fmt.Sprintf("https://github.com/%s/pull/%d", f.PRRepo, f.PRNumber)
		components.SecondaryButton(p, url, icons.chevronR).Key("open-pr-" + f.ID).OnClick(func() { a.openExternalURL(url) })
		if state == "merge" {
			a.flowConfirm(p, "update-pr-"+f.ID, a.t("flow.updatePR"), func() { a.deliverFlow(f, "publish") })
		}
		return
	}
	if state != "merge" {
		return
	}
	repo := a.repoByID(f.RepoID)
	if repo == nil || repo.RemoteHost != "github.com" || repo.RemoteSlug == "" {
		return
	}
	components.Inset(p).Style(s.Padding(12), s.Gap(8)).Children(func() {
		flowLabel(p, repo.RemoteSlug+" · "+a.flowCheckout(f, 0).Branch+" → "+f.Base+" · "+truncateRunes(f.Reviewed, 10))
		components.TextField(p, "pr-title-"+f.ID, a.flowPRTitle(f), a.t("flow.prTitle"))
		a.flowConfirm(p, "publish-"+f.ID, a.t("flow.publish"), func() { a.deliverFlow(f, "publish") })
	})
}
