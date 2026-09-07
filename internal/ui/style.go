package ui

import "github.com/charmbracelet/lipgloss"

// The palette mirrors the web report's CSS custom properties in
// internal/server/web/static/app.css, so the browser and terminal match.
// Terraform's brand purple marks managed resources and the report's read blue
// marks data sources; tiv's teal is kept for chrome so the accent never
// competes with resource meaning.
var (
	ColorBrand  = lipgloss.Color("#0d9488")
	ColorAccent = lipgloss.Color("#0d9488")

	ColorManaged = lipgloss.AdaptiveColor{Light: "#7b42bc", Dark: "#a067da"}
	ColorData    = lipgloss.AdaptiveColor{Light: "#0284c7", Dark: "#38bdf8"}

	ColorSelected = lipgloss.AdaptiveColor{Light: "#ccfbf1", Dark: "#134e4a"}
	ColorMuted    = lipgloss.AdaptiveColor{Light: "#64748b", Dark: "#94a3b8"}
	ColorSubtle   = lipgloss.AdaptiveColor{Light: "#94a3b8", Dark: "#475569"}
	ColorArrow    = lipgloss.AdaptiveColor{Light: "#64748b", Dark: "#768390"}
)

// labelWidth aligns Label values into one column across every section.
const labelWidth = 13

// Each style carries one visual purpose, including its own indentation and
// width, so callers render directly: ui.Header.Render("State").
var (
	Brand  = lipgloss.NewStyle().Foreground(ColorBrand).Bold(true)
	URL    = lipgloss.NewStyle().Foreground(ColorBrand).Bold(true).Underline(true)
	Accent = lipgloss.NewStyle().Foreground(ColorAccent).Bold(true)

	Header = lipgloss.NewStyle().Bold(true)
	Label  = lipgloss.NewStyle().Foreground(ColorMuted).PaddingLeft(2).Width(labelWidth)
	Note   = lipgloss.NewStyle().Foreground(ColorMuted).PaddingLeft(2)

	Strong    = lipgloss.NewStyle().Bold(true)
	Muted     = lipgloss.NewStyle().Foreground(ColorMuted)
	Subtle    = lipgloss.NewStyle().Foreground(ColorSubtle)
	Sensitive = lipgloss.NewStyle().Foreground(ColorMuted).Italic(true)
	Arrow     = lipgloss.NewStyle().Foreground(ColorArrow)
	Badge     = lipgloss.NewStyle().Foreground(ColorData)
)

// ModeColor returns the colour for a Terraform resource mode.
func ModeColor(mode string) lipgloss.TerminalColor {
	if mode == "data" {
		return ColorData
	}
	return ColorManaged
}
