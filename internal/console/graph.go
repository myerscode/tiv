package console

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/myerscode/tiv/internal/ui"
)

// renderGraphBody lays the dependency graph out as columns of cards, windowed
// to the visible band, with connector arrows drawn beside the selection.
func (m model) renderGraphBody() string {
	bodyH := m.bodyHeight()
	if !m.anyVisible() {
		return m.centeredMessage(m.emptyMessage(), bodyH)
	}

	f := m.newFrame()
	scroll := f.scrollFor(m.col, m.row, bodyH)

	first := m.colScroll
	last := min(first+m.columnsAcross(), m.layout.MaxCol()+1)

	selected := m.layout.At(m.col, m.row)
	buffers := make([][]string, 0, last-first)
	for col := first; col < last; col++ {
		buffers = append(buffers, m.renderColumn(f[col], selected, scroll, bodyH))
	}

	left, right := m.connectors(f, selected, first, last, scroll, bodyH)
	selAt := m.col - first

	gap := strings.Repeat(" ", gutterWidth)
	lines := make([]string, bodyH)
	for y := range bodyH {
		var row strings.Builder
		for i, buffer := range buffers {
			row.WriteString(buffer[y])
			if i == len(buffers)-1 {
				break
			}
			switch {
			case left != nil && i == selAt-1:
				row.WriteString(left[y])
			case right != nil && i == selAt:
				row.WriteString(right[y])
			default:
				row.WriteString(gap)
			}
		}
		lines[y] = clipTo(row.String(), m.width)
	}
	return strings.Join(lines, "\n")
}

// scrollFor is the vertical offset that keeps the selected card in view. The
// same offset applies to every column, so cards that sit in the same layer
// stay aligned across the screen.
func (f frame) scrollFor(col, row, bodyH int) int {
	if col < 0 || col >= len(f) {
		return 0
	}
	column := f[col]
	card, ok := column.cardAt(row)
	if !ok {
		return 0
	}
	return scrollOffset(card.top, card.height, column.height, bodyH)
}

// renderColumn produces exactly bodyH lines for one column, drawing only the
// cards that intersect the window.
func (m model) renderColumn(column columnFrame, selected *resource, scroll, bodyH int) []string {
	blank := strings.Repeat(" ", cardOuter)
	lines := make([]string, bodyH)
	for i := range lines {
		lines[i] = blank
	}

	for _, card := range column.cards {
		if card.top+card.height <= scroll {
			continue // entirely above the window
		}
		if card.top >= scroll+bodyH {
			break // entirely below it
		}
		box := m.renderCard(card, card.node == selected)
		for j, line := range strings.Split(box, "\n") {
			if at := card.top + j - scroll; at >= 0 && at < bodyH {
				lines[at] = line
			}
		}
	}
	return lines
}

// cardLines builds a card's interior: module context, the resource label with
// its relationship marker, and the attribute table when expanded.
func (m model) cardLines(node *resource, rel relation) []string {
	textW := cardWidth - 2 // one space of padding each side

	// Every card leads with its module, "root" included, so the reader always
	// knows where a resource sits and collapsed cards share a height.
	lines := []string{ui.Style.Subtle.Render(truncateTo(node.Module, textW))}

	labelW := textW
	marker := ""
	if glyph := rel.glyph(); glyph != "" {
		marker = ui.Style.Arrow.Render(glyph) + " "
		labelW -= ansi.StringWidth(glyph) + 1
	}
	badge := ""
	if node.Mode == modeData {
		badge = " " + ui.Style.Badge.Render(modeData)
		labelW -= ansi.StringWidth(modeData) + 1
	}
	lines = append(lines, marker+ui.Style.Strong.Render(truncateTo(node.Label, max(labelW, 4)))+badge)

	if !m.expanded[node.Address] {
		return lines
	}
	if len(node.Attrs) == 0 {
		return append(lines, ui.Style.Muted.Render("(no attributes recorded)"))
	}
	for _, attr := range node.Attrs {
		prefix := truncateTo(attr.Name, textW/2) + " = "
		style := ui.Style.Muted
		if attr.Sensitive {
			style = ui.Style.Sensitive
		}
		value := truncateTo(attr.Value, max(textW-ansi.StringWidth(prefix), 4))
		lines = append(lines, ui.Style.Subtle.Render(prefix)+style.Render(value))
	}
	return lines
}

