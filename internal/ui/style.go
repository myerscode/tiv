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
//
// The light value of each pair is the CSS custom property; the dark value
// lifts it for a dark background, where the browser instead swaps to its
// -soft fills.
var (
	brandPair = pair{"#0f766e", "#0d9488"}

	managedPair = pair{"#7b42bc", "#a067da"}
	dataPair    = pair{"#0369a1", "#38bdf8"}
	mutedPair   = pair{"#64748b", "#94a3b8"}
	// Subtle text (module lines, attribute names, key hints) still has to be
	// read: both values pass WCAG AA (4.5:1) on a white and a near-black
	// background.
	subtlePair = pair{"#64748b", "#7c8aa0"}
	arrowPair  = pair{"#64748b", "#768390"}

	createPair  = pair{"#15803d", "#4ade80"}
	updatePair  = pair{"#b45309", "#fbbf24"}
	deletePair  = pair{"#dc2626", "#f87171"}
	replacePair = pair{"#9333ea", "#c084fc"}
	driftPair   = pair{"#db2777", "#f472b6"}
)

type pair struct{ light, dark string }

func (p pair) pick(choose lipgloss.LightDarkFunc) color.Color {
	return choose(lipgloss.Color(p.light), lipgloss.Color(p.dark))
}

// Assigned by ApplyTheme.
var (
	ColorBrand   color.Color
	ColorAccent  color.Color
	ColorManaged color.Color
	ColorData    color.Color
	ColorMuted   color.Color
	ColorSubtle  color.Color
	ColorArrow   color.Color

	ColorCreate  color.Color
	ColorUpdate  color.Color
	ColorDelete  color.Color
	ColorReplace color.Color
	ColorRead    color.Color
	ColorDrift   color.Color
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

	// Diff rows: a value being removed, one being added, and one Terraform
	// cannot know until apply.
	Removed lipgloss.Style
	Added   lipgloss.Style
	Unknown lipgloss.Style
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

	ColorBrand = brandPair.pick(choose)
	ColorAccent = ColorBrand
	ColorManaged = managedPair.pick(choose)
	ColorData = dataPair.pick(choose)
	ColorMuted = mutedPair.pick(choose)
	ColorSubtle = subtlePair.pick(choose)
	ColorArrow = arrowPair.pick(choose)

	ColorCreate = createPair.pick(choose)
	ColorUpdate = updatePair.pick(choose)
	ColorDelete = deletePair.pick(choose)
	ColorReplace = replacePair.pick(choose)
	ColorDrift = driftPair.pick(choose)
	// A read is a data source refresh, so --read and the data colour are the
	// same value in app.css and stay tied here.
	ColorRead = ColorData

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

		Removed: lipgloss.NewStyle().Foreground(ColorDelete),
		Added:   lipgloss.NewStyle().Foreground(ColorCreate),
		Unknown: lipgloss.NewStyle().Foreground(ColorReplace).Italic(true),
	}
}

// ModeColor returns the colour for a Terraform resource mode.
func ModeColor(mode string) color.Color {
	if mode == "data" {
		return ColorData
	}
	return ColorManaged
}

// ActionColor returns the colour for a Terraform plan action.
func ActionColor(action string) color.Color {
	switch action {
	case "create":
		return ColorCreate
	case "update":
		return ColorUpdate
	case "delete":
		return ColorDelete
	case "replace":
		return ColorReplace
	case "read":
		return ColorRead
	case "drift":
		return ColorDrift
	default:
		return ColorMuted
	}
}
