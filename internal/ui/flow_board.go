package coveui

import (
	"fmt"
	"slices"
	"strings"

	"cove/internal/components"
	"cove/internal/config"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var flowLanes = []struct {
	key    string
	states []string
}{
	{"ready", []string{"draft", "pending", "queued"}},
	{"planning", []string{"plan", "split", "assist", "confirm"}},
	{"active", []string{"build", "test", "fix", "merging", "checking", "delivering"}},
	{"reviewing", []string{"review", "accept", "merge", "ciWait", "ciPass"}},
	{"attention", []string{"authorize", "input", "failed", "quota", "conflict", "paused", "blocked", "revise", "ciNone", "ciFail", "ciClosed", "verify", "integrate", "checkpoint"}},
	{"completed", []string{"done", "merged"}},
}

func flowLane(state string) int {
	for i, l := range flowLanes {
		if slices.Contains(l.states, state) {
			return i
		}
	}
	return 4
}

func flowNeedsAction(state string) bool {
	if state == "archived" || state == "cancelled" {
		return false
	}
	// ciWait is a passive wait for remote checks; only actionable gates belong in Inbox.
	return state == "ciPass" || flowLane(state) == 4 || state == "confirm" || state == "accept" || state == "merge"
}

func (a *App) closeTransientMenus() {
	a.closeTabContextMenu()
	a.closeSessionMenu()
	a.closeRepoMenu()
	a.closeFontPicker()
	a.closeModelPicker()
	a.closeFlowPickers()
	a.SimplePicker.Open = false
	a.LangPicker.Open = false
}

func (a *App) goFlow(page string) {
	a.closeTransientMenus()
	if page != "role" {
		a.flow.inlineRole = false
	}
	if page == "inbox" {
		// Back from a workflow returns to its category. A fresh visit shows all items.
		if a.flow.inboxCategory == nil {
			a.flow.inboxCategory = ui.NewSignal(inboxAll)
		} else if a.flow.page != "detail" {
			a.flow.inboxCategory.Set(inboxAll)
		}
	}
	a.flow.page = page
	if a.flow.search == nil {
		a.flow.search = ui.NewSignal("")
	}
	if a.canSyncSignals() {
		bumpSig(a.sig.flowRev)
	}
	a.Sync()
}

func (a *App) showFlow(f *config.Flow) {
	i := flowPlan
	if j := ownerIndex(f, f.RepairOwner); f.State == "revise" && j >= 0 {
		i = j
	}
	a.showFlowMember(f, i)
}

func (a *App) showFlowMember(f *config.Flow, member int) {
	a.showFlowMemberTab(f, member, 0)
}

func (a *App) showFlowMemberFile(f *config.Flow, member int, path string) {
	if f != nil && path != "" {
		a.flowDiffSelected("inspector-" + stepSlug(f, member)).Set(path)
	}
	a.showFlowMemberTab(f, member, 1)
}

func (a *App) showFlowMemberTab(f *config.Flow, member, tab int) {
	a.flow.initialMember = member
	a.flow.initialTab = tab
	if a.flow.page != "editPlan" {
		switch a.flow.page {
		case "", "center", "inbox", "agents":
			a.flow.detailBack = a.flow.page
		default:
			a.flow.detailBack = "center"
		}
	}
	a.flow.selected = f
	a.flowPRTitle(f)
	a.goFlow("detail")
}

const (
	flowRailWidth                 = 48
	flowPanelHeaderHeight float32 = 52
)

// TitleBar.Left is measured from the window edge. Both sidebar and tab
// strip already start one navigation rail in from that edge.
func workspaceTitleInset(bar ui.TitleBar) float32 {
	return max(8, bar.Left-flowRailWidth+4)
}

// GTK can place controls on either or both sides. Only the panel touching
// each window edge should reserve the corresponding inset.
func flowPanelHeaders(p components.Palette, collapsed *ui.Signal[bool]) (sidebar, content s.Attr) {
	bar := ui.Current().TitleBar()
	common := s.Of(
		s.Height(func() s.Length { return s.Px(max(flowPanelHeaderHeight, bar.Get().Height)) }),
		s.NoShrink(true), s.Align(s.Center), s.Gap(10),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.BorderSubtle),
	)
	sidebar = s.Of(common, s.Padding(func() s.Edges {
		return s.Pad(0, 12, 0, max(18, workspaceTitleInset(bar.Get())))
	}))
	content = s.Of(common, s.Dynamic(func() s.Attr {
		b := bar.Get()
		if collapsed.Get() {
			return s.Of(s.Background(p.Stage), s.Padding(0, 18+b.Right, 0, workspaceTitleInset(b)))
		}
		return s.Of(s.Background(p.Background), s.Padding(0, 18+b.Right, 0, 18))
	}))
	return sidebar, content
}

