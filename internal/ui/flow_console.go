package coveui

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"cove/internal/components"
	"cove/internal/config"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

type convScrollState struct {
	scroll      *ui.ScrollState
	forceBottom bool
	lastMaxY    float32
}

type flowConsole struct {
	cleanup                                             flowCleanupDialog
	rerun                                               flowRerunDialog
	run                                                 *config.Flow
	zoom                                                *ui.Signal[float32]
	graphScroll                                         *ui.ScrollState
	graphViewWidth                                      float32
	hoveredNode                                         *ui.Signal[int]
	fitGraph                                            func()
	editing                                             *ui.Signal[bool]
	view, member, tab                                   *ui.Signal[int]
	open, activity, autoFix, request, options, goalOpen *ui.Signal[bool]
	feedback                                            *ui.Signal[string]
	inspect                                             func(int)
	inline                                              bool
	scope                                               string
	hostThreadID                                        string
	pane                                                *ChatPane
	drafts                                              map[int]*ui.Signal[string]
	convScrolls                                         map[string]*convScrollState
}

func (c *flowConsole) ensureGraphScroll() *ui.ScrollState {
	if c.graphScroll == nil {
		c.graphScroll = ui.NewScrollState()
	}
	return c.graphScroll
}

func (c *flowConsole) ensureHoveredNode() *ui.Signal[int] {
	if c.hoveredNode == nil {
		c.hoveredNode = ui.NewSignal(-1)
	}
	return c.hoveredNode
}

func (c *flowConsole) scrollFor(slug string) *convScrollState {
	if c.convScrolls == nil {
		c.convScrolls = make(map[string]*convScrollState)
	}
	st, ok := c.convScrolls[slug]
	if !ok {
		st = &convScrollState{
			scroll:      ui.NewScrollState(),
			forceBottom: true,
		}
		c.convScrolls[slug] = st
	}
	return st
}

func newFlowConsole(f *config.Flow, i int) *flowConsole {
	c := &flowConsole{
		run:         f,
		zoom:        ui.NewSignal(float32(1)),
		graphScroll: ui.NewScrollState(),
		hoveredNode: ui.NewSignal(-1),
		view:        ui.NewSignal(0), member: ui.NewSignal(i), open: ui.NewSignal(true), tab: ui.NewSignal(0),
		goalOpen: ui.NewSignal(false), options: ui.NewSignal(false), activity: ui.NewSignal(false), autoFix: ui.NewSignal(false), request: ui.NewSignal(false),
		feedback: ui.NewSignal(f.Feedback), scope: "detail-" + f.ID, drafts: make(map[int]*ui.Signal[string]),
	}
	c.inspect = func(index int) { c.member.Set(index); c.open.Set(true); c.tab.Set(0) }
	return c
}

func (a *App) renderFlowConsole(p components.Palette, f *config.Flow) {
	if f == nil {
		return
	}
	panel := newFlowConsole(f, a.flow.initialMember)
	if a.flow.initialTab == 1 {
		panel.tab.Set(1)
		a.flow.initialTab = 0
	}
	a.renderFlowRerunDialog(p, panel)
	a.renderFlowCleanupDialog(p, panel)
	if f.Archived {
		panel.view.Set(1)
	}
	ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
			ui.ScrollView().Key("flow-main-"+f.ID).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(16, 22), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.MaxWidth(820), s.Gap(11)).Children(func() {
					ui.Dynamic(func() {
						a.sig.flowRev.Get()
						ui.DynamicOn(a.flowStatusKey, func(_ uint64) { a.renderFlowDetail(p, f, panel) })
					})
				})
			})
			ui.Dynamic(func() {
				a.sig.flowRev.Get()
				th := a.threadByID(f.Steps[flowPlan].ThreadID)
				canLead := th != nil && canMessageStep(f, flowPlan)
				if !canLead {
					return
				}
				ui.Row().Key("flow-lead-bar-"+f.ID).Style(s.Width(s.Fill), s.Padding(8, 16), s.Gap(8), s.Align(s.Center), s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.BorderSubtle)).Children(func() {
					a.renderMemberPicker(p, f, panel)
					a.renderFlowComposer(p, f, panel, flowPlan, th, true)
				})
			})
		})
		ui.Show(panel.open.Get, func() {
			ui.Column().Key("flow-inspector").Style(
				s.Width(s.Percent(32)), s.MinWidth(290), s.MaxWidth(440), s.Height(s.Fill),
				s.BorderWidth(0, 0, 0, 1), s.BorderColor(p.BorderSubtle), s.Background(p.Stage),
				s.Padding(16), s.Gap(12),
				components.SidePanelRightTransition,
			).Children(func() {
				ui.Dynamic(func() { a.sig.flowRev.Get(); a.renderFlowConversation(p, f, panel) })
			})
		})
	})
}

