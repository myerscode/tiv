package console

import (
	"fmt"
	"image/color"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/myerscode/tiv/internal/terraform"
	"github.com/myerscode/tiv/internal/ui"
	"github.com/myerscode/tiv/internal/view"
)

// Geometry of the layered graph body.
const (
	// cardWidth is the card's total rendered width. lipgloss counts the border
	// and padding inside Width, so the text budget is four cells less: one
	// border and one pad on each side. Emitting a wider line would wrap it,
	// and newFrame measures a card as one screen row per line it is given.
	cardWidth   = 34
	cardText    = cardWidth - 4
	gutterWidth = 5 // gap between columns, room for connectors
	colStride   = cardWidth + gutterWidth
	headerRows  = 3
	footerRows  = 3
)

// View renders the console frame: header, graph or list body, footer.
func (m model) View() tea.View {
	var content string
	switch {
	case !m.ready:
		content = "loading…"
	case m.showHelp:
		content = m.renderHelpOverlay()
	default:
		body := m.renderGraphBody()
		if m.body == listBody {
			body = m.renderListBody()
		}
		content = m.renderHeader() + "\n" + body + "\n" + m.renderFooter()
	}

	view := tea.NewView(content)
	view.AltScreen = true
	return view
}

// bodyHeight is the line budget for the graph or list area. View joins the
// three sections with newlines that act as line separators, so the budget is
// simply the screen minus the fixed header and footer.
func (m model) bodyHeight() int {
	return max(m.height-headerRows-footerRows, 3)
}

// columnsAcross is how many layout columns fit the current width.
func (m model) columnsAcross() int {
	across := max((m.width+gutterWidth)/colStride, 1)
	return min(across, m.grid().MaxCol()+1)
}

// --- frame ---------------------------------------------------------------------
//
// A frame is the geometry of one rendered body: which resources are visible,
// their rendered content, and where each sits vertically. Building it once per
// frame keeps the scroll maths, connector routing, and drawing in agreement —
// there is a single source of every height — and keeps card rendering off the
// path that the scroll and connector code walks repeatedly.

// cardFrame is one card's precomputed content and vertical extent.
type cardFrame struct {
	node   *resource
	row    int      // index within the layout column
	lines  []string // rendered interior lines, borders excluded
	top    int      // Y of the card's first line within its column
	height int      // total height including both borders
}

// center is the window-relative Y of a card's middle.
func (c cardFrame) center(scroll int) int { return c.top - scroll + c.height/2 }

// columnFrame is one column's visible cards, stacked top to bottom.
type columnFrame struct {
	cards  []cardFrame
	height int // total stacked height
}

// cardAt returns the card occupying a layout row, if it is visible.
func (c columnFrame) cardAt(row int) (cardFrame, bool) {
	for _, card := range c.cards {
		if card.row == row {
			return card, true
		}
	}
	return cardFrame{}, false
}

// frame is the per-render geometry of the graph body, indexed by column.
type frame []columnFrame

// newFrame renders every visible card once and records its extent.
func (m model) newFrame() frame {
	rels := m.relations()
	columns := make(frame, len(m.grid().Columns))
	for col, column := range m.grid().Columns {
		y := 0
		var cards []cardFrame
		for row, node := range column {
			if !m.nodeVisible(node) {
				continue
			}
			lines := m.cardLines(node, rels[node.Address])
			height := len(lines) + 2 // top and bottom border
			cards = append(cards, cardFrame{node: node, row: row, lines: lines, top: y, height: height})
			y += height
		}
		columns[col] = columnFrame{cards: cards, height: y}
	}
	return columns
}

// scrollOffset returns the window offset that keeps [top, top+height) visible
// inside a window of size window over content of size total.
func scrollOffset(top, height, total, window int) int {
	if total <= window {
		return 0
	}
	return clampTo(top-(window-height)/2, total-window)
}

// --- header --------------------------------------------------------------------

