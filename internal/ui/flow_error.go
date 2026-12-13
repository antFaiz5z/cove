package coveui

import (
	"context"
	"errors"
	"os/exec"
	"strings"

	"cove/internal/components"
	"cove/internal/core"
	"cove/internal/git"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var flowLocalizedErrorKeys = []string{
	"flow.resolutionChanged",
	"flow.changed",
	"flow.repoRequired",
	"flow.agentRequired",
	"flow.missing",
	"flow.budgetHit",
	"flow.invalidPlan",
	"flow.invalidVerdict",
	"confirm.worktreeRefresh",
}

// flowErrorSummary maps raw git/gh/orchestration errors to a localized summary
// while preserving the raw error text in detail for tooltips and diagnostics.
// f.Error itself must remain the original error string for persistence.
func (a *App) flowErrorSummary(err error) (summary, detail string) {
	if err == nil {
		return "", ""
	}
	raw := strings.TrimSpace(err.Error())
	if raw == "" {
		return "", ""
	}
	lower := strings.ToLower(raw)

	// Check typed sentinels first so wrapped errors keep exact classification
	// even when stderr text happens to mention another keyword.
	switch {
	case errors.Is(err, git.ErrIntegrationConflict):
		return a.t("flow.error.conflict"), raw
	case errors.Is(err, core.ErrWorktreeBusy):
		return a.t("flow.error.worktreeBusy"), raw
	case errors.Is(err, git.ErrWorktreeDirty):
		return a.t("flow.error.worktreeDirty"), raw
	case errors.Is(err, git.ErrGitUnavailable):
		return a.t("flow.error.gitUnavailable"), raw
	case errors.Is(err, git.ErrNotGitRepo):
		return a.t("flow.error.checkoutInvalid"), raw
	case errors.Is(err, context.DeadlineExceeded):
		return a.t("flow.error.timeout"), raw
	}

	if raw == a.t("confirm.worktreeBusy") {
		return a.t("flow.error.worktreeBusy"), ""
	}
	// Some flow paths already store a localized Cove prompt in f.Error; keep
	// that specific copy instead of hiding it behind the generic fallback.
	for _, key := range flowLocalizedErrorKeys {
		if raw == a.t(key) {
			return raw, ""
		}
	}

	// Persisted f.Error strings lose Go error wrapping across restarts, so
	// match the known git/gh messages by text as well.
	switch {
	case strings.Contains(lower, strings.ToLower(git.ErrIntegrationConflict.Error())),
		strings.Contains(lower, "pr has merge conflicts"):
		return a.t("flow.error.conflict"), raw
	case strings.Contains(lower, "worktree is busy"),
		strings.Contains(lower, "index.lock"),
		strings.Contains(lower, "another git process"):
		return a.t("flow.error.worktreeBusy"), raw
	case strings.Contains(lower, strings.ToLower(git.ErrWorktreeDirty.Error())),
		strings.HasPrefix(lower, "uncommitted changes:"),
		strings.HasPrefix(lower, "unstaged changes in integration worktree:"):
		return a.t("flow.error.worktreeDirty"), raw
	case strings.Contains(lower, "reviewed commit changed"),
		strings.HasPrefix(lower, "integration worker changed:"),
		strings.Contains(lower, "unexpected integration merge parents"):
		return a.t("flow.error.reviewedChanged"), raw
	case strings.Contains(lower, "base branch has diverged"):
		return a.t("flow.error.baseDiverged"), raw
	case strings.Contains(lower, "pr does not match"),
		strings.Contains(lower, "ambiguous pr"),
		strings.Contains(lower, "unexpected remote head"),
		strings.Contains(lower, "original pr is no longer open"),
		strings.Contains(lower, "origin push destination changed"),
		strings.Contains(lower, "unexpected pr url"),
		strings.Contains(lower, "missing pr number"),
		strings.Contains(lower, "unknown pr state"):
		return a.t("flow.error.prMismatch"), raw
	case strings.HasPrefix(lower, "gh pr "),
		strings.Contains(lower, "not logged into any github"),
		strings.Contains(lower, "github is unavailable"),
		strings.Contains(lower, "incomplete github"),
		strings.Contains(lower, "invalid github"),
		strings.Contains(lower, "gh: command not found"),
		errors.Is(err, exec.ErrNotFound) && strings.Contains(lower, "gh"):
		return a.t("flow.error.githubUnavailable"), raw
	case strings.Contains(lower, strings.ToLower(git.ErrGitUnavailable.Error())):
		return a.t("flow.error.gitUnavailable"), raw
	case strings.Contains(lower, strings.ToLower(git.ErrNotGitRepo.Error())),
		strings.HasPrefix(lower, "invalid checkout:"),
		strings.HasPrefix(lower, "unexpected repository at "),
		strings.HasPrefix(lower, "unrelated checkout:"),
		strings.HasPrefix(lower, "expected branch "):
		return a.t("flow.error.checkoutInvalid"), raw
	case strings.Contains(lower, "context deadline exceeded"):
		return a.t("flow.error.timeout"), raw
	default:
		return a.t("flow.error.unknown"), raw
	}
}

func (a *App) renderFlowError(p components.Palette, key string, err error) {
	summary, detail := a.flowErrorSummary(err)
	if summary == "" {
		return
	}
	hasDetail := detail != "" && detail != summary
	expanded := ui.NewSignal(false)
	ui.Column().Key(key).Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(8)).Children(func() {
			txt := ui.Text(summary).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(p.Danger))
			if hasDetail {
				tip := truncateRunes(detail, 800)
				txt.Tooltip(tip)
				ui.ButtonBase().Key(key+"-toggle").Label(a.t("flow.error.details")).Tooltip(tip).Style(
					s.Padding(2, 6), s.Radius(8), s.Gap(4), s.Align(s.Center), s.NoShrink(true),
					s.Cursor(s.CursorPointer), s.Hover(s.Background(p.SurfaceHover)), components.HoverTransition,
				).OnClick(func() {
					expanded.Set(!expanded.Peek())
				}).Children(func() {
					components.AnimatedChevron(icons.chevronR, func() bool { return expanded.Get() }, 10, p.TextMuted)
					ui.Text(a.t("flow.error.details")).Style(s.FontSize(11), s.FontWeight(components.WeightMedium), s.TextColor(p.TextSecondary))
				})
			}
		})
		if hasDetail {
			ui.Show(func() bool { return expanded.Get() }, func() {
				components.Inset(p).Key(key+"-detail").Style(s.Width(s.Fill), s.Padding(8, 10), components.DisclosureTransition).Children(func() {
					ui.Text(truncateRunes(detail, 1200)).Style(s.Width(s.Fill), s.Font(p.EffectiveMonoFont()), s.FontSize(11), s.TextColor(p.TextSecondary))
				})
			})
		}
	})
}