func (a *App) renderMemberPicker(p components.Palette, f *config.Flow, c *flowConsole) {
	opts := []flowOption{}
	for _, j := range flowOrder(f) {
		name := stepTitle(a, f, j)
		if j == flowPlan {
			name = a.t("flow.lead")
		}
		opts = append(opts, flowOption{fmt.Sprint(j), "@ " + name})
	}
	a.flowPickerLabeled(p, "target", fmt.Sprint(c.member.Get()), "@", opts, func(id string) { var target int; fmt.Sscan(id, &target); c.inspect(target) })
}

func flowOrder(f *config.Flow) []int {
	indexes := append([]int{flowPlan}, workerIndexes(f)...)
	indexes = append(indexes, flowTest, flowReview)
	if f.Steps[flowFix].ThreadID != "" || f.Phase == "fix" {
		indexes = append(indexes, flowFix)
	}
	return indexes
}

// Layout uses dependency levels, not execution progress. Completed jobs must
// remain visible as predecessors while the next batch runs.
func flowLevels(f *config.Flow) [][]int {
	levels := [][]int{{flowPlan}}
	probe := config.Flow{Tasks: slices.Clone(f.Tasks)}
	for i := range probe.Tasks {
		probe.Tasks[i].Integrated = false
	}
	if len(probe.Tasks) == 0 {
		levels = append(levels, workerIndexes(f))
	} else {
		for n := 0; n < len(probe.Tasks); {
			ready := readyWorkers(&probe)
			if len(ready) == 0 {
				break
			}
			levels = append(levels, ready)
			for _, i := range ready {
				probe.Tasks[i-firstTask].Integrated = true
			}
			n += len(ready)
		}
		// Keep cyclic or dangling-dependency tasks visible in a fallback level
		// instead of silently dropping them from the DAG.
		var remaining []int
		for i := range probe.Tasks {
			if !probe.Tasks[i].Integrated {
				remaining = append(remaining, firstTask+i)
			}
		}
		if len(remaining) > 0 {
			levels = append(levels, remaining)
		}
	}
	levels = append(levels, []int{flowReview})
	orderFlowLevels(f, levels)
	return levels
}

// orderFlowLevels applies a stable single-pass barycenter sort per worker level
// so tasks align vertically with their predecessors and minimize edge crossings.
func orderFlowLevels(f *config.Flow, levels [][]int) {
	if len(levels) <= 3 || len(f.Tasks) == 0 {
		return
	}
	pos := map[int]float32{flowPlan: 0.5}
	for lv := 1; lv < len(levels)-1; lv++ {
		level := levels[lv]
		if lv > 1 && len(level) > 1 {
			score := make(map[int]float32, len(level))
			for row, idx := range level {
				var sum float32
				var count int
				if idx >= firstTask && idx-firstTask < len(f.Tasks) {
					for _, dep := range f.Tasks[idx-firstTask].DependsOn {
						if p, ok := pos[ownerIndex(f, dep)]; ok {
							sum += p
							count++
						}
					}
				}
				if count > 0 {
					score[idx] = sum / float32(count)
				} else {
					score[idx] = float32(row) / float32(len(level)-1)
				}
			}
			slices.SortStableFunc(level, func(a, b int) int {
				sa, sb := score[a], score[b]
				switch {
				case sa < sb:
					return -1
				case sa > sb:
					return 1
				default:
					return 0
				}
			})
		}
		denom := float32(max(1, len(level)-1))
		for row, idx := range level {
			if len(level) == 1 {
				pos[idx] = 0.5
			} else {
				pos[idx] = float32(row) / denom
			}
		}
	}
}