// renderCard boxes a card's precomputed lines. Selection fills the interior
// with the brand-soft tone and thickens the border; the border colour always
// carries the resource mode.
func (m model) renderCard(card cardFrame, selected bool) string {
	style := lipgloss.NewStyle().
		Width(cardWidth).
		Padding(0, 1).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ui.ModeColor(card.node.Mode))
	if selected {
		style = style.Border(lipgloss.ThickBorder()).Background(ui.ColorSelected)
	}
	return style.Render(strings.Join(card.lines, "\n"))
}

// --- connectors -----------------------------------------------------------------

// connectors draws dependency arrows in the gutters flanking the selected
// column: dependencies feed in from the left, dependents flow out to the
// right. Only immediately adjacent columns can be drawn, because the columns
// in between are occupied by cards and leave no space to route a line through.
// Relationships further away are carried by the ◂ / ▸ markers on the cards
// themselves and by the footer listing.
func (m model) connectors(f frame, selected *resource, first, last, scroll, bodyH int) (left, right []string) {
	if selected == nil {
		return nil, nil
	}
	card, ok := f[m.col].cardAt(m.row)
	if !ok {
		return nil, nil
	}
	selY := clampTo(card.center(scroll), bodyH-1)

	if m.col-1 >= first {
		if deps := f.centersOf(m.col-1, selected.DependsOn, scroll, bodyH); len(deps) > 0 {
			left = m.renderGutter(deps, []int{selY}, bodyH)
		}
	}
	if m.col+1 < last {
		if users := f.centersOf(m.col+1, selected.UsedBy, scroll, bodyH); len(users) > 0 {
			right = m.renderGutter([]int{selY}, users, bodyH)
		}
	}
	return left, right
}

// centersOf returns the on-screen centres of the given addresses within one
// column, skipping any that fall outside the window.
func (f frame) centersOf(col int, addrs []string, scroll, bodyH int) []int {
	if col < 0 || col >= len(f) || len(addrs) == 0 {
		return nil
	}
	want := make(map[string]struct{}, len(addrs))
	for _, addr := range addrs {
		want[addr] = struct{}{}
	}
	var centers []int
	for _, card := range f[col].cards {
		if _, ok := want[card.node.Address]; !ok {
			continue
		}
		if y := card.center(scroll); y >= 0 && y < bodyH {
			centers = append(centers, y)
		}
	}
	return centers
}

// renderGutter draws one connector gutter, gutterWidth cells wide: a vertical
// rail with stubs reaching the left edge at every leftRow and the right edge
// at every rightRow. Rows reaching the right edge end in an arrowhead, since
// dependency flow always reads left to right.
func (m model) renderGutter(leftRows, rightRows []int, bodyH int) []string {
	rail := gutterWidth / 2
	span := slices.Concat(leftRows, rightRows)
	low, high := slices.Min(span), slices.Max(span)

	onLeft := make(map[int]struct{}, len(leftRows))
	for _, y := range leftRows {
		onLeft[y] = struct{}{}
	}
	onRight := make(map[int]struct{}, len(rightRows))
	for _, y := range rightRows {
		onRight[y] = struct{}{}
	}

	lines := make([]string, bodyH)
	blank := strings.Repeat(" ", gutterWidth)
	for y := range bodyH {
		if y < low || y > high {
			lines[y] = blank
			continue
		}
		_, stubLeft := onLeft[y]
		_, stubRight := onRight[y]

		cells := []rune(blank)
		cells[rail] = railRune(y > low, y < high, stubLeft, stubRight)
		if stubLeft {
			for x := range rail {
				cells[x] = '─'
			}
		}
		if stubRight {
			for x := rail + 1; x < gutterWidth; x++ {
				cells[x] = '─'
			}
			cells[gutterWidth-1] = '▶'
		}
		lines[y] = ui.Style.Arrow.Render(string(cells))
	}
	return lines
}

// railRune picks the box-drawing character for a rail cell from which of its
// four neighbours connect.
func railRune(up, down, left, right bool) rune {
	switch {
	case up && down && left && right:
		return '┼'
	case up && down && left:
		return '┤'
	case up && down && right:
		return '├'
	case up && left && right:
		return '┴'
	case down && left && right:
		return '┬'
	case down && right:
		return '╭'
	case down && left:
		return '╮'
	case up && right:
		return '╰'
	case up && left:
		return '╯'
	case left && right, left, right:
		return '─'
	default:
		return '│'
	}
}