func (a *App) renderFlowRail(p components.Palette) {
	activeRailPage := func() string {
		page := a.sig.flowPage.Get()
		switch page {
		case "new":
			return "center"
		case "detail", "editPlan":
			return a.flow.detailBack
		case "role":
			if a.flow.inlineRole {
				return "center"
			}
			return "agents"
		}
		return page
	}
	bar := ui.Current().TitleBar()
	ui.Column().Key("flow-rail").Style(
		s.Width(flowRailWidth), s.Height(s.Fill), s.NoShrink(true), s.Background(p.Stage),
		s.Align(s.Center), s.Padding(0, 0, 12, 0), s.Gap(7),
	).Children(func() {
		ui.Box().DragWindow().Style(s.Height(func() s.Length {
			return s.Px(max(float32(40), bar.Get().Height))
		}), s.Width(s.Fill), s.NoShrink(true))
		ui.Show(func() bool { return a.sig.flowPage.Get() != "" || a.sig.sidebarHidden.Get() }, func() {
			ui.Box().PassThrough(true).Style(
				s.Position(s.Absolute), s.Right(0), s.Bottom(0), s.Width(1), s.Background(p.BorderSubtle),
				s.Top(func() s.Length {
					pg := a.sig.flowPage.Get()
					if pg == "" {
						return s.Px(max(float32(40), bar.Get().Height))
					}
					h := flowPanelHeaderHeight
					if pg != "agents" && pg != "inbox" {
						h = 60
					}
					return s.Px(max(h, bar.Get().Height))
				}),
			)
		})
		for _, item := range []struct {
			page, label string
			icon        *ui.SVG
		}{
			{"", "app.menu.workspace", icons.chatIcon}, {"center", "flow.center", icons.split}, {"agents", "agents.title", icons.brain}, {"inbox", "flow.inbox", icons.inbox},
		} {
			itemPage := item.page
			label := a.t(item.label)
			ui.Box().Key("nav-slot-"+itemPage).Style(s.Width(34), s.Height(34)).Children(func() {
				components.IconButton(p, label, item.icon, false).Key("nav-"+itemPage).Tooltip(label).Style(
					s.Width(34), s.Height(34),
					s.Dynamic(func() s.Attr {
						if activeRailPage() == itemPage {
							// Keep active fill steady on hover instead of dimming back to SurfaceHover.
							return s.Of(s.Background(p.SurfaceActive), s.TextColor(p.Text), s.Hover(s.Background(p.SurfaceActive), s.TextColor(p.Text)))
						}
						return s.Of(s.Background(s.Transparent), s.TextColor(p.TextMuted), s.Hover(s.Background(p.SurfaceHover), s.TextColor(p.Text)))
					}),
				).OnClick(func() { a.goFlow(itemPage) })
				if itemPage == "inbox" {
					ui.Show(a.hasInboxItems, func() {
						ui.Box().PassThrough(true).Style(
							s.Position(s.Absolute), s.Top(5), s.Right(5), s.Width(7), s.Height(7),
							s.Radius(components.RadiusPill),
							s.Background(func() s.Color {
								switch a.inboxDotTone() {
								case "danger":
									return p.Danger
								case "warning":
									return p.Warning
								default:
									return p.Unread
								}
							}),
							components.StatusMorphTransition,
						)
					})
				}
			})
		}
		ui.Box().DragWindow().Style(s.Grow(1), s.Width(s.Fill))
		a.renderQuotaPopover(p)
		components.IconButton(p, a.t("settings.title"), icons.settings, false).Tooltip(a.t("settings.title")).Key("nav-settings").OnClick(a.OpenSettings)
	})
}

