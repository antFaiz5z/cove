package coveui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"cove/internal/components"
	"cove/internal/config"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Only check the full approval history for live requests. An optional
// question can still be answered on the last message after the turn ends.
func (th *Thread) inboxState() string {
	if th.IsDemo {
		return ""
	}
	// A live request changes the turn without rebuilding the sidebar.
	unread := th.watchUnread()
	if th.Status == StatusWaiting || th.runningMessage != nil {
		if action := th.actionState(); action != "" {
			return action
		}
	}
	// This belongs to the inbox only. actionState also controls workflow gates.
	if th.pendingAsyncQuestions() > 0 {
		return "async"
	}
	if unread {
		return "unread"
	}
	return ""
}

func (a *App) hasInboxItems() bool {
	return a.inboxDotTone() != ""
}

// inboxDotTone distinguishes blocking failures/approvals from passive unread
// chats so the left-rail indicator communicates urgency at a glance.
func (a *App) inboxDotTone() string {
	a.sig.sidebarRev.Get()
	covered := a.flowStepThreads(false)
	tone := ""
	elevate := func(next string) {
		if next == "danger" || (next == "warning" && tone != "danger") || (next == "unread" && tone == "") {
			tone = next
		}
	}
	for _, th := range a.Threads {
		if state := th.inboxState(); state != "" && (!covered[th.ID] || state == "async") {
			if state == "unread" {
				elevate("unread")
			} else {
				elevate("warning")
			}
		}
	}
	for _, f := range a.flow.runs {
		state := a.flowStatus(f)
		if !flowNeedsAction(state) {
			continue
		}
		switch state {
		case "failed", "conflict", "quota", "ciFail":
			elevate("danger")
		default:
			elevate("warning")
		}
	}
	return tone
}

type inboxItem struct {
	key, title, subtitle, state string
	updatedAt                   time.Time
	flow                        *config.Flow
	thread                      *Thread
}

func flowUpdatedAt(f *config.Flow) time.Time {
	if f == nil || len(f.History) == 0 {
		return time.Time{}
	}
	if at := f.History[len(f.History)-1].At; at > 0 {
		return time.Unix(at, 0)
	}
	return time.Time{}
}

// inboxPriority orders blocking gates first (0), non-blocking actionable items
// second (1), and passive unread threads last (2).
func inboxPriority(state string) int {
	switch state {
	case "failed", "conflict", "authorize", "confirm", "input", "quota", "ciFail":
		return 0
	case "unread":
		return 2
	default:
		return 1
	}
}

func compareInboxItems(a, b inboxItem) int {
	if c := cmp.Compare(inboxPriority(a.state), inboxPriority(b.state)); c != 0 {
		return c
	}
	// Keep missing timestamps after known timestamps within the same priority group
	// so untimestamped/legacy items never float above active ones.
	if a.updatedAt.IsZero() != b.updatedAt.IsZero() {
		if a.updatedAt.IsZero() {
			return 1
		}
		return -1
	}
	if c := b.updatedAt.Compare(a.updatedAt); c != 0 {
		return c
	}
	return cmp.Compare(a.key, b.key)
}

func (a *App) inboxItems() []inboxItem {
	a.sig.sidebarRev.Get()
	var items []inboxItem
	covered := a.flowStepThreads(false)
	for _, f := range a.flow.runs {
		state := a.flowStatus(f)
		if !flowNeedsAction(state) {
			continue
		}
		items = append(items, inboxItem{
			key: "flow-" + f.ID, title: f.Goal, state: state,
			subtitle:  joinNotificationParts(a.t("flow.center"), a.flowProjectName(f), f.Base),
			updatedAt: flowUpdatedAt(f),
			flow:      f,
		})
	}
	for _, th := range a.Threads {
		state := th.inboxState()
		// A gate in another step does not cover a non-blocking question.
		if state == "" || (covered[th.ID] && state != "async") {
			continue
		}
		label := providerDisplayName(th.Provider)
		location := a.threadNotificationLocation(th)
		if th.isQuickChat() {
			location = a.t("sidebar.quickChats")
		}
		title := a.threadNotificationTaskTitle(th, label)
		if title == "" {
			title = th.Title
		}
		if title == "" {
			title = label
		}
		items = append(items, inboxItem{
			key: "chat-" + th.ID, title: title, state: state,
			subtitle:  joinNotificationParts(label, location),
			updatedAt: th.activityTime(),
			thread:    th,
		})
	}
	slices.SortStableFunc(items, compareInboxItems)
	return items
}

