package coveui

import (
	"context"
	"fmt"
	"slices"
	"time"

	"cove/internal/components"
	"cove/internal/config"
	"cove/internal/git"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func rememberFlowThread(f *config.Flow, id string) {
	if id != "" && !slices.Contains(f.PastThreads, id) {
		f.PastThreads = append(f.PastThreads, id)
	}
}

func (a *App) budgetReached(f *config.Flow) bool {
	return f.TokenBudget > 0 && flowUsage(a, f).TotalTokens >= f.TokenBudget
}

func flowUsage(a *App, f *config.Flow) *MessageUsage {
	total := &MessageUsage{}
	snapshots := map[string]*MessageUsage{}
	add := func(u *MessageUsage) {
		total.TotalTokens += u.TotalTokens
		total.InputTokens += u.InputTokens
		total.OutputTokens += u.OutputTokens
		total.CachedTokens += u.CachedTokens
		total.ThinkingTokens += u.ThinkingTokens
		total.CostUSD += u.CostUSD
	}
	seen := map[string]bool{}
	ids := append([]string(nil), f.PastThreads...)
	for _, i := range flowOrder(f) {
		step := stepAt(f, i)
		ids = append(ids, step.ThreadID, step.Previous)
	}
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if th := a.threadByID(id); th != nil {
			for _, m := range th.Messages {
				if m == nil || m.Usage == nil {
					continue
				}
				u := m.Usage
				session := u.UsageSession
				// Legacy Codex app-server messages carry context usage. The exec
				// fallback reports individual turns without that field.
				if session == "" && th.Provider == ProviderCodex && u.ContextUsed > 0 {
					session = th.SessionID
				}
				if session == "" {
					add(u)
				} else if prev := snapshots[session]; prev == nil || prev.TotalTokens <= u.TotalTokens {
					snapshots[session] = u
				}
			}
		}
	}
	for _, u := range snapshots {
		add(u)
	}
	return total
}

func (a *App) renderFlowResults(p components.Palette, f *config.Flow, c *flowConsole, state string) {
	finding := -1
	if state == "revise" && f.Phase != "verify" {
		finding = findingStep(f)
	}
	hasReport := false
	for _, i := range []int{flowTest, flowReview} {
		if i == finding {
			a.renderFlowFinding(p, f, c)
			hasReport = true
			continue
		}
		step := stepAt(f, i)
		if f.Reviewed == "" || (!step.Done && step.ReportID == "") {
			continue
		}
		text := a.flowReport(f, i)
		if text == "" {
			continue
		}
		label := a.t("flow.testResult")
		if i == flowReview {
			label = a.t("flow.review")
		}
		a.renderResultRow(p, c.scope+"-"+flowSteps[i], label, text, step.Done, nil)
		hasReport = true
	}
	if hasReport {
		components.Divider(p)
	}
	if f.Reviewed == "" && state == "checkpoint" {
		if fixTh := a.threadByID(f.Steps[flowFix].ThreadID); fixTh != nil {
			a.renderMemberFiles(p, fixTh, c.scope+"-checkpoint")
			return
		}
	}
	a.renderFlowDiff(p, f, c.scope+"-results")
}

func (a *App) renderResultRow(p components.Palette, key, label, report string, passed bool, inspect func()) {
	color, icon := p.Warning, icons.alertCircle
	if passed {
		color, icon = p.Success, icons.checkCircle
	}
	ui.Column().Key("report-"+key).Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Icon(icon).Style(s.TextColor(color), s.FontSize(16), s.NoShrink(true))
			flowLabel(p, label)
			if inspect != nil {
				ui.Box().Style(s.Grow(1))
				components.GhostButton(p, a.t("flow.findingDetails"), nil, p.TextSecondary, false).Key("finding-details-" + key).Style(s.Padding(2, 5)).OnClick(inspect)
			}
		})
		if report != "" {
			ui.Box().Style(s.Width(s.Fill), s.Padding(0, 0, 0, 24)).Children(func() {
				ui.Text(report).Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(p.TextSecondary))
			})
		}
	})
}

func (a *App) touchFlowDiff(key flowDiffKey) {
	order := a.flow.diffOrder
	if i := slices.Index(order, key); i >= 0 {
		order = slices.Delete(order, i, i+1)
	}
	a.flow.diffOrder = append(order, key)
}