func (a *App) renderFlowPage(p components.Palette) {
	w := &a.flow
	if w.page == "agents" {
		a.renderAgents(p)
		return
	}
	if w.page == "inbox" {
		a.renderInbox(p)
		return
	}
	bar := ui.Current().TitleBar()
	ui.Row().DragWindow().Style(
		s.Height(func() s.Length { return s.Px(max(float32(60), bar.Get().Height)) }),
		s.Padding(func() s.Edges {
			b := bar.Get()
			return s.Pad(0, 22+b.Right, 0, max(22, workspaceTitleInset(b)))
		}),
		s.Background(p.Stage), s.NoShrink(true), s.Align(s.Center), s.Gap(10),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.BorderSubtle),
	).Children(func() {
		back := "center"
		if w.page == "detail" {
			back = w.detailBack
		}
		if w.page == "editPlan" {
			back = "detail"
		}
		if w.page == "role" || w.page == "new" || w.page == "detail" || w.page == "editPlan" {
			components.IconButton(p, a.t("settings.back"), icons.arrowLeft, false).Key("flow-back").OnClick(func() {
				if w.page == "role" {
					a.closeRoleEditor()
					return
				}
				a.goFlow(back)
			})
		}
		ui.Text(a.t("flow."+w.page)).Style(s.FontSize(17), s.FontWeight(components.WeightMedium), s.LetterSpacing(components.TrackingHeading), s.TextColor(p.Text), s.SingleLine(true), s.MinWidth(0))
		ui.Box().Style(s.Grow(1))
		switch w.page {
		case "center":
			ui.Dynamic(func() {
				a.sig.flowRev.Get()
				if th := a.activeThread(); th != nil && !th.IsDemo && th.hasGitRepo() && len(th.Messages) > 0 {
					components.GhostButton(p, a.t("flow.fromChat"), icons.chatIcon, p.TextSecondary, false).Key("flow-source").OnClick(func() { a.editFlow(nil, th) })
				}
				a.renderFlowTemplates(p)
			})
			components.PrimaryButton(p, a.t("flow.new"), icons.plus).Key("flow-new").OnClick(func() { a.editFlow(nil, nil) })
		}
	})
	if w.page == "detail" {
		a.renderFlowConsole(p, w.selected)
		return
	}
	if w.page == "center" {
		a.renderBoard(p)
		return
	}
	ui.ScrollView().Key("flow-page-"+w.page).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(24), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(760), s.Gap(14)).Children(func() {
			ui.Dynamic(func() {
				a.sig.flowRev.Get()
				switch w.page {
				case "new":
					a.renderFlowEditor(p)
				case "role":
					a.renderRoleEditor(p)
				case "editPlan":
					a.renderPlanEditor(p, w.selected)
				}
			})
		})
	})
}

const (
	fnvOffset64 uint64 = 14695981039346656037
	fnvPrime64  uint64 = 1099511628211
)

func fnvAddByte(h uint64, b byte) uint64 {
	h ^= uint64(b)
	return h * fnvPrime64
}

func fnvAddString(h uint64, s string) uint64 {
	for i := range len(s) {
		h ^= uint64(s[i])
		h *= fnvPrime64
	}
	return h
}

func fnvAddUint64(h, v uint64) uint64 {
	for range 8 {
		h ^= v & 0xff
		h *= fnvPrime64
		v >>= 8
	}
	return h
}

// Avoid replacing scroll areas on every streaming token.
// Keep live signal reads (sidebarRev and running-step turnRev) rather than a
// global counter because flowStatus depends on decentralized thread actionState
// transitions that could otherwise miss a bump.
func (a *App) flowStatusKey() uint64 {
	if a.sig.sidebarRev != nil {
		a.sig.sidebarRev.Get()
	}
	h := fnvOffset64
	for _, f := range a.flow.runs {
		h = fnvAddString(h, f.ID)
		h = fnvAddByte(h, '/')
		h = fnvAddString(h, a.flowStatus(f))
		h = fnvAddByte(h, ';')
		for i := range firstTask + len(f.Tasks) {
			if step := stepAt(f, i); step.Running {
				if th := a.threadByID(step.ThreadID); th != nil {
					trackRev(&th.turnRev)
					h = fnvAddByte(h, '@')
					h = fnvAddUint64(h, uint64(i))
					h = fnvAddUint64(h, uint64(th.turnRev.Peek()))
				}
			}
		}
		if f == a.flow.selected && a.flowBusy(f) {
			h = fnvAddByte(h, '!')
		}
		h = fnvAddByte(h, 0)
	}
	return h
}