func (m model) renderHeader() string {
	line1 := ui.Style.Brand.Render("◆ tiv") + " " + m.title()
	if m.report.ProjectPath != "" {
		line1 += ui.Style.Muted.Render("  " + m.report.ProjectPath)
	}
	if m.report.TerraformVersion != "" {
		line1 += ui.Style.Subtle.Render("  ·  terraform " + m.report.TerraformVersion)
	}
	// A plan that is not the whole story says so on the first line, in the
	// colour of the risk: red for one that errored, amber for a partial one.
	if pv := m.report.Plan; pv != nil {
		switch {
		case pv.Errored:
			line1 += ui.Style.Removed.Render("  ·  errored: plan incomplete, cannot be applied")
		case !pv.Complete:
			line1 += lipgloss.NewStyle().Foreground(ui.ColorUpdate).Render("  ·  partial plan (-target or -exclude)")
		}
	}

	line2 := m.renderCounts()
	if filters := m.filterSummary(); filters != "" {
		line2 += "   " + ui.Style.Accent.Render(filters)
	}
	if m.body == graphBody {
		if total := m.grid().MaxCol() + 1; total > m.columnsAcross() {
			last := min(m.colScroll+m.columnsAcross(), total)
			line2 += ui.Style.Subtle.Render(fmt.Sprintf("   depth %d–%d of %d", m.colScroll, last-1, total-1))
		}
	}

	return clipTo(line1, m.width) + "\n" + clipTo(line2, m.width) + "\n" + clipTo(m.renderLegend(), m.width)
}

// renderCounts summarises the report: what a plan will do, or what state holds.
func (m model) renderCounts() string {
	if m.isPlan() {
		return m.renderPlanCounts()
	}

	sv := m.report.State
	counts := fmt.Sprintf("%d %s", sv.Managed, modeNoun(modeManaged, sv.Managed))
	if sv.Data > 0 {
		counts += fmt.Sprintf(" · %d %s", sv.Data, modeNoun(modeData, sv.Data))
	}
	if len(sv.Outputs) > 0 {
		counts += fmt.Sprintf(" · %d outputs", len(sv.Outputs))
	}
	return ui.Style.Muted.Render(counts)
}

// renderPlanCounts mirrors the browser's change chips, signs and all, so the
// two reports read alike. Add, change, destroy, and replace show even at zero,
// where an absent count would read as a missing fact rather than a settled one.
func (m model) renderPlanCounts() string {
	pv := m.report.Plan
	parts := []string{
		countChip(view.ActionCreate, pv.Add, "add"),
		countChip(view.ActionUpdate, pv.Change, "change"),
		countChip(view.ActionDelete, pv.Destroy, "destroy"),
		countChip(view.ActionReplace, pv.Replace, "replace"),
	}
	if pv.Read > 0 {
		parts = append(parts, countChip(view.ActionRead, pv.Read, "read"))
	}
	if pv.Drifted > 0 {
		parts = append(parts, countChip(view.ActionDrift, pv.Drifted, "drifted"))
	}
	if n := pv.AffectedCount(); n > 0 {
		parts = append(parts, ui.Style.Muted.Render(fmt.Sprintf("%d affected", n)))
	}
	if pv.Unchanged > 0 {
		// Name the key that reveals them, so the count is an invitation rather
		// than a dead end.
		unchanged := fmt.Sprintf("%d unchanged", pv.Unchanged)
		if !m.showUnchanged {
			unchanged += " (u)"
		}
		parts = append(parts, ui.Style.Muted.Render(unchanged))
	}
	if n := len(pv.Outputs); n > 0 {
		parts = append(parts, ui.Style.Muted.Render(fmt.Sprintf("%d %s changed", n, ui.Plural(n, "output"))))
	}
	if n := len(pv.Moves); n > 0 {
		parts = append(parts, ui.Style.Muted.Render(fmt.Sprintf("%d moved", n)))
	}
	return strings.Join(parts, ui.Style.Muted.Render(" · "))
}

// countChip is one action's count, signed and coloured like its chip in the
// browser.
func countChip(action string, count int, noun string) string {
	value := lipgloss.NewStyle().Foreground(ui.ActionColor(action)).Render(fmt.Sprintf("%s%d", view.ActionSign(action), count))
	return value + ui.Style.Muted.Render(" "+noun)
}

// renderLegend keys the colours and markers the body uses. It keys only the
// facets the report contains, so it never explains a colour that is not on
// screen and stays within one line as the action set grows.
func (m model) renderLegend() string {
	var out strings.Builder
	for _, facet := range m.facets {
		out.WriteString(lipgloss.NewStyle().Foreground(m.facetColor(facet)).Render("■"))
		out.WriteString(ui.Style.Muted.Render(" " + m.facetNoun(facet, 1) + "   "))
	}
	if m.hasAffected() && !m.hideAffected {
		out.WriteString(lipgloss.NewStyle().Foreground(ui.ActionColor(view.ActionNoop)).Render("■"))
		out.WriteString(ui.Style.Muted.Render(" affected   "))
	}
	if m.showUnchanged {
		out.WriteString(lipgloss.NewStyle().Foreground(ui.ActionColor(view.ActionNoop)).Render("■"))
		out.WriteString(ui.Style.Muted.Render(" unchanged   "))
	}
	out.WriteString(ui.Style.Arrow.Render(upstream.glyph()) + ui.Style.Muted.Render(" depends on   "))
	out.WriteString(ui.Style.Arrow.Render(downstream.glyph()) + ui.Style.Muted.Render(" used by"))
	return out.String()
}

