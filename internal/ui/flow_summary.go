package coveui

import (
	"strings"

	"cove/internal/components"
	"cove/internal/config"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) renderFlowUsage(p components.Palette, f *config.Flow) {
	// Subscribe only the compact readout to stream events. Rebuilding the card
	// would reset open menus and the selected view on every token.
	ui.DynamicOn(func() MessageUsage {
		if flowRunning(f) {
			for _, i := range flowOrder(f) {
				if step := stepAt(f, i); step.Running {
					if th := a.threadByID(step.ThreadID); th != nil {
						a.trackChat(&th.outputRev)
					}
				}
			}
		}
		return *flowUsage(a, f)
	}, func(u MessageUsage) {
		summary := a.formatUsageSummary(&MessageUsage{TotalTokens: u.TotalTokens})
		if u.CachedTokens > 0 {
			summary = joinNotificationParts(summary, a.tf("flow.cached", map[string]any{"count": formatCompactTokens(u.CachedTokens)}))
		}
		if u.CostUSD > 0 {
			summary = joinNotificationParts(summary, a.formatUsageSummary(&MessageUsage{CostUSD: u.CostUSD}))
		}
		if summary == "" {
			return
		}
		detail := a.tf("flow.usageDetail", map[string]any{"total": u.TotalTokens, "cached": u.CachedTokens, "input": u.InputTokens, "output": u.OutputTokens})
		ui.Text(summary).Tooltip(detail).Style(s.FontSize(12), s.TextColor(p.TextMuted), s.MinWidth(0), s.SingleLine(true), s.FontFeatures(components.TabularNums))
	})
}

func (a *App) flowWorkPreview(th *Thread) string {
	if len(th.Messages) == 0 {
		return ""
	}
	m := th.Messages[len(th.Messages)-1]
	if m == nil || m.IsUser {
		return ""
	}
	if m.Tools != nil {
		for j := len(m.Tools.Items) - 1; j >= 0; j-- {
			item := m.Tools.Items[j]
			if item.Running && item.Kind != "reasoning" {
				return a.activeWorkPreview(m.Tools)
			}
		}
	}
	for _, s := range m.PlanSteps {
		if s.Status == "in_progress" && s.Title != "" {
			return s.Title
		}
	}
	return a.activeWorkPreview(m.Tools)
}

func (a *App) renderFlowActivity(p components.Palette, f *config.Flow, c *flowConsole) {
	for _, i := range flowOrder(f) {
		step := stepAt(f, i)
		if !step.Running {
			continue
		}
		th := a.threadByID(step.ThreadID)
		if th == nil {
			continue
		}
		name := taskLabel(a, f, i)
		if i == flowPlan && (f.Phase == "split" || f.Phase == "assist") {
			name = a.t("flow." + f.Phase)
		}
		ui.Row().Key(c.scope+"-working-"+stepSlug(f, i)).Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			renderProviderIcon(th.Provider, 15, p)
			ui.Text(name).Tooltip(stepTooltip(a, f, i)).Style(s.FontSize(12), s.FontWeight(components.WeightMedium), s.TextColor(p.Text), s.MaxWidth(s.Percent(40)), s.MinWidth(0), s.SingleLine(true))
			ui.DynamicOn(func() [2]string {
				a.trackChat(&th.outputRev)
				return [2]string{a.flowWorkPreview(th), th.Elapsed}
			}, func(info [2]string) {
				ui.Text(info[0]).Tooltip(tooltipText(info[0])).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.TextColor(p.TextSecondary), s.FontSize(12))
				if info[1] != "" {
					ui.Text(info[1]).Style(s.TextColor(p.TextMuted), s.FontSize(12), s.FontFeatures(components.TabularNums), s.NoShrink(true))
				}
			})
		})
	}
}

func (a *App) renderFlowAcceptance(p components.Palette, f *config.Flow, c *flowConsole) {
	if f.Reviewed == "" || !f.Steps[flowTest].Done || !f.Steps[flowReview].Done || c.view.Get() == 2 {
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
		if f.ReviewedFiles != nil {
			label := a.tf("commit.fileCount", map[string]any{"count": *f.ReviewedFiles})
			if *f.ReviewedFiles == 1 {
				label = a.t("chat.changedFilesOne")
			}
			components.GhostButton(p, label, icons.fileCode, p.Text, false).Key(c.scope + "-review-files").Tooltip(a.t("flow.results")).Style(s.Padding(3, 0)).OnClick(func() { c.view.Set(2) })
		}
		for _, key := range []string{"testsPassed", "reviewPassed"} {
			ui.Row().Key(c.scope+"-"+key).Style(s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.Icon(icons.checkCircle).Style(s.FontSize(14), s.TextColor(p.Success))
				ui.Text(a.t("flow."+key)).Style(s.FontSize(12), s.TextColor(p.TextSecondary))
			})
		}
		ui.Box().Style(s.Grow(1))
		ui.Text(strings.Join([]string{f.Base, f.Reviewed[:min(len(f.Reviewed), 8)]}, " · ")).Tooltip(f.Reviewed).Style(s.Font(p.EffectiveMonoFont()), s.FontSize(11), s.TextColor(p.TextMuted), s.MinWidth(0), s.SingleLine(true))
	})
}