type flowOption struct{ id, label string }

func (a *App) flowPicker(p components.Palette, key, value string, options []flowOption, pick func(string)) {
	a.flowPickerLabeled(p, key, value, "", options, pick)
}

func (a *App) flowPickerLabeled(p components.Palette, key, value, display string, options []flowOption, pick func(string)) {
	label := display
	if label == "" {
		label = value
		for _, opt := range options {
			if opt.id == value {
				label = opt.label
				break
			}
		}
	}
	// Persist open state across background flowRev updates so popovers never snap shut mid-click.
	open := a.flowPickerOpen(key)
	trigger := ui.ButtonBase().Key(key).Label(label).Tooltip(label).Disabled(len(options) == 0).Style(
		s.Padding(6, 10, 6, 12), s.Gap(6), s.Align(s.Center), s.Radius(components.RadiusControl),
		s.Background(func() s.Color {
			if open.Get() {
				return p.SurfaceMuted
			}
			return p.Surface
		}),
		s.BorderWidth(1),
		s.BorderColor(func() s.Color {
			if open.Get() {
				return p.BorderStrong
			}
			return p.Border
		}),
		s.Cursor(s.CursorPointer), s.Hover(s.Background(p.SurfaceMuted), s.BorderColor(p.BorderStrong)),
		s.Focused(s.BorderColor(p.BorderStrong)),
		s.Disabled(s.Opacity(0.45), s.Cursor(s.CursorDefault)),
		components.PressScale(0.98), components.HoverTransition,
	).OnClick(func() { open.Set(!open.Peek()) })
	trigger.Children(func() {
		ui.Text(truncateRunes(label, 36)).Style(s.Grow(1), s.MaxWidth(244), s.FontSize(12), s.FontWeight(components.WeightMedium), s.TextColor(p.Text), s.SingleLine(true), s.MinWidth(0))
		ui.Icon(icons.chevronD).Style(
			s.FontSize(12), s.TextColor(p.TextSecondary), s.NoShrink(true),
			s.Rotate(func() float32 {
				if open.Get() {
					return 180
				}
				return 0
			}),
			ui.Animate(&ui.Transition{Animation: components.AnimSpring, Pose: true}),
		)
	})
	ui.PopoverBase(trigger, open, func(panel ui.Element) {
		panel.Key(key+"-options").Style(components.MenuSurface(p), components.PopoverDownTransition, s.Width(250), s.Padding(5)).Children(func() {
			ui.ScrollView().Key(key+"-scroll").Style(s.Width(s.Fill), s.MaxHeight(300)).Children(func() {
				for _, opt := range options {
					var check *ui.SVG
					if value == opt.id {
						check = icons.check
					}
					components.MenuItem(p, key+"-"+opt.id, check, truncateRunes(opt.label, 30), "", nil).Tooltip(opt.label).OnClick(func() { open.Set(false); pick(opt.id) })
				}
			})
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 5, EdgeMargin: 8})
}

func (a *App) flowProjectName(f *config.Flow) string {
	if repo := a.repoByID(f.RepoID); repo != nil {
		return repo.Name
	}
	return f.RepoID
}

func (a *App) flowMatches(f *config.Flow, q string) bool {
	if q == "" {
		return true
	}
	hay := f.Goal + " " + a.flowProjectName(f) + " " + f.Base + " " + a.flowCheckout(f, 0).Branch
	for _, task := range f.Tasks {
		hay += " " + task.ID + " " + task.Title
	}
	for _, role := range flowParticipants(f) {
		hay += " " + role.Name + " " + role.Provider
	}
	return strings.Contains(strings.ToLower(hay), q)
}

func (a *App) renderBoard(p components.Palette) {
	w := &a.flow
	ui.Row().Style(s.Padding(16, 20), s.Align(s.Center), s.Gap(8), s.Wrap(true), s.NoShrink(true)).Children(func() {
		ui.Box().Style(s.Width(208)).Children(func() { components.SearchInput(p, w.search, a.t("flow.search"), icons.search) })
		ui.Dynamic(func() {
			a.sig.flowRev.Get()
			hasQuery := strings.TrimSpace(w.search.Get()) != ""
			repos := []flowOption{{"", a.t("flow.projects")}}
			for _, repo := range a.Repos {
				if repo.isGitRepo() {
					repos = append(repos, flowOption{repo.ID, repo.Name})
				}
			}
			a.flowPicker(p, "flow-project", w.project, repos, func(v string) { w.project = v; bumpSig(a.sig.flowRev) })
			states := []flowOption{{"", a.t("flow.states")}, {"archived", a.t("flow.archived")}, {"cancelled", a.t("flow.cancelled")}}
			for _, l := range flowLanes {
				for _, st := range l.states {
					states = append(states, flowOption{st, a.t("flow." + st)})
				}
			}
			a.flowPicker(p, "flow-filter", w.filter, states, func(v string) { w.filter = v; bumpSig(a.sig.flowRev) })
			if w.filter != "" || w.project != "" || hasQuery {
				components.IconButton(p, a.t("flow.clear"), icons.closeX, false).Key("flow-clear").Tooltip(a.t("flow.clear")).OnClick(func() {
					w.filter = ""
					w.project = ""
					w.search.Set("")
					bumpSig(a.sig.flowRev)
				})
			}
			ui.Box().Style(s.Grow(1))
			limits := []flowOption{{"0", a.t("flow.unlimited")}}
			label := a.t("flow.unlimited")
			for n := 1; n <= 12; n++ {
				limits = append(limits, flowOption{fmt.Sprint(n), fmt.Sprint(n)})
			}
			if w.workerCap > 0 {
				label = fmt.Sprint(w.workerCap)
			}
			a.flowPickerLabeled(p, "flow-global", fmt.Sprint(w.workerCap), a.t("flow.globalParallel")+" · "+label, limits, func(id string) {
				fmt.Sscan(id, &w.workerCap)
				a.refillWorkers(nil)
				a.flowChanged()
			})
			forcedList := w.filter == "cancelled" || w.filter == "archived"
			effectiveList := w.list || forcedList
			viewSig := a.flowBoardViewSig()
			wantView := 0
			if effectiveList {
				wantView = 1
			}
			if viewSig.Peek() != wantView {
				viewSig.Set(wantView)
			}
			components.SegmentedOptions(p, viewSig, false, func(idx int) {
				isList := idx == 1
				if !isList && forcedList {
					w.filter = ""
				}
				w.list = isList
				viewSig.Set(idx)
				bumpSig(a.sig.flowRev)
			},
				components.SegmentedOption{Key: "flow-board", Label: a.t("flow.board"), Icon: icons.split},
				components.SegmentedOption{Key: "flow-list", Label: a.t("flow.list"), Icon: icons.listChecks},
			)
		})
	})
	ui.DynamicOn(a.flowStatusKey, func(_ uint64) {
		ui.Dynamic(func() {
			a.sig.flowRev.Get()
			q := strings.ToLower(strings.TrimSpace(w.search.Get()))
			var visible []*config.Flow
			for _, f := range w.runs {
				status := a.flowStatus(f)
				if w.project != "" && f.RepoID != w.project || w.filter != "" && w.filter != status || w.filter == "" && (f.Archived || status == "cancelled") {
					continue
				}
				if a.flowMatches(f, q) {
					visible = append(visible, f)
				}
			}
			filtered := w.filter != "" || w.project != "" || q != ""
			if w.list || w.filter == "cancelled" || w.filter == "archived" {
				if len(visible) == 0 {
					a.renderFlowEmptyState(p, filtered)
					return
				}
				ui.ScrollView().Key("flow-results").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(0, 20, 18, 20), s.Align(s.Center)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.MaxWidth(960), s.Gap(8)).Children(func() {
						for _, f := range visible {
							a.renderFlowCard(p, f, true)
						}
					})
				})
				return
			}
			if len(visible) == 0 && filtered {
				a.renderFlowEmptyState(p, true)
				return
			}
			// Bucket column count via DynamicOn so pixel-by-pixel window resizing does not
			// remount all 6 lane scroll views and reset scroll offsets.
			ui.DynamicOn(func() int {
				if ui.Current().Size().Get().Width < 1440 {
					return 3
				}
				return 6
			}, func(cols int) {
				ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(0, 12, 12, 12), s.Width(s.Fill)).Children(func() {
					for row := range 6 / cols {
						ui.Row().Key(fmt.Sprint("flow-row-", row)).Style(s.Width(s.Fill), s.Height(s.Percent(float32(cols)*100/6))).Children(func() {
							for col := range cols {
								n := row*cols + col
								var lane []*config.Flow
								for _, f := range visible {
									if flowLane(a.flowStatus(f)) == n {
										lane = append(lane, f)
									}
								}
								a.renderLane(p, n, cols, lane)
							}
						})
					}
				})
			})
		})
	})
}