func flowStepState(f *config.Flow, i int) string {
	st := stepAt(f, i)
	switch {
	case st.Skipped:
		return "skipped"
	case st.Running:
		if i >= firstTask || i == flowFront || i == flowBack {
			return "build"
		}
		return flowSteps[i]
	case st.Hold != "":
		return st.Hold
	case st.Done:
		return "done"
	case editableWorker(f, i):
		return "queued"
	default:
		return "ready"
	}
}

func canMessageStep(f *config.Flow, i int) bool {
	if f.Archived || stepAt(f, i).Skipped {
		return false
	}
	// Lead, Test, Review, and Fix share trees[0]. Never start a concurrent manual
	// turn while another shared-checkout step is actively running.
	if i == flowPlan || i == flowTest || i == flowReview || i == flowFix {
		for _, other := range []int{flowPlan, flowTest, flowReview, flowFix} {
			if other != i && f.Steps[other].Running {
				return false
			}
		}
	}
	// Never start a manual turn in a checkout while Git or a verification
	// command owns it, or while the reviewed result awaits delivery.
	switch f.State {
	case "build", "plan", "split", "test", "review", "fix", "paused", "failed", "quota", "confirm", "integrate", "checkpoint", "revise":
		return true
	}
	return false
}

func (a *App) renderFlowConversation(p components.Palette, f *config.Flow, panel *flowConsole) {
	order := flowOrder(f)
	i := panel.member.Get()
	if !slices.Contains(order, i) {
		i = flowPlan
	}
	step := stepAt(f, i)
	role := stepRole(f, i)
	th := a.threadByID(step.ThreadID)
	title := stepTitle(a, f, i)
	if i == flowPlan {
		title = a.t("flow.lead")
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
		ui.Text(a.t("flow.conversation")).Style(s.FontSize(13), s.FontWeight(components.WeightMedium), s.TextColor(p.Text), s.SingleLine(true), s.MinWidth(0), s.Grow(1))
		pos := slices.Index(order, i)
		if pos < 0 {
			pos = 0
		}
		if len(order) > 1 {
			ui.Text(fmt.Sprintf("%d/%d", pos+1, len(order))).Style(s.FontSize(11), s.FontFeatures(components.TabularNums), s.TextColor(p.TextMuted), s.NoShrink(true))
		}
		for _, dir := range []int{-1, 1} {
			label, icon := a.t("flow.prevMember"), icons.chevronL
			if dir > 0 {
				label, icon = a.t("flow.nextMember"), icons.chevronR
			}
			components.IconButton(p, label, icon, false).Key(fmt.Sprint("step-", dir)).Tooltip(label).OnClick(func() {
				if len(order) == 0 {
					return
				}
				// Preserve the active Chat/Changes tab while stepping through members.
				panel.member.Set(order[(pos+dir+len(order))%len(order)])
				panel.open.Set(true)
			})
		}
		components.IconButton(p, a.t("flow.closeMember"), icons.closeX, false).Key("close-member").Tooltip(a.t("flow.closeMember")).OnClick(func() { panel.open.Set(false) })
	})
	components.Divider(p)
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		renderProviderIcon(Provider(role.Provider), 18, p)
		ui.Text(title).Tooltip(tooltipText(title)).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.TextColor(p.Text), s.FontSize(14), s.LetterSpacing(components.TrackingHeading), s.FontWeight(components.WeightMedium))
		state := a.liveNodeState(f, i)
		color := flowStateColor(p, state)
		components.Badge(flowStateBg(p, state), color, a.t("flow."+state))
	})
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
		agentCaption(p, joinNotificationParts(modelLabelFor(Provider(role.Provider)), role.Model))
		if canRerunIntegrated(f, i) {
			ui.Box().Style(s.Grow(1))
			a.renderRerunButton(p, panel, i, panel.scope+"-inspector-rerun", a.t("flow.rerun"))
		}
	})
	if th != nil {
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
			if th.Branch != "" {
				ui.Icon(icons.branch).Style(s.FontSize(13), s.TextColor(p.TextMuted), s.NoShrink(true))
				ui.Text(th.Branch).Tooltip(th.Branch).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Font(p.EffectiveMonoFont()), s.TextColor(p.TextMuted), s.FontSize(12))
			} else {
				ui.Box().Style(s.Grow(1))
			}
			components.GhostButton(p, a.t("flow.session"), icons.arrowRight, p.TextSecondary, false).Key("open-session-" + stepSlug(f, i)).OnClick(func() { a.openFlowThread(th.ID) })
		})
	}
	components.Segmented(p, panel.tab, true, a.t("flow.chatTab"), a.t("flow.memberChanges"))
	slug := stepSlug(f, i)
	ui.Box().Key("conversation-wrap-"+slug).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Dynamic(func() {
			// Allow viewing committed review diffs even if the step's live thread was cleaned up.
			if panel.tab.Get() == 1 {
				ui.ScrollView().Key("conversation-changes-"+slug).Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(10)).Children(func() {
					scope := "inspector-" + slug
					if (i == flowReview || i == flowTest) && f.Reviewed != "" {
						a.renderFlowDiff(p, f, scope)
						return
					}
					if th == nil {
						components.CompactEmptyState(p, icons.fileCode, a.memberEmptyCopy(f, i), "")
						return
					}
					// Keep Changes tab independent of chatRev so streaming tokens never
					// restart git diff or collapse an expanded file diff.
					ui.Dynamic(func() {
						trackRev(&th.turnRev)
						a.renderMemberFiles(p, th, scope)
					})
				})
				return
			}
			if th == nil {
				ui.ScrollView().Key("conversation-empty-"+slug).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					components.CompactEmptyState(p, icons.chatIcon, a.memberEmptyCopy(f, i), "")
				})
				return
			}
			cs := panel.scrollFor(slug)
			// Auto-scroll to the latest message on first open/member switch, and keep
			// following live streaming output while the user stays near the bottom.
			ui.Effect(func() {
				trackRev(&th.turnRev)
				a.trackChat(&th.outputRev)
				maxY := cs.scroll.MaxY()
				curY := ui.Untrack(func() float32 { return cs.scroll.Y() })
				if cs.forceBottom {
					if maxY > 0 {
						cs.scroll.ScrollTo(0, maxY)
						cs.forceBottom = false
						cs.lastMaxY = maxY
					}
					return
				}
				if maxY > cs.lastMaxY && (cs.lastMaxY <= 0 || curY >= cs.lastMaxY-48) {
					cs.scroll.ScrollTo(0, maxY)
				}
				cs.lastMaxY = maxY
			})
			ui.ScrollView().Key("conversation-"+slug).TrackScroll(cs.scroll).Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(10)).Children(func() {
				ui.Dynamic(func() {
					trackRev(&th.turnRev)
					a.trackChat(&th.outputRev)
					if role.Prompt != "" {
						ui.Text(truncateRunes(role.Prompt, 300)).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(p.TextSecondary))
					}
					// Render in chronological order so the conversation reads top-to-bottom toward the composer.
					for n := 0; n < len(th.Messages); n++ {
						msg := th.Messages[n]
						if msg.Tools != nil {
							for j, tool := range msg.Tools.Items {
								label := tool.Label
								if label == "" {
									label = tool.Target
								}
								if label == "" {
									continue
								}
								ui.Row().Key(fmt.Sprintf("tool-%s-%d", msg.ID, j)).Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
									color := p.Success
									if tool.Running {
										color = p.Link
									} else if tool.Failed {
										color = p.Danger
									}
									ui.Icon(flowDot).Style(s.FontSize(11), s.TextColor(color))
									ui.Text(label).Tooltip(label).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(12), s.TextColor(p.TextSecondary))
								})
							}
						}
						if msg.flowSplit {
							continue
						}
						text := msg.Text
						if !msg.IsUser && step.ReportID != "" && step.ReportID == msg.ID {
							text = a.flowReport(f, i)
						}
						if text == "" {
							continue
						}
						if msg.IsUser {
							ui.Column().Key("message-"+msg.ID).Style(s.AlignSelf(s.End), s.MaxWidth(s.Percent(90)), s.Padding(9, 12), s.Radius(14), s.Background(p.SurfaceMuted)).Children(func() {
								ui.Text(text).Style(s.FontSize(13), s.TextColor(p.Text))
							})
						} else {
							ui.Column().Key("message-"+msg.ID).Style(s.Width(s.Fill), s.Padding(11, 12), s.Gap(8), s.Radius(12), s.Background(p.Surface), s.BorderWidth(1), s.BorderColor(p.BorderSubtle)).Children(func() {
								agentCaption(p, joinNotificationParts(providerDisplayName(th.Provider), msg.WorkDuration, a.formatUsageSummary(msg.Usage)))
								markdown.View(formatMarkdownLinks(text, th.WorktreePath, false), a.markdownLinkOptions(&a.MarkdownOpts, a.focusedPane(), th)).Style(s.Width(s.Fill), s.FontWeight(components.WeightRegular))
							})
						}
					}
				})
			})
			ui.Show(func() bool {
				return !cs.forceBottom && cs.scroll.MaxY() > 40 && cs.scroll.Y() < cs.scroll.MaxY()-48
			}, func() {
				jump := ui.ButtonBase().Key("conv-jump-bottom-"+slug).Label(a.t("chat.scrollToBottom")).Style(
					s.Position(s.Absolute), s.Right(8), s.Bottom(8), s.ZIndex(10),
					s.Padding(5, 10), s.Radius(components.RadiusPill), s.Gap(4), s.Align(s.Center),
					s.Background(p.Surface), s.BorderWidth(1), s.BorderColor(p.Border),
					s.Shadow(s.BoxShadow{Y: 4, Blur: 12, Color: p.ShadowSoft}),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(p.SurfaceHover), s.BorderColor(p.BorderStrong)),
					components.FloatingPillTransition, components.PressScale(0.96),
				).OnClick(func() {
					cs.scroll.ScrollTo(0, cs.scroll.MaxY(), components.AnimFast)
				})
				jump.Children(func() {
					ui.Icon(icons.arrowDown).Style(s.FontSize(12), s.TextColor(p.TextSecondary))
					ui.Text(a.t("chat.scrollToBottom")).Style(s.FontSize(11), s.FontWeight(components.WeightMedium), s.TextColor(p.Text), s.SingleLine(true))
				})
			})
		})
	})
	if th == nil || !canMessageStep(f, i) || i == flowPlan {
		return
	}
	ui.Show(func() bool { return panel.tab.Get() == 0 }, func() {
		a.renderFlowComposer(p, f, panel, i, th, false)
	})
}

