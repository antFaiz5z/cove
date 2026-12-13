package components

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Card creates a rounded surface container separated by a crisp 1px hairline
// border (border-first, zero resting shadow per Arc UI). Callers may chain
// layout modifiers before .Children(...).
func Card(pal Palette) ui.Element {
	return ui.Column().Style(
		s.Width(s.Fill),
		s.Radius(RadiusPanel),
		s.Background(pal.Surface),
		s.BorderWidth(1),
		s.BorderColor(pal.Border),
	)
}

// Inset creates a muted nested container used for parameter tables, tool
// details, and resolved summaries with a concentric inner radius.
func Inset(pal Palette) ui.Element {
	return ui.Column().Style(
		s.Width(s.Fill),
		s.Radius(10),
		s.Background(pal.SurfaceMuted),
		s.BorderWidth(1),
		s.BorderColor(pal.BorderSubtle),
	)
}

// ComposerSurface creates the floating rounded composer container pinned at
// the bottom of a chat workspace, subtly elevating its border when focused.
func ComposerSurface(pal Palette) ui.Element {
	return ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(12, 14, 10, 14),
		s.Gap(10),
		s.Radius(RadiusSurface),
		s.Background(pal.Surface),
		s.BorderWidth(1),
		s.BorderColor(pal.Border),
		s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: pal.ShadowSoft}),
		s.FocusWithin(
			s.BorderColor(pal.BorderStrong),
			s.Shadow(s.BoxShadow{Y: 8, Blur: 26, Color: pal.ShadowSoft}),
		),
		HoverTransition,
	)
}

// TooltipStyle clips overflowing tooltip content inside MyGo's inverse tooltip
// container. MyGo clamps tall tooltips to the available viewport room without
// setting Overflow(Clip), which would otherwise let text bleed past the box.
func TooltipStyle() s.Attr {
	return s.Of(s.Overflow(s.Clip))
}

// TooltipSurface supplies the chrome that MyGo leaves to custom tooltip builders.
func TooltipSurface(pal Palette) s.Attr {
	return s.Of(
		s.Radius(8),
		s.Background(pal.SurfaceMuted),
		s.BorderWidth(1),
		s.BorderColor(pal.Border),
		s.Overflow(s.Clip),
	)
}

// Divider renders a subtle 1px horizontal hairline separator.
func Divider(pal Palette) ui.Element {
	return ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(pal.BorderSubtle))
}

// EmptyState renders a calm monochrome centered empty state with an elevated
// icon tile, medium heading, optional secondary copy, and an optional CTA slot.
func EmptyState(pal Palette, key string, icon *ui.SVG, title, subtitle string, actions func()) ui.Element {
	col := ui.Column().Style(
		s.Width(s.Fill),
		s.Grow(1),
		s.MinHeight(0),
		s.Justify(s.Center),
		s.Align(s.Center),
		s.Padding(32, 24, 64, 24),
		s.Gap(12),
	)
	if key != "" {
		col.Key(key)
	}
	col.Children(func() {
		if icon != nil {
			ui.Box().Style(
				s.Width(52),
				s.Height(52),
				s.Radius(14),
				s.Background(pal.Surface),
				s.BorderWidth(1),
				s.BorderColor(pal.Border),
				s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: pal.ShadowSoft}),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.NoShrink(true),
			).Children(func() {
				ui.Icon(icon).Style(s.FontSize(22), s.TextColor(pal.TextSecondary))
			})
		}
		ui.Column().Style(s.Align(s.Center), s.Gap(6), s.MaxWidth(380)).Children(func() {
			ui.Text(title).Style(
				s.FontSize(16),
				s.FontWeight(WeightMedium),
				s.LetterSpacing(TrackingHeading),
				s.TextColor(pal.Text),
				s.TextAlign(s.Center),
			)
			if subtitle != "" {
				ui.Text(subtitle).Style(
					s.FontSize(13),
					s.TextColor(pal.TextSecondary),
					s.TextAlign(s.Center),
				)
			}
		})
		if actions != nil {
			ui.Row().Style(s.Padding(6, 0, 0, 0), s.Gap(8), s.Align(s.Center)).Children(actions)
		}
	})
	return col
}

// CompactEmptyState renders a lightweight centered empty placeholder for side
// panels, sub-panes, and card bodies without full-page vertical chrome.
func CompactEmptyState(pal Palette, icon *ui.SVG, title, subtitle string) ui.Element {
	return ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(28, 16),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(8),
	).Children(func() {
		if icon != nil {
			ui.Box().Style(
				s.Width(36),
				s.Height(36),
				s.Radius(10),
				s.Background(pal.SurfaceMuted),
				s.BorderWidth(1),
				s.BorderColor(pal.BorderSubtle),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.NoShrink(true),
			).Children(func() {
				ui.Icon(icon).Style(s.FontSize(16), s.TextColor(pal.TextMuted))
			})
		}
		ui.Text(title).Style(
			s.FontSize(13),
			s.FontWeight(WeightMedium),
			s.TextColor(pal.TextSecondary),
			s.TextAlign(s.Center),
		)
		if subtitle != "" {
			ui.Text(subtitle).Style(
				s.FontSize(12),
				s.TextColor(pal.TextMuted),
				s.TextAlign(s.Center),
				s.MaxWidth(280),
			)
		}
	})
}