func laneColor(p components.Palette, i int) s.Color {
	return []s.Color{p.TextMuted, p.Link, p.Link, p.Link, p.Warning, p.Success}[i]
}

func (a *App) renderLane(p components.Palette, n, cols int, items []*config.Flow) {
	key := flowLanes[n].key
	ui.Box().Key("lane-"+key).Style(s.Width(s.Percent(100/float32(cols))), s.Height(s.Fill), s.Padding(0, 5, 8, 5)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.Stage), s.Radius(components.RadiusPanel), s.Padding(0, 8, 8, 8)).Children(func() {
			ui.Row().Style(s.Height(48), s.NoShrink(true), s.Align(s.Center), s.Padding(0, 5), s.Gap(7)).Children(func() {
				glyph := []*ui.SVG{icons.ellipsis, icons.brain, icons.terminal, icons.listChecks, icons.alertCircle, icons.check}[n]
				ui.Icon(glyph).Style(s.FontSize(14), s.TextColor(laneColor(p, n)))
				ui.Text(a.t("flow."+key)).Style(s.FontSize(13), s.FontWeight(components.WeightMedium), s.TextColor(p.Text), s.SingleLine(true))
				components.Badge(p.SurfaceMuted, p.TextSecondary, fmt.Sprint(len(items)))
				if n == 0 {
					ui.Box().Style(s.Grow(1))
					components.IconButton(p, a.t("flow.new"), icons.plus, false).Key("lane-add").OnClick(func() { a.editFlow(nil, nil) })
				}
			})
			ui.ScrollView().Key("lane-list-"+key).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(9)).Children(func() {
				for _, f := range items {
					a.renderFlowCard(p, f, false)
				}
				if len(items) == 0 {
					label := "empty"
					if n == 0 && len(a.flow.runs) == 0 {
						label = "startHint"
					}
					ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(96), s.Justify(s.Center), s.Align(s.Center), s.Padding(16, 12)).Children(func() {
						ui.Text(a.t("flow."+label)).Style(s.FontSize(12), s.TextColor(p.TextMuted), s.TextAlign(s.Center), s.Width(s.Fill))
					})
				}
			})
		})
	})
}

