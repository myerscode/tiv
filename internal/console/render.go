package console

import (
	"fmt"
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/myerscode/tiv/internal/terraform"
	"github.com/myerscode/tiv/internal/ui"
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
	return min(across, m.layout.MaxCol()+1)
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
	columns := make(frame, len(m.layout.Columns))
	for col, column := range m.layout.Columns {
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
	sv := m.report.State

	line1 := ui.Style.Brand.Render("⬢ tiv") + " state console"
	if m.report.ProjectPath != "" {
		line1 += ui.Style.Muted.Render("  " + m.report.ProjectPath)
	}
	if m.report.TerraformVersion != "" {
		line1 += ui.Style.Subtle.Render("  ·  terraform " + m.report.TerraformVersion)
	}

	counts := fmt.Sprintf("%d %s", sv.Managed, modeNoun(modeManaged, sv.Managed))
	if sv.Data > 0 {
		counts += fmt.Sprintf(" · %d %s", sv.Data, modeNoun(modeData, sv.Data))
	}
	if len(sv.Outputs) > 0 {
		counts += fmt.Sprintf(" · %d outputs", len(sv.Outputs))
	}
	line2 := ui.Style.Muted.Render(counts)
	if filters := m.filterSummary(); filters != "" {
		line2 += "   " + ui.Style.Accent.Render(filters)
	}
	if m.body == graphBody {
		if total := m.layout.MaxCol() + 1; total > m.columnsAcross() {
			last := min(m.colScroll+m.columnsAcross(), total)
			line2 += ui.Style.Subtle.Render(fmt.Sprintf("   depth %d–%d of %d", m.colScroll, last-1, total-1))
		}
	}

	return clipTo(line1, m.width) + "\n" + clipTo(line2, m.width) + "\n" + clipTo(m.renderLegend(), m.width)
}

// renderLegend keys the colours and markers the body uses.
func (m model) renderLegend() string {
	swatch := func(c color.Color, label string) string {
		return lipgloss.NewStyle().Foreground(c).Render("■") + ui.Style.Muted.Render(" "+label+"   ")
	}
	return swatch(ui.ColorManaged, modeNoun(modeManaged, 1)) +
		swatch(ui.ColorData, modeNoun(modeData, 1)) +
		ui.Style.Arrow.Render(upstream.glyph()) + ui.Style.Muted.Render(" depends on   ") +
		ui.Style.Arrow.Render(downstream.glyph()) + ui.Style.Muted.Render(" used by")
}

// filterSummary names the active filters for the header.
func (m model) filterSummary() string {
	var parts []string
	if m.modeFilter != "" {
		parts = append(parts, modeNoun(m.modeFilter, 2)+" only")
	}
	if m.providerFilter != "" {
		parts = append(parts, "provider:"+m.providerFilter)
	}
	return strings.Join(parts, " · ")
}

// --- footer --------------------------------------------------------------------

func (m model) renderFooter() string {
	rule := ui.Style.Subtle.Render(strings.Repeat("─", max(m.width, 1)))

	context := ui.Style.Muted.Render("nothing selected")
	if node := m.selected(); node != nil {
		context = ui.Style.Strong.Render(node.Address)
		context += "  " + lipgloss.NewStyle().Foreground(ui.ModeColor(node.Mode)).Render(modeNoun(node.Mode, 1))
		if node.Provider != "" {
			context += ui.Style.Subtle.Render("  " + terraform.ShortProvider(node.Provider))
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
		hints = m.help.ShortHelpView(m.keys.ShortHelp())
	}

	return rule + "\n" + clipTo(context, m.width) + "\n" + clipTo(hints, m.width)
}

// --- help overlay --------------------------------------------------------------

func (m model) renderHelpOverlay() string {
	block := strings.Join([]string{
		ui.Style.Brand.Render("⬢ tiv") + " state console — keys",
		"",
		m.help.FullHelpView(m.keys.FullHelp()),
		"",
		ui.Style.Muted.Render("/ searches addresses, then n and N walk the matches"),
		ui.Style.Muted.Render("m cycles all → resources → data sources · p cycles providers · filters combine"),
		ui.Style.Muted.Render(ui.Style.Arrow.Render(upstream.glyph()) + " and " + ui.Style.Arrow.Render(downstream.glyph()) +
			" mark the selected resource's dependencies and dependents"),
		"",
		ui.Style.Subtle.Render("esc or ? to close"),
	}, "\n")
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, block)
}

// --- shared helpers ------------------------------------------------------------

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