const (
	inboxAll = iota
	inboxApprovals
	inboxFollowUp
	inboxReview
	inboxUnread
)

var inboxCategories = [...]struct {
	label string
	icon  *ui.SVG
}{
	inboxAll:       {"inbox.all", icons.inbox},
	inboxApprovals: {"inbox.approvals", icons.hand},
	inboxFollowUp:  {"inbox.followUp", icons.refresh},
	inboxReview:    {"inbox.review", icons.checkCircle},
	inboxUnread:    {"inbox.unread", icons.chatIcon},
}

func (item inboxItem) category() int {
	switch item.state {
	case "authorize", "confirm":
		return inboxApprovals
	case "accept", "merge", "ciPass":
		return inboxReview
	case "unread":
		return inboxUnread
	default:
		return inboxFollowUp
	}
}

func (a *App) renderInbox(p components.Palette) {
	if a.flow.inboxCategory == nil {
		a.flow.inboxCategory = ui.NewSignal(inboxAll)
	}
	if a.flow.inboxCollapsed == nil {
		a.flow.inboxCollapsed = ui.NewSignal(false)
	}
	if a.flow.inboxQuery == nil {
		a.flow.inboxQuery = ui.NewSignal("")
	}
	selected := a.flow.inboxCategory
	collapsed := a.flow.inboxCollapsed
	query := a.flow.inboxQuery
	items := ui.NewMemoFunc(a.inboxItems, nil)
	hasItems := func() bool { return len(items.Get()) > 0 }
	counts := ui.NewMemo(func() inboxCounts { return countInboxItems(items.Get()) })
	ui.Watch(hasItems, func(available, _ bool) {
		if !available {
			query.Set("")
		}
	})
	toggle := func() {
		title := a.t("tab.toggleSidebarLabel")
		components.IconButton(p, title, icons.panelLeft, false).Key("inbox-toggle").Tooltip(title).OnClick(func() { collapsed.Set(!collapsed.Peek()) })
	}
	sidebarHeader, contentHeader := flowPanelHeaders(p, collapsed)
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Show(func() bool { return !collapsed.Get() }, func() {
			ui.Column().Key("inbox-sidebar").Style(
				s.Width(226), s.NoShrink(true), s.Height(s.Fill), s.Background(p.Stage),
				s.BorderWidth(0, 1, 0, 0), s.BorderColor(p.BorderSubtle),
				components.SidePanelLeftTransition,
			).Children(func() {
				ui.Row().DragWindow().Style(sidebarHeader).Children(func() {
					ui.Text(a.t("flow.inbox")).Style(s.FontSize(15), s.FontWeight(components.WeightMedium), s.LetterSpacing(components.TrackingHeading), s.TextColor(p.Text), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
					toggle()
				})
				a.renderInboxCategories(p, counts, query)
			})
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
			ui.Row().DragWindow().Style(contentHeader).Children(func() {
				ui.Show(collapsed.Get, toggle)
				ui.Dynamic(func() {
					// Avoid repeating "Inbox" beside the expanded sidebar header; show the active category instead.
					if collapsed.Get() {
						ui.Icon(icons.inbox).Style(s.FontSize(16), s.TextColor(p.TextSecondary), s.NoShrink(true))
						ui.Text(a.t("flow.inbox")).Style(s.FontSize(14), s.FontWeight(components.WeightMedium), s.TextColor(p.Text), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
					} else {
						cat := inboxCategories[selected.Get()]
						ui.Icon(cat.icon).Style(s.FontSize(15), s.TextColor(p.TextSecondary), s.NoShrink(true))
						ui.Text(a.t(cat.label)).Style(s.FontSize(14), s.FontWeight(components.WeightMedium), s.TextColor(p.Text), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
					}
				})
				components.GhostButton(p, a.t("inbox.workspace"), icons.arrowLeft, p.TextSecondary, false).Key("inbox-workspace").OnClick(func() { a.goFlow("") })
			})
			ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Align(s.Center), s.Padding(34, 28, 20, 28)).Children(func() {
				a.renderInboxHeading(p, counts, query)
				ui.Box().Style(s.Height(24))
				ui.Box().Style(s.Width(s.Fill), s.MaxWidth(720)).Children(func() { components.Divider(p) })
				ui.Dynamic(func() {
					a.renderInboxResults(p, items.Get(), query, selected.Get())
				})
			})
		})
	})
}