func (a *App) renderFlowEmptyState(p components.Palette, filtered bool) {
	w := &a.flow
	icon := graphIcon
	subtitle := a.t("flow.startHint")
	if filtered {
		icon = icons.search
		subtitle = ""
	}
	components.EmptyState(p, "flow-empty-state", icon, a.t("flow.empty"), subtitle, func() {
		if filtered {
			components.SecondaryButton(p, a.t("flow.clear"), icons.closeX).Key("flow-empty-clear").OnClick(func() {
				w.filter = ""
				w.project = ""
				w.search.Set("")
				bumpSig(a.sig.flowRev)
			})
			return
		}
		components.PrimaryButton(p, a.t("flow.new"), icons.plus).Key("flow-empty-new").OnClick(func() { a.editFlow(nil, nil) })
	})
}

func flowParticipants(f *config.Flow) []config.AgentRole {
	if len(f.Tasks) == 0 {
		return teamMembers(f.Roles, f.Workers, f.Tester)
	}
	team := []config.AgentRole{f.Roles[0]}
	for _, task := range f.Tasks {
		team = append(team, task.Role)
	}
	if f.Tester != nil {
		team = append(team, *f.Tester)
	}
	return append(team, f.Roles[3])
}

func flowStateColor(p components.Palette, state string) s.Color {
	switch state {
	case "failed", "conflict", "quota", "ciFail":
		return p.Danger
	case "ciPass", "done", "merged":
		return p.Success
	case "draft", "pending", "queued", "queuedTask", "ready", "skipped", "cancelled", "archived":
		return p.TextMuted
	}
	return laneColor(p, flowLane(state))
}