// filterSummary names the active filters for the header.
func (m model) filterSummary() string {
	var parts []string
	if m.facetFilter != "" {
		parts = append(parts, m.facetNoun(m.facetFilter, 2)+" only")
	}
	if m.providerFilter != "" {
		parts = append(parts, "provider:"+m.providerFilter)
	}
	if m.showUnchanged {
		parts = append(parts, "unchanged shown")
	}
	if m.hideAffected {
		parts = append(parts, "affected hidden")
	}
	return strings.Join(parts, " · ")
}

// --- footer --------------------------------------------------------------------

func (m model) renderFooter() string {
	rule := ui.Style.Subtle.Render(strings.Repeat("─", max(m.width, 1)))

	context := ui.Style.Muted.Render("nothing selected")
	if node := m.selected(); node != nil {
		context = ui.Style.Strong.Render(node.Address)
		switch {
		case node.Members != nil:
			context += "  " + m.moduleSummary(node, m.width/2)
		default:
			context += "  " + lipgloss.NewStyle().Foreground(m.facetColor(node.facet())).Render(m.nodeLabel(node))
			if node.Reason != "" {
				context += ui.Style.Muted.Render(" · " + node.Reason)
			}
			if node.Provider != "" {
				context += ui.Style.Subtle.Render("  " + terraform.ShortProvider(node.Provider))
			}
			if m.isPlan() {
				context += ui.Style.Muted.Render("   " + m.changeSummary(node))
			}
			if node.MovedFrom != "" {
				context += ui.Style.Muted.Render("   moved from ") + ui.Style.Subtle.Render(node.MovedFrom)
			}
			if node.ImportID != "" {
				context += ui.Style.Muted.Render("   import ") + ui.Style.Subtle.Render(node.ImportID)
			}
			if node.Drifted {
				context += lipgloss.NewStyle().Foreground(ui.ColorDrift).Render("   also changed outside Terraform")
			}
		}
		if len(node.DependsOn) > 0 {
			context += ui.Style.Muted.Render("   depends on ") + ui.Style.Subtle.Render(joinShort(node.DependsOn, 3))
		}
		if len(node.UsedBy) > 0 {
			context += ui.Style.Muted.Render("   used by ") + ui.Style.Subtle.Render(joinShort(node.UsedBy, 3))
		}
	}

	var hints string
	switch {
	case m.searching:
		hints = m.search.View()
	case m.searchMsg != "":
		hints = ui.Style.Accent.Render(m.searchMsg) + ui.Style.Subtle.Render("  ·  / new search  ·  esc clear")
	default:
		hints = m.help.ShortHelpView(m.shortHelp())
	}

	return rule + "\n" + clipTo(context, m.width) + "\n" + clipTo(hints, m.width)
}

// changeSummary counts what a planned change touches, so walking the graph
// says how much moves without expanding every card.
func (m model) changeSummary(node *resource) string {
	if len(node.Rows) == 0 && node.HiddenUnchanged == 0 {
		return "no attribute detail"
	}
	summary := fmt.Sprintf("%d %s", len(node.Rows), ui.Plural(len(node.Rows), "attribute"))
	if node.HiddenUnchanged > 0 {
		summary += fmt.Sprintf(" · %d unchanged hidden", node.HiddenUnchanged)
	}
	return summary
}

// --- help overlay --------------------------------------------------------------

func (m model) renderHelpOverlay() string {
	// The filter line is built from the facets actually present, so it can
	// never advertise a cycle step the report does not have.
	nouns := make([]string, 0, len(m.facets)+1)
	nouns = append(nouns, "all")
	for _, facet := range m.facets {
		nouns = append(nouns, m.facetNoun(facet, 2))
	}

	block := strings.Join([]string{
		ui.Style.Brand.Render("◆ tiv") + " " + m.title() + " — keys",
		"",
		m.help.FullHelpView(m.keys.FullHelp()),
		"",
		ui.Style.Muted.Render("/ searches addresses, then n and N walk the matches"),
		ui.Style.Muted.Render("m cycles " + strings.Join(nouns, " → ") + " · p cycles providers · filters combine"),
		ui.Style.Muted.Render(ui.Style.Arrow.Render(upstream.glyph()) + " and " + ui.Style.Arrow.Render(downstream.glyph()) +
			" mark the selected resource's dependencies and dependents"),
		"",
		ui.Style.Subtle.Render("esc or ? to close"),
	}, "\n")
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, block)
}