func (a *App) renderInboxHeading(p components.Palette, counts *ui.Memo[inboxCounts], query *ui.Signal[string]) {
	ui.Row().Style(s.Width(s.Fill), s.MaxWidth(720), s.Align(s.Center), s.Gap(14), s.NoShrink(true)).Children(func() {
		ui.Box().Style(s.Width(48), s.Height(48), s.Radius(14), s.Background(p.Surface), s.BorderWidth(1), s.BorderColor(p.Border), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(icons.inbox).Style(s.FontSize(24), s.TextColor(p.Text))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Dynamic(func() {
				current := a.flow.inboxCategory.Get()
				title := a.t(inboxCategories[current].label)
				ui.Text(title).Style(s.FontSize(18), s.FontWeight(components.WeightMedium), s.TextColor(p.Text), s.SingleLine(true), s.Width(s.Fill))
				count := counts.Get()[current]
				ui.Text(a.tf("inbox.count", map[string]any{"count": count})).Style(s.FontSize(12), s.TextColor(p.TextSecondary))
			})
		})
		ui.Show(func() bool { return counts.Get()[inboxAll] > 0 }, func() {
			ui.Box().Style(s.Width(s.Percent(44)), s.MaxWidth(272)).Children(func() {
				components.SearchInput(p, query, a.t("inbox.search"), icons.search).Key("inbox-search")
			})
		})
	})
}

type inboxCounts [len(inboxCategories)]int

func countInboxItems(items []inboxItem) inboxCounts {
	var counts inboxCounts
	counts[inboxAll] = len(items)
	for _, item := range items {
		counts[item.category()]++
	}
	return counts
}

func (a *App) renderInboxCategories(p components.Palette, counts *ui.Memo[inboxCounts], query *ui.Signal[string]) {
	selected := a.flow.inboxCategory
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Padding(16, 10), s.Gap(3)).Children(func() {
		ui.Text(a.t("flow.attention")).Style(s.FontSize(12), s.TextColor(p.TextMuted), s.Padding(0, 12, 6, 12))
		for i, category := range inboxCategories {
			if i == inboxUnread {
				ui.Box().Style(s.Padding(8, 10), s.Width(s.Fill)).Children(func() { components.Divider(p) })
			}
			ui.Box().Key(category.label).Style(s.Width(s.Fill)).Children(func() {
				components.NavItem(p, "nav-"+category.label, category.icon, a.t(category.label), func() bool { return selected.Get() == i }).Style(s.Padding(10, 36, 10, 12)).OnClick(func() {
					selected.Set(i)
					query.Set("")
				})
				ui.Dynamic(func() {
					ui.Text(strconv.Itoa(counts.Get()[i])).PassThrough(true).Style(s.Position(s.Absolute), s.Right(12), s.Top(10), s.ZIndex(2), s.FontSize(12), s.TextColor(p.TextSecondary), s.FontFeatures(components.TabularNums))
				})
			})
		}
	})
}

