package coveui

import (
	"cove/internal/components"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type flowCleanupDialog struct {
	open    *ui.Signal[bool]
	preview *ui.Signal[*flowCleanupPreview]
	request int
}

type flowCleanupPreview struct {
	root, base         string
	rows               []flowWorktree
	removing, finished bool
}

func (a *App) renderFlowCleanupDialog(p components.Palette, c *flowConsole) {
	d := &c.cleanup
	d.open, d.preview = ui.NewSignal(false), ui.NewSignal[*flowCleanupPreview](nil)
	key := c.scope + "-cleanup"
	components.Modal(p, d.open, 540, a.t("flow.cleanupAll"), func() {
		ui.Dynamic(func() {
			preview := d.preview.Get()
			if preview == nil {
				agentHintText(p, a.t("confirm.worktreeChecking"))
				return
			}
			if preview.removing {
				agentHintText(p, a.t("confirm.worktreeRemoving"))
				return
			}
			if !preview.finished {
				ui.Text(a.t("flow.cleanupHint")).Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(p.TextSecondary))
			}
			selected := ui.NewSignal(0)
			count := 0
			ui.ScrollView().Key(key+"-list").Style(s.Width(s.Fill), s.MaxHeight(260), s.Gap(8)).Children(func() {
				for i := range preview.rows {
					row := &preview.rows[i]
					id := key + "-" + row.id
					ui.Row().Key(id).Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(4, 0), s.Gap(12)).Children(func() {
						ui.Icon(icons.branch).Style(s.FontSize(14), s.TextColor(p.TextMuted), s.NoShrink(true))
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
								if row.label != "" {
									ui.Text(row.label).Tooltip(row.label).Style(s.FontSize(13), s.FontWeight(components.WeightMedium), s.TextColor(p.Text), s.MinWidth(0), s.SingleLine(true))
								}
								ui.Text(row.branch).Tooltip(row.path).Style(s.Font(p.EffectiveMonoFont()), s.FontSize(11), s.SingleLine(true), s.MinWidth(0), s.TextColor(p.TextSecondary))
							})
							status, color := row.status, p.TextSecondary
							switch {
							case status == "flow.cleanupRemoved":
								color = p.Success
							case status != "":
								color = p.Warning
							case preview.finished:
								status = "flow.skipped"
							case row.inspection.PreserveBranch:
								status, color = "flow.cleanupKeep", p.Warning
							default:
								status = "flow.cleanupBoth"
							}
							ui.Text(a.t(status)).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(color))
						})
						if row.status == "" && !preview.finished {
							if row.selected {
								count++
							}
							components.Switch(p, id+"-select", ui.NewSignal(row.selected), row.branch, func(on bool) {
								row.selected = on
								if on {
									selected.Set(selected.Peek() + 1)
								} else {
									selected.Set(selected.Peek() - 1)
								}
							})
						}
					})
				}
			})
			selected.Set(count)
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center)).Children(func() {
				if preview.finished {
					components.SecondaryButton(p, a.t("menu.close"), nil).Key(key + "-close").OnClick(func() { d.open.Set(false) })
					return
				}
				components.SecondaryButton(p, a.t("rename.cancel"), nil).Key(key + "-cancel").OnClick(func() { d.open.Set(false) })
				ui.Dynamic(func() {
					components.DangerButton(p, a.t("flow.cleanupSelected"), nil).Key(key + "-confirm").Disabled(selected.Get() == 0).OnClick(func() {
						a.cleanFlowWorktrees(c.run, d, preview)
					})
				})
			})
		})
	})
}