// --- shared helpers ------------------------------------------------------------

// shortHelp is the footer key list, offering the unchanged and affected
// toggles only on a plan that has something for them to act on.
func (m model) shortHelp() []key.Binding {
	hints := m.keys.ShortHelp()
	if m.hasUnchanged() {
		hints = slices.Insert(hints, len(hints)-2, m.keys.ShowUnchanged)
	}
	if m.hasAffected() {
		hints = slices.Insert(hints, len(hints)-2, m.keys.ToggleAffected)
	}
	return hints
}

// hasAffected reports whether the plan has affected resources to toggle.
func (m model) hasAffected() bool {
	return m.isPlan() && m.report.Plan.AffectedCount() > 0
}

// title names the console for the header and the help overlay.
func (m model) title() string {
	if m.isPlan() {
		return "plan console"
	}
	return "state console"
}

// facetColor is the colour keyed to a facet value: an action for a plan, a
// resource mode for state.
func (m model) facetColor(facet string) color.Color {
	if m.isPlan() {
		return ui.ActionColor(facet)
	}
	return ui.ModeColor(facet)
}

// facetNoun names a facet value for display, pluralised for count. Action names
// already read as labels, so a plan uses them as they are.
func (m model) facetNoun(facet string, count int) string {
	if m.isPlan() {
		return facet
	}
	return modeNoun(facet, count)
}

// nodeLabel says what one node is: what the plan will do to it, or what kind of
// resource it is in state.
func (m model) nodeLabel(node *resource) string {
	if m.isPlan() {
		return node.ActionLabel
	}
	return modeNoun(node.Mode, 1)
}

// modeNoun names a resource mode for display, pluralised for count.
//
// Terraform's own CLI never prints the raw mode values: `terraform plan`,
// `show`, and `state list` contain the word "managed" nowhere, and tell the
// two kinds apart by the `data.` address prefix instead. So a managed
// resource is simply a "resource" here, and the other kind is a "data
// source". The raw values stay in the data model, where they have to match
// Terraform's schema.
func modeNoun(mode string, count int) string {
	one, many := "resource", "resources"
	if mode == modeData {
		one, many = "data source", "data sources"
	}
	if count == 1 {
		return one
	}
	return many
}

func (m model) centeredMessage(message string, bodyH int) string {
	return lipgloss.Place(m.width, bodyH, lipgloss.Center, lipgloss.Center, ui.Style.Muted.Render(message))
}

// joinShort renders up to limit addresses, appending "+n more".
func joinShort(addrs []string, limit int) string {
	if len(addrs) <= limit {
		return strings.Join(addrs, ", ")
	}
	shown := make([]string, limit, limit+1)
	copy(shown, addrs[:limit])
	shown = append(shown, fmt.Sprintf("+%d more", len(addrs)-limit))
	return strings.Join(shown, ", ")
}

// clipTo hard-clips an already styled line to the terminal width.
func clipTo(line string, width int) string {
	return ansi.Truncate(line, width, "")
}

// truncateTo shortens text to width display cells, appending an ellipsis when
// it does not fit. Measuring in cells rather than runes matters: wide
// characters would otherwise pass a rune-count check and then wrap inside a
// fixed-width card, pushing every card below it out of alignment.
func truncateTo(text string, width int) string {
	if width < 1 {
		return ""
	}
	return ansi.Truncate(text, width, "…")
}

// truncateMiddle shortens text to width display cells by cutting from the
// middle, so the start and the distinguishing tail of a long resource name both
// survive.
func truncateMiddle(text string, width int) string {
	if width < 1 {
		return ""
	}
	if ansi.StringWidth(text) <= width {
		return text
	}
	if width < 3 {
		return ansi.Truncate(text, width, "…")
	}
	tail := (width - 1) / 2
	head := width - 1 - tail
	return ansi.Truncate(text, head, "") + "…" + ansi.TruncateLeft(text, ansi.StringWidth(text)-tail, "")
}