func (a *App) renderFlowComposer(p components.Palette, f *config.Flow, panel *flowConsole, i int, th *Thread, lead bool) {
	step := stepAt(f, i)
	if panel.drafts[i] == nil {
		panel.drafts[i] = ui.NewSignal("")
	}
	draft := panel.drafts[i]
	send := func() {
		text := strings.TrimSpace(draft.Peek())
		if text == "" || a.threadByID(step.ThreadID) != th {
			return
		}
		target, to := i, th
		if lead && strings.HasPrefix(text, "@") {
			id := strings.TrimPrefix(strings.Fields(text)[0], "@")
			target = mentionTarget(f, id)
			if target < 0 {
				a.toast(a.t("flow.mentionHint"))
				return
			}
			text = strings.TrimSpace(strings.TrimPrefix(text, "@"+id))
			panel.inspect(target)
			to = a.threadByID(stepAt(f, target).ThreadID)
			if text == "" || to == nil {
				return
			}
		}
		if !canMessageStep(f, target) || a.isRemovingWorktree(to) || !a.checkAgentCLI(to.Provider) {
			return
		}
		if !a.EnabledAgents[to.Provider] {
			a.toast(a.t("flow.disabledAgent"))
			return
		}
		if to.actionState() != "" {
			a.openFlowThread(to.ID)
			return
		}
		cs := panel.scrollFor(stepSlug(f, target))
		cs.forceBottom = true
		cs.scroll.ScrollTo(0, math.MaxFloat32)
		a.sendOrQueuePrompt(nil, to, text, nil, nil)
		draft.Set("")
		a.Sync()
	}
	if lead {
		ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			components.TextField(p, "lead-note-"+f.ID, draft, a.t("flow.leadMessage")).OnSubmit(send)
		})
	} else {
		var area *ui.TextAreaElement
		area = ui.TextAreaBase(draft).Placeholder(a.t("flow.message")).Lines(2, 6).
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyEnter {
					return false
				}
				if k.Mods == ui.Cmd {
					selStart, selEnd := area.TextSelection()
					area.ReplaceText(selStart, selEnd, "\n")
					return true
				}
				if k.Mods == 0 {
					send()
					return true
				}
				return false
			})
		area.Key("note-"+stepSlug(f, i)).Label(a.t("flow.message")).
			Style(
				s.Width(s.Fill), s.Padding(10, 12), s.FontSize(13),
				s.TextColor(p.Text), s.PlaceholderColor(p.TextMuted),
				s.Background(p.Background), s.BorderWidth(1), s.BorderColor(p.Border),
				s.Radius(components.RadiusControl),
				s.Hover(s.BorderColor(p.BorderStrong)),
				s.Focused(s.BorderColor(p.BorderStrong)),
				components.HoverTransition,
			)
	}
	if lead {
		components.IconButton(p, a.t("flow.sendLead"), icons.send, false).Key("send-lead").Tooltip(a.t("chat.send")).Disabled(func() bool { return strings.TrimSpace(draft.Get()) == "" }).OnClick(send)
	} else {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			components.PrimaryButton(p, a.t("chat.send"), icons.send).Key("send-note").Disabled(func() bool { return strings.TrimSpace(draft.Get()) == "" }).OnClick(send)
		})
	}
}

