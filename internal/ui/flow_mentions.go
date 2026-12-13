package coveui

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"cove/internal/components"
	"cove/internal/config"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type teamSuggestion struct {
	handle, detail string
	provider       Provider
}

var mentionPrefix = regexp.MustCompile(`(?:^|[\s,，;；。:：、\p{Han}])@([\pL\pN_-]*)$`)

func (a *App) teamSuggestions(query string, workers []config.TeamWorker) []teamSuggestion {
	var items []teamSuggestion
	query = strings.ToLower(query)
	for _, opt := range a.selectableAgents() {
		if strings.HasPrefix(strings.ToLower(opt.Name), query) || strings.HasPrefix(strings.ToLower(opt.CLI), query) {
			name := opt.Name
			if strings.Contains(name, " ") {
				name = opt.CLI
			}
			items = append(items, teamSuggestion{"@" + name, opt.Label, opt.Provider})
		}
	}
	roles := make([]config.AgentRole, 0, len(workers)+len(a.flow.roles))
	for _, w := range workers {
		if w.Role.Name != "" && !slices.ContainsFunc(roles, w.Role.Equal) {
			roles = append(roles, w.Role)
		}
	}
	for _, r := range a.flow.roles {
		if !slices.ContainsFunc(workers, func(w config.TeamWorker) bool { return strings.EqualFold(w.Role.Name, r.Name) }) {
			roles = append(roles, r)
		}
	}
	for _, r := range roles {
		if !a.canSelectAgent(Provider(r.Provider)) || !strings.Contains(strings.ToLower(r.Name), query) {
			continue
		}
		// Brackets preserve a saved role's identity even for names with spaces
		// or a name shared with a CLI.
		handle := "@[" + r.Name + "]"
		if role, ok := a.mentionedRole(r.Name, workers); ok && role.ID == r.ID && teamHandle.FindString("@"+r.Name) == "@"+r.Name {
			handle = "@" + r.Name
		}
		items = append(items, teamSuggestion{handle, modelLabelFor(Provider(r.Provider)), Provider(r.Provider)})
	}
	return items
}

func (a *App) renderTeamMentions(p components.Palette, key string, team *chatTeam, th *Thread, input *ui.Signal[string], area **ui.TextAreaElement) func(ui.TextKey) bool {
	selected := ui.NewSignal(0)
	scroll := ui.NewScrollState()
	var previous string
	var start, end int
	var items []teamSuggestion
	pick := func(i int) {
		if i < 0 || i >= len(items) || *area == nil {
			return
		}
		left, right := (*area).TextSelection()
		if left != end || right != end || input.Peek() != previous {
			return
		}
		(*area).ReplaceText(start, end, items[i].handle+" ")
		(*area).Focus()
	}
	ui.Dynamic(func() {
		items = nil
		if !team.active() {
			return
		}
		text := input.Get()
		if previous != text {
			previous = text
			selected.Set(0)
			scroll.ScrollTo(0, 0)
		}
		if *area == nil {
			return
		}
		pos, to := (*area).TextSelection()
		if pos != to || pos > utf8.RuneCountInString(text) {
			return
		}
		match := mentionPrefix.FindStringSubmatch(string([]rune(text)[:pos]))
		if len(match) == 0 {
			return
		}
		start, end = pos-1-utf8.RuneCountInString(match[1]), pos
		var workers []config.TeamWorker
		if th != nil && th.Team != nil {
			workers = th.Team.Workers
		} else if team.mode.Get() == "custom" {
			workers = team.workers
		}
		items = a.teamSuggestions(match[1], workers)
		idx := selected.Get()
		if len(items) == 0 || idx < 0 {
			return
		}

		components.Inset(p).Key(key+"-suggest").Style(s.Width(s.Fill), s.Padding(4), s.Gap(2), components.DisclosureTransition).Children(func() {
			ui.ScrollView().Key(key+"-suggest-scroll").TrackScroll(scroll).Style(s.Width(s.Fill), s.MaxHeight(150)).Children(func() {
				for i := range items {
					item := items[i]
					row := ui.ButtonBase().Label(item.handle).Key(fmt.Sprintf("%s-m-%d-%s", key, i, item.handle)).KeepFocus().Style(
						s.Width(s.Fill), s.Height(30), s.Padding(0, 9), s.Radius(8),
						s.Align(s.Center), s.Gap(8), s.Cursor(s.CursorPointer),
						s.Hover(s.Background(p.SurfaceHover)), components.HoverTransition,
					).OnClick(func() { pick(i) })
					if i == idx {
						row.Style(s.Background(p.SurfaceActive))
					}
					row.Children(func() {
						renderProviderIcon(item.provider, 15, p)
						ui.Text(item.handle).Style(s.TextColor(p.Text), s.FontSize(13), s.MinWidth(0), s.Grow(1), s.SingleLine(true))
						agentCaption(p, item.detail)
						if i == idx {
							components.Keycap(p, "↵", false)
						}
					})
				}
			})
		})
	})
	return func(k ui.TextKey) bool {
		idx := selected.Peek()
		if idx < 0 || len(items) == 0 || previous != k.Text() {
			return false
		}
		if k.Mods != 0 {
			if k.Key == ui.KeyLeft || k.Key == ui.KeyRight || k.Key == ui.KeyUp || k.Key == ui.KeyDown {
				selected.Set(-1)
			}
			return false
		}
		left, right := (*area).TextSelection()
		if left != end || right != end || k.Key == ui.KeyLeft || k.Key == ui.KeyRight {
			selected.Set(-1)
			return false
		}
		switch k.Key {
		case ui.KeyDown:
			selected.Set((idx + 1) % len(items))
		case ui.KeyUp:
			selected.Set((idx + len(items) - 1) % len(items))
		case ui.KeyEnter, ui.KeyTab:
			pick(idx)
		case ui.KeyEscape:
			selected.Set(-1)
		default:
			return false
		}
		if k.Key == ui.KeyDown || k.Key == ui.KeyUp {
			y := float32(selected.Peek() * 30)
			scroll.ScrollTo(0, max(0, y-60))
		}
		return true
	}
}