func (a *App) renderInboxResults(p components.Palette, items []inboxItem, query *ui.Signal[string], category int) {
	q := strings.ToLower(strings.TrimSpace(query.Get()))
	var visible []inboxItem
	for _, item := range items {
		if category != inboxAll && item.category() != category {
			continue
		}
		if q != "" {
			if item.flow != nil {
				if !a.flowMatches(item.flow, q) {
					continue
				}
			} else if !strings.Contains(strings.ToLower(item.title+" "+item.thread.Title+" "+item.subtitle+" "+item.thread.Branch), q) {
				continue
			}
		}
		visible = append(visible, item)
	}
	if len(visible) > 0 {
		ui.ScrollView().Key("inbox-list-"+strconv.Itoa(category)).Style(s.Width(s.Fill), s.MaxWidth(720), s.Grow(1), s.MinHeight(0)).Children(func() {
			for _, item := range visible {
				a.renderInboxItem(p, item)
			}
		})
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Justify(s.Center), s.Align(s.Center), s.Padding(0, 0, 64, 0), s.Gap(10)).Children(func() {
		if q != "" {
			ui.Icon(icons.search).Style(s.FontSize(24), s.TextColor(p.TextMuted))
			flowLabel(p, a.t("inbox.noResults"))
			components.SecondaryButton(p, a.t("flow.clear"), nil).OnClick(func() { query.Set("") })
			return
		}
		ui.Icon(icons.inboxClear).Style(s.TextColor(p.TextMuted), s.FontSize(40))
		if category != inboxAll {
			flowLabel(p, a.t("inbox.categoryEmpty"))
			components.SecondaryButton(p, a.t("inbox.showAll"), nil).OnClick(func() { a.flow.inboxCategory.Set(inboxAll) })
			return
		}
		ui.Text(a.t("inbox.empty")).Style(s.FontSize(16), s.FontWeight(components.WeightMedium), s.TextColor(p.Text))
		ui.Text(a.t("inbox.hint")).Style(s.MaxWidth(440), s.FontSize(13), s.TextColor(p.TextSecondary), s.TextAlign(s.Center))
		ui.Box().Style(s.Padding(8, 0, 0, 0)).Children(func() {
			components.SecondaryButton(p, a.t("inbox.center"), icons.split).Key("inbox-center").OnClick(func() { a.goFlow("center") })
		})
	})
}

func (a *App) renderInboxItem(p components.Palette, item inboxItem) {
	row := ui.ButtonBase().Key(item.key).Label(item.title).Tooltip(item.title).Style(
		s.Width(s.Fill), s.Padding(15, 10), s.Align(s.Center), s.Gap(12), s.Radius(8), s.Cursor(s.CursorPointer),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.BorderSubtle), s.Hover(s.Background(p.SurfaceHover)), s.Focused(s.Background(p.SurfaceHover)), components.HoverTransition,
	).OnClick(func() {
		if item.flow != nil {
			a.showFlow(item.flow)
		} else {
			a.selectThread(item.thread.ID)
			if item.state == "async" {
				a.revealThreadQuestion(item.thread, "")
			}
		}
	})
	row.Children(func() {
		if item.thread != nil {
			renderProviderIcon(item.thread.Provider, 17, p)
		} else {
			ui.Icon(icons.split).Style(s.FontSize(17), s.TextColor(p.TextSecondary))
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Text(item.title).Style(s.Width(s.Fill), s.SingleLine(true), s.TextColor(p.Text), s.FontSize(14), s.FontWeight(components.WeightMedium))
			ui.Text(item.subtitle).Style(s.Width(s.Fill), s.SingleLine(true), s.TextColor(p.TextSecondary), s.FontSize(12))
		})
		switch item.state {
		case "async":
			label := a.tf("chat.pendingQuestions", map[string]any{"count": item.thread.pendingAsyncQuestions()})
			components.Badge(p.WarningBg, p.Warning, label)
		case "unread":
			ui.Box().Style(s.Width(8), s.Height(8), s.Radius(components.RadiusPill), s.Background(p.Unread))
		default:
			color := flowStateColor(p, item.state)
			components.Badge(flowStateBg(p, item.state), color, a.t("flow."+item.state))
		}
		ui.Icon(icons.chevronR).Style(s.FontSize(13), s.TextColor(p.TextMuted))
	})
}