func (a *App) memberEmptyCopy(f *config.Flow, i int) string {
	step := stepAt(f, i)
	if step.Skipped {
		return a.t("flow.skipped")
	}
	if step.ThreadID != "" {
		return a.t("flow.missing")
	}
	if step.Done || nodeState(f, i) == "done" {
		return a.t("flow.done")
	}
	if f.State == "cancelled" {
		return a.t("flow.cancelled")
	}
	return a.t("flow.beforeStart")
}

func (a *App) renderMemberFiles(p components.Palette, th *Thread, scope string) {
	files := th.Files
	if len(files) == 0 {
		for j := len(th.Messages) - 1; j >= 0; j-- {
			if diff := th.Messages[j].InlineDiff; diff != nil && len(diff.Files) > 0 {
				files = diff.Files
				break
			}
		}
	}
	if len(files) == 0 {
		components.CompactEmptyState(p, icons.fileCode, a.t("diff.emptyTitle"), "")
		return
	}
	renderFlowFiles(p, scope, a.flowDiffSelected(scope), files)
}

// Explicit task IDs take precedence. An ambiguous provider name must never
// silently send a private instruction to the first matching session.
func mentionTarget(f *config.Flow, id string) int {
	if id == "" {
		return -1
	}
	if index := ownerIndex(f, id); index >= 0 {
		return index
	}
	match := -1
	for _, i := range flowOrder(f) {
		role := stepRole(f, i)
		if i < firstTask && flowSteps[i] == id {
			return i
		}
		if strings.EqualFold(id, role.Name) || strings.EqualFold(id, role.Provider) {
			if match >= 0 {
				return -1
			}
			match = i
		}
	}
	return match
}
