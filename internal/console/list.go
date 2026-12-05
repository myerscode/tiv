package console

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/myerscode/tiv/internal/terraform"
	"github.com/myerscode/tiv/internal/ui"
)

// listRow is one precomputed list entry and its vertical extent, the list
// counterpart to cardFrame.
type listRow struct {
	lines []string
	top   int
}

// renderListBody draws the flat resource list, windowed to the visible band.
func (m model) renderListBody() string {
	bodyH := m.bodyHeight()
	items := m.listItems()
	if len(items) == 0 {
		return m.centeredMessage(m.emptyMessage(), bodyH)
	}
	sel := clampTo(m.listSel, len(items)-1)

	// Render every row once, then window: heights come from the rendered
	// content, so the scroll maths cannot disagree with what is drawn.
	rels := m.relations()
	rows := make([]listRow, len(items))
	total := 0
	for i, node := range items {
		lines := m.renderListRow(node, rels[node.Address], i == sel)
		rows[i] = listRow{lines: lines, top: total}
		total += len(lines)
	}
	scroll := scrollOffset(rows[sel].top, len(rows[sel].lines), total, bodyH)

	lines := make([]string, bodyH)
	for _, row := range rows {
		if row.top+len(row.lines) <= scroll {
			continue
		}
		if row.top >= scroll+bodyH {
			break
		}
		for j, line := range row.lines {
			if at := row.top + j - scroll; at >= 0 && at < bodyH {
				lines[at] = line
			}
		}
	}
	return strings.Join(lines, "\n")
}

// renderListRow renders one resource as a row plus, when expanded, its
// attribute table indented beneath.
func (m model) renderListRow(node *resource, rel relation, selected bool) []string {
	const indent = "      "

	marker := "  "
	label := lipgloss.NewStyle()
	if selected {
		marker = ui.Style.Accent.Render("▌ ")
		label = ui.Style.Strong
	}

	row := marker + lipgloss.NewStyle().Foreground(m.facetColor(node.facet())).Render(m.nodeMark(node)) +
		" " + label.Render(node.Address)
	if glyph := rel.glyph(); glyph != "" {
		row += " " + ui.Style.Arrow.Render(glyph)
	}
	row += nodeBadges(node)
	// A card says affected with its dashed border; a list row has none.
	if node.Affected {
		row += " " + ui.Style.Muted.Render("affected")
	}
	if node.Provider != "" {
		row += ui.Style.Subtle.Render("  " + terraform.ShortProvider(node.Provider))
	}
	lines := []string{clipTo(row, m.width)}

	if !m.expanded[node.Address] {
		return lines
	}
	// Every line must occupy exactly one screen row: renderListBody measures a
	// row by the number of lines it is given, so one that wrapped would shift
	// everything below it out of step with the scroll maths.
	for _, line := range m.detailLines(node, indent, max(m.width-ansi.StringWidth(indent), 8)) {
		lines = append(lines, clipTo(line, m.width))
	}
	return lines
}
