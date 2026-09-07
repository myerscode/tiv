package ui

import (
	"image/color"
	"os"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/term"
)

// The palette mirrors the web report's CSS custom properties in
// internal/server/web/static/app.css, so the browser and terminal match.
// Terraform's brand purple marks managed resources and the report's read blue
// marks data sources; tiv's teal is kept for chrome so the accent never
// competes with resource meaning.
//
// lipgloss v2 dropped AdaptiveColor, so light/dark pairs are resolved once
// against the real terminal background in Configure rather than per render.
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

// Colours resolved for the current terminal. Assigned by applyTheme.
var (
	ColorManaged  color.Color
	ColorData     color.Color
	ColorSelected color.Color
	ColorMuted    color.Color
	ColorSubtle   color.Color
	ColorArrow    color.Color
)

// labelWidth aligns Label values into one column across every section.
const labelWidth = 13

// Each style carries one visual purpose, including its own indentation and
// width, so callers render directly: ui.Header.Render("State").
var (
	Brand  lipgloss.Style
	URL    lipgloss.Style
	Accent lipgloss.Style

	Header lipgloss.Style
	Label  lipgloss.Style
	Note   lipgloss.Style

	Strong    lipgloss.Style
	Muted     lipgloss.Style
	Subtle    lipgloss.Style
	Sensitive lipgloss.Style
	Arrow     lipgloss.Style
	Badge     lipgloss.Style
)

func init() {
	ApplyTheme(true)
}

// ApplyTheme resolves the adaptive colours and rebuilds every style. Bubble
// Tea programs call it from Update on tea.BackgroundColorMsg; plain text
// output uses DetectTheme instead.
func ApplyTheme(isDark bool) {
	choose := lipgloss.LightDark(isDark)

	ColorManaged = managedPair.pick(choose)
	ColorData = dataPair.pick(choose)
	ColorSelected = selectedPair.pick(choose)
	ColorMuted = mutedPair.pick(choose)
	ColorSubtle = subtlePair.pick(choose)
	ColorArrow = arrowPair.pick(choose)

	Brand = lipgloss.NewStyle().Foreground(ColorBrand).Bold(true)
	URL = lipgloss.NewStyle().Foreground(ColorBrand).Bold(true).Underline(true)
	Accent = lipgloss.NewStyle().Foreground(ColorAccent).Bold(true)

	Header = lipgloss.NewStyle().Bold(true)
	Label = lipgloss.NewStyle().Foreground(ColorMuted).PaddingLeft(2).Width(labelWidth)
	Note = lipgloss.NewStyle().Foreground(ColorMuted).PaddingLeft(2)

	Strong = lipgloss.NewStyle().Bold(true)
	Muted = lipgloss.NewStyle().Foreground(ColorMuted)
	Subtle = lipgloss.NewStyle().Foreground(ColorSubtle)
	Sensitive = lipgloss.NewStyle().Foreground(ColorMuted).Italic(true)
	Arrow = lipgloss.NewStyle().Foreground(ColorArrow)
	Badge = lipgloss.NewStyle().Foreground(ColorData)
}

// DetectTheme resolves the palette by querying the terminal directly. It must
// not be called before starting a Bubble Tea program: the query reads its
// reply from stdin and would swallow the program's first keystrokes.
func DetectTheme() {
	if !term.IsTerminal(os.Stdout.Fd()) {
		return
	}
	ApplyTheme(lipgloss.HasDarkBackground(os.Stdin, os.Stdout))
}

// ModeColor returns the colour for a Terraform resource mode.
func ModeColor(mode string) color.Color {
	if mode == "data" {
		return ColorData
	}
	return ColorManaged
}