func flowStateBg(p components.Palette, state string) s.Color {
	switch state {
	case "failed", "conflict", "quota", "ciFail":
		return p.DangerBg
	case "ciPass", "done", "merged":
		return p.SuccessBg
	case "draft", "pending", "queued", "queuedTask", "ready", "skipped", "cancelled", "archived":
		return p.SurfaceMuted
	}
	switch flowLane(state) {
	case 0:
		return p.SurfaceMuted
	case 4:
		return p.WarningBg
	case 5:
		return p.SuccessBg
	default:
		return p.Link.Alpha(.12)
	}
}

func (a *App) renderFlowCard(p components.Palette, f *config.Flow, list bool) {
	state := a.flowStatus(f)
	color := flowStateColor(p, state)
	ui.ButtonBase().Key("flow-card-"+f.ID).Label(f.Goal).Tooltip(tooltipText(f.Goal)).Style(
		s.Width(s.Fill), s.Padding(12), s.Radius(12),
		s.Background(p.Surface), s.BorderColor(p.BorderSubtle), s.BorderWidth(1),
		s.Cursor(s.CursorPointer),
		s.Hover(s.BorderColor(p.BorderStrong), s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: p.ShadowSoft})),
		components.PressScale(0.99), components.HoverTransition,
	).OnClick(func() { a.showFlow(f) }).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Icon(icons.folder).Style(s.TextColor(p.TextMuted), s.FontSize(12), s.NoShrink(true))
				ui.Text(a.flowProjectName(f)).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(11), s.TextColor(p.TextMuted))
				if len(f.Tasks) > 0 {
					done := 0
					for _, task := range f.Tasks {
						if workerFinished(&task.Step) {
							done++
						}
					}
					ui.Text(fmt.Sprintf("%d/%d", done, len(f.Tasks))).Style(s.FontSize(11), s.FontFeatures(components.TabularNums), s.TextColor(p.TextSecondary), s.NoShrink(true))
				}
				ui.Text("#"+strings.TrimPrefix(f.ID, "flow-")).Style(s.FontSize(11), s.Font(p.EffectiveMonoFont()), s.FontFeatures(components.TabularNums), s.TextColor(p.TextMuted), s.NoShrink(true))
			})
			ui.Text(f.Goal).Style(s.Width(s.Fill), s.MinWidth(0), s.FontSize(14), s.LetterSpacing(components.TrackingHeading), s.TextColor(p.Text), s.SingleLine(true), s.FontWeight(components.WeightMedium))
			branch := a.flowCheckout(f, 0).Branch
			if branch == "" {
				branch = f.Base
			}
			if branch != "" {
				ui.Text(branch).Style(s.Font(p.EffectiveMonoFont()), s.FontSize(11), s.SingleLine(true), s.MinWidth(0), s.TextColor(p.TextMuted), s.Width(s.Fill))
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
				components.Badge(flowStateBg(p, state), color, a.t("flow."+state))
				ui.Box().Style(s.Grow(1))
				seen := map[string]bool{}
				for _, role := range flowParticipants(f) {
					if role.Provider != "" && !seen[role.Provider] {
						if len(seen) == 3 {
							break
						}
						renderProviderIcon(Provider(role.Provider), 14, p)
						seen[role.Provider] = true
					}
				}
				ui.Icon(icons.chevronR).Style(s.FontSize(12), s.TextColor(p.TextMuted), s.NoShrink(true))
			})
		})
	})
}