func (a *App) flowDiffLookup(key flowDiffKey) ([]*DiffFile, bool) {
	files, ok := a.flow.diffCache[key]
	if ok {
		a.touchFlowDiff(key)
	}
	return files, ok
}

func (a *App) flowDiffStore(key flowDiffKey, files []*DiffFile) {
	if a.flow.diffCache == nil {
		a.flow.diffCache = make(map[flowDiffKey][]*DiffFile)
	}
	a.flow.diffCache[key] = files
	a.touchFlowDiff(key)
	if len(a.flow.diffOrder) > flowDiffCacheLimit {
		delete(a.flow.diffCache, a.flow.diffOrder[0])
		a.flow.diffOrder = slices.Delete(a.flow.diffOrder, 0, 1)
	}
}

func (a *App) dropFlowDiffs(f *config.Flow) {
	// Other flows sharing these Git objects can reload them on a cache miss.
	a.flow.diffOrder = slices.DeleteFunc(a.flow.diffOrder, func(key flowDiffKey) bool {
		if key.reviewed == f.Reviewed || key.base == f.BaseSHA {
			delete(a.flow.diffCache, key)
			return true
		}
		return false
	})
}

func (a *App) renderFlowDiff(p components.Palette, f *config.Flow, scope string) {
	if f.BaseSHA == "" || f.Reviewed == "" {
		components.CompactEmptyState(p, icons.fileCode, a.t("flow.noReview"), "")
		return
	}
	repo := a.repoByID(f.RepoID)
	if repo == nil || repo.IsDemo {
		components.CompactEmptyState(p, icons.folder, a.t("flow.repoRequired"), "")
		return
	}
	root, base, reviewed := repo.Path, f.BaseSHA, f.Reviewed
	cacheKey := flowDiffKey{root: root, base: base, reviewed: reviewed}
	selected := a.flowDiffSelected(scope)
	type result struct {
		files []*DiffFile
		err   error
	}
	var initial *result
	if cached, ok := a.flowDiffLookup(cacheKey); ok {
		initial = &result{files: cached}
	}
	diff := ui.NewSignal[*result](initial)
	if initial == nil {
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		// Read committed objects only. A late response belongs to its original view.
		go func() {
			changes, err := git.DiffBetweenRefs(ctx, root, base, reviewed)
			files := make([]*DiffFile, 0, len(changes))
			for _, ch := range changes {
				if ctx.Err() != nil {
					return
				}
				files = append(files, newDiffFile(ch.Name, ch.Path, ch.ChangeKind, ch.OldContent, ch.NewContent))
			}
			a.postOnUI(func() {
				if ctx.Err() == nil && !a.flow.closed {
					if err == nil && a.flowInRuns(f) {
						a.flowDiffStore(cacheKey, files)
					}
					diff.Set(&result{files, err})
				}
			})
		}()
	}
	ui.Dynamic(func() {
		res := diff.Get()
		if res == nil {
			agentCaption(p, a.t("flow.loadingDiff"))
			return
		}
		if res.err != nil {
			ui.Text(res.err.Error()).Style(s.Width(s.Fill), s.TextColor(p.Danger))
			return
		}
		if len(res.files) == 0 {
			components.CompactEmptyState(p, icons.fileCode, a.t("diff.emptyTitle"), "")
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			flowLabel(p, a.t("diff.changes"))
			components.Badge(p.SurfaceMuted, p.TextSecondary, fmt.Sprint(len(res.files)))
			ui.Box().Style(s.Grow(1))
			ui.Text(fmt.Sprintf("%.7s → %.7s", base, reviewed)).Tooltip(base+" → "+reviewed).Style(s.Font(p.EffectiveMonoFont()), s.TextColor(p.TextMuted), s.FontSize(11), s.SingleLine(true))
		})
		renderFlowFiles(p, scope, selected, res.files)
	})
}

