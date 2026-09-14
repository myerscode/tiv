package ui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// The palette mirrors the web report's CSS custom properties in
// internal/server/web/static/app.css, so the browser and terminal match.
// Terraform's brand purple marks managed resources and the report's read blue
// marks data sources; tiv's teal is kept for chrome so the accent never
// competes with resource meaning.
var (
	ColorBrand  = lipgloss.Color("#0d9488")
	ColorAccent = lipgloss.Color("#0d9488")

	managedPair  = pair{"#7b42bc", "#a067da"}
	dataPair     = pair{"#0284c7", "#38bdf8"}
	selectedPair = pair{"#ccfbf1", "#134e4a"}
	mutedPair    = pair{"#64748b", "#94a3b8"}
	subtlePair   = pair{"#94a3b8", "#475569"}
	arrowPair    = pair{"#64748b", "#768390"}
)

type pair struct{ light, dark string }

func (p pair) pick(choose lipgloss.LightDarkFunc) color.Color {
	return choose(lipgloss.Color(p.light), lipgloss.Color(p.dark))
}

// Assigned by ApplyTheme.
var (
	ColorManaged  color.Color
	ColorData     color.Color
	ColorSelected color.Color
	ColorMuted    color.Color
	ColorSubtle   color.Color
	ColorArrow    color.Color
)

// A title column of labelWidth plus the body's bodyIndent puts every value in
// the same column, and indents body lines that have no title at all.
const (
	labelWidth = 12
	bodyIndent = 2
)

// Styles collects every terminal style under one name so the package can
// expose print helpers like Header and Line without colliding with the styles
// those helpers apply. Each style carries one visual purpose, including its
// own spacing and width, so callers never add indentation themselves.
type Styles struct {
	Brand  lipgloss.Style
	URL    lipgloss.Style
	Accent lipgloss.Style

	Header lipgloss.Style
	Label  lipgloss.Style
	Line   lipgloss.Style

	Strong    lipgloss.Style
	Muted     lipgloss.Style
	Subtle    lipgloss.Style
	Sensitive lipgloss.Style
	Arrow     lipgloss.Style
	Badge     lipgloss.Style
}

// Style is the active palette, rebuilt by ApplyTheme.
var Style Styles

// Dark is the common case. Never query the terminal for its real background:
// unanswered queries stall for seconds and steal stdin from Bubble Tea.
func init() {
	ApplyTheme(true)
}

// ApplyTheme rebuilds every style for the given background. Bubble Tea calls
// it from Update on tea.BackgroundColorMsg.
func ApplyTheme(isDark bool) {
	choose := lipgloss.LightDark(isDark)

	ColorManaged = managedPair.pick(choose)
	ColorData = dataPair.pick(choose)
	ColorSelected = selectedPair.pick(choose)
	ColorMuted = mutedPair.pick(choose)
	ColorSubtle = subtlePair.pick(choose)
	ColorArrow = arrowPair.pick(choose)

	Style = Styles{
		Brand:  lipgloss.NewStyle().Foreground(ColorBrand).Bold(true),
		URL:    lipgloss.NewStyle().Foreground(ColorBrand).Bold(true).Underline(true),
		Accent: lipgloss.NewStyle().Foreground(ColorAccent).Bold(true),

		Header: lipgloss.NewStyle().Bold(true),
		Label:  lipgloss.NewStyle().Foreground(ColorMuted).PaddingLeft(bodyIndent).Width(labelWidth),
		Line:   lipgloss.NewStyle().PaddingLeft(bodyIndent),

		Strong:    lipgloss.NewStyle().Bold(true),
		Muted:     lipgloss.NewStyle().Foreground(ColorMuted),
		Subtle:    lipgloss.NewStyle().Foreground(ColorSubtle),
		Sensitive: lipgloss.NewStyle().Foreground(ColorMuted).Italic(true),
		Arrow:     lipgloss.NewStyle().Foreground(ColorArrow),
		Badge:     lipgloss.NewStyle().Foreground(ColorData),
	}
}

// ModeColor returns the colour for a Terraform resource mode.
func ModeColor(mode string) color.Color {
	if mode == "data" {
		return ColorData
	}
	return ColorManaged
}