func renderFlowFiles(p components.Palette, scope string, selected *ui.Signal[string], files []*DiffFile) {
	if selected == nil {
		selected = ui.NewSignal("")
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		for _, file := range files {
			expanded := func() bool { return selected.Get() == file.Path }
			ui.Column().Key(scope+"-output-"+file.Path).Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				ui.ButtonBase().Key(scope+"-change-"+file.Path).Label(file.Path).Tooltip(file.Path).Style(
					s.Width(s.Fill), s.Padding(7, 8), s.Radius(8), s.Gap(9), s.Align(s.Center), s.Cursor(s.CursorPointer),
					s.Background(func() s.Color {
						if expanded() {
							return p.SurfaceMuted
						}
						return s.Transparent
					}),
					s.Hover(s.Background(p.SurfaceHover)), components.HoverTransition,
				).OnClick(func() {
					if selected.Peek() == file.Path {
						selected.Set("")
					} else {
						selected.Set(file.Path)
					}
				}).Children(func() {
					components.AnimatedChevron(icons.chevronR, expanded, 11, p.TextMuted)
					kind := p.Warning
					switch file.ChangeKind {
					case "A":
						kind = p.Success
					case "D":
						kind = p.Danger
					}
					ui.Text(file.ChangeKind).Style(s.Font(p.EffectiveMonoFont()), s.FontSize(11), s.TextColor(kind), s.NoShrink(true))
					ui.Text(file.Path).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(12), s.Font(p.EffectiveMonoFont()), s.TextColor(p.Text))
					stats := s.Of(s.Font(p.EffectiveMonoFont()), s.FontSize(11), s.FontFeatures(components.TabularNums), s.NoShrink(true))
					if file.Added > 0 {
						ui.Textf("+%d", file.Added).Style(stats, s.TextColor(p.Success))
					}
					if file.Deleted > 0 {
						ui.Textf("-%d", file.Deleted).Style(stats, s.TextColor(p.Danger))
					}
				})
				if file.PanelDiff != nil {
					ui.Show(expanded, func() {
						ui.Box().Key(scope+"-diff-"+file.Path).Style(
							s.Width(s.Fill), s.Radius(8), s.BorderWidth(1), s.BorderColor(p.BorderSubtle),
							s.Overflow(s.Clip), components.DisclosureTransition,
						).Children(func() {
							renderFlowFileDiff(p, file)
						})
					})
				}
			})
		}
	})
}

func renderFlowFileDiff(p components.Palette, file *DiffFile) {
	// The inspector can display the same file concurrently. Share buffers,
	// but keep the editor mount and scroll position local to this row.
	source := file.PanelDiff
	diff := &editor.DiffState{
		Old: source.Old, New: source.New, Layout: editor.DiffUnified,
		Inline: source.Inline, Indicators: source.Indicators, LineSelection: true,
		Wrap: true, Font: source.Font, FitContent: source.New.LineCount()+file.Deleted <= 10,
	}
	diff.Font.Family = p.EffectiveMonoFont()
	view := editor.DiffView(diff).Style(s.Width(s.Fill))
	if !diff.FitContent {
		view.Style(s.Height(234))
	}
}

func recordFlow(f *config.Flow, state, step, provider string) {
	if n := len(f.History); n > 0 {
		last := f.History[n-1]
		if last.State == state && ((last.Step == step && last.Provider == provider) || (step == "" && provider == "")) {
			return
		}
	}
	f.History = append(f.History, config.FlowEvent{At: time.Now().Unix(), State: state, Step: step, Provider: provider})
	if len(f.History) > 300 {
		f.History = f.History[len(f.History)-300:]
	}
}

func (a *App) renderFlowHistory(p components.Palette, f *config.Flow, scope string) {
	if len(f.History) == 0 {
		flowLabel(p, a.t("flow."+a.flowStatus(f)))
		return
	}
	ui.ScrollView().Key(scope+"-history-scroll").Style(s.Width(s.Fill), s.MaxHeight(260), s.Gap(6), components.DisclosureTransition).Children(func() {
		for i := len(f.History) - 1; i >= 0; i-- {
			event := f.History[i]
			ui.Row().Key(fmt.Sprintf("%s-event-%d", scope, i)).Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Text(time.Unix(event.At, 0).Format("01-02 15:04:05")).Style(s.Font(p.EffectiveMonoFont()), s.FontFeatures(components.TabularNums), s.FontSize(11), s.TextColor(p.TextMuted), s.NoShrink(true))
				if event.Provider != "" {
					renderProviderIcon(Provider(event.Provider), 15, p)
				}
				ui.Text(a.t("flow."+event.State)).Style(s.FontSize(13), s.FontWeight(components.WeightMedium), s.TextColor(p.Text), s.NoShrink(true))
				if event.Step != "" {
					ui.Text(event.Step).Tooltip(event.Step).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(12), s.TextColor(p.TextMuted))
				}
			})
		}
	})
}
