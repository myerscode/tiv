package console

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/myerscode/tiv/internal/ui"
)

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		ui.ApplyTheme(msg.IsDark())
		return m, nil
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.help.SetWidth(msg.Width)
		// Leave room for the "/" prompt and a trailing cell.
		m.search.SetWidth(max(msg.Width-2, 20))
		m.ready = true
		m.clampColScroll()
		return m, nil
	case tea.KeyPressMsg:
		var next tea.Model
		var cmd tea.Cmd
		if m.searching {
			next, cmd = m.updateSearch(msg)
		} else {
			next, cmd = m.updateKeys(msg)
		}
		// Repaint rather than let the frame be diffed. Bubble Tea leaves stale
		// cells behind when a line gets shorter, and every body here does that
		// routinely: rows expand and collapse, the window scrolls, and the
		// footer context changes length as the selection moves. Padding lines
		// out cannot fix it, because trailing spaces are stripped before the
		// diff runs. A frame this size costs nothing to redraw.
		return next, tea.Batch(cmd, tea.ClearScreen)
	}
	return m, nil
}

func (m model) updateSearch(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		// The text input swallows every key it does not recognise, so quit
		// has to be handled before delegating or the chord dies here.
		return m, tea.Quit
	case "esc":
		m.searching = false
		m.search.Blur()
		m.search.SetValue("")
		return m, nil
	case "enter":
		query := m.search.Value()
		m.searching = false
		m.search.Blur()
		m.search.SetValue("")
		m.commitSearch(query)
		return m, nil
	}
	var cmd tea.Cmd
	m.search, cmd = m.search.Update(msg)
	return m, cmd
}

func (m model) updateKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	keys := m.keys
	switch {
	case key.Matches(msg, keys.Quit):
		return m, tea.Quit

	case key.Matches(msg, keys.Close):
		m.showHelp = false
		m.searchMsg = ""
		return m, nil

	case key.Matches(msg, keys.Help):
		m.showHelp = !m.showHelp
		return m, nil
	}

	// The help overlay owns the whole screen; letting navigation and filter
	// keys through would mutate state the user cannot see.
	if m.showHelp {
		return m, nil
	}

	switch {
	case key.Matches(msg, keys.Search):
		m.searching = true
		m.searchMsg = ""
		// Focus returns the cursor-blink command; dropping it leaves a static
		// block where a text cursor should be.
		return m, m.search.Focus()

	case key.Matches(msg, keys.NextMatch):
		m.cycleMatch(1)
		return m, nil

	case key.Matches(msg, keys.PrevMatch):
		m.cycleMatch(-1)
		return m, nil

	case key.Matches(msg, keys.ToggleView):
		m.cycleBody()
		// The match count described the layout just left. n and N recompute
		// it against the new one, so until then the footer says nothing false.
		m.searchMsg = ""
		return m, nil

	case key.Matches(msg, keys.Expand):
		if node := m.selected(); node != nil {
			m.expanded[node.Address] = !m.expanded[node.Address]
		}
		return m, nil

	case key.Matches(msg, keys.Collapse):
		m.expanded = map[string]bool{}
		return m, nil

	case key.Matches(msg, keys.FilterMode):
		m.facetFilter = nextInCycle(m.facets, m.facetFilter)
		m.settleSelection()
		return m, nil

	case key.Matches(msg, keys.FilterProvider):
		m.providerFilter = nextInCycle(m.providers, m.providerFilter)
		m.settleSelection()
		return m, nil

	case key.Matches(msg, keys.ShowUnchanged):
		m.showUnchanged = !m.showUnchanged
		m.settleSelection()
		return m, nil

	case key.Matches(msg, keys.ToggleAffected):
		if m.hasAffected() {
			m.hideAffected = !m.hideAffected
			m.settleSelection()
		}
		return m, nil
	}

	if m.body == listBody {
		return m.updateListKeys(msg)
	}
	return m.updateGraphKeys(msg)
}

func (m model) updateGraphKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	keys := m.keys
	switch {
	case key.Matches(msg, keys.Up):
		m.step(-1)
	case key.Matches(msg, keys.Down):
		m.step(1)
	case key.Matches(msg, keys.Left):
		m.jumpAcross(-1)
	case key.Matches(msg, keys.Right):
		m.jumpAcross(1)
	case key.Matches(msg, keys.Top):
		if rows := m.visibleRows(m.col); len(rows) > 0 {
			m.row = rows[0]
		}
	case key.Matches(msg, keys.Bottom):
		if rows := m.visibleRows(m.col); len(rows) > 0 {
			m.row = rows[len(rows)-1]
		}
	}
	return m, nil
}

func (m model) updateListKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	items := m.listItems()
	keys := m.keys
	switch {
	case key.Matches(msg, keys.Up):
		m.listSel--
	case key.Matches(msg, keys.Down):
		m.listSel++
	case key.Matches(msg, keys.Top):
		m.listSel = 0
	case key.Matches(msg, keys.Bottom):
		m.listSel = len(items) - 1
	}
	m.listSel = clampTo(m.listSel, len(items)-1)
	return m, nil
}

// --- graph navigation ---------------------------------------------------------

// step moves the selection within the current column.
func (m *model) step(delta int) {
	rows := m.visibleRows(m.col)
	at := slices.Index(rows, m.row)
	if at < 0 {
		if len(rows) > 0 {
			m.row = rows[0]
		}
		return
	}
	m.row = rows[clampTo(at+delta, len(rows)-1)]
}

// jumpAcross follows a dependency edge: leftward to something the current
// resource depends on, rightward to something that uses it. Connected
// resources are resolved by address, so one sitting several columns away is
// still reachable; the closest wins. With nothing connected in that
// direction the cursor steps to the nearest row of the next occupied column.
func (m *model) jumpAcross(direction int) {
	current := m.grid().At(m.col, m.row)
	if current == nil {
		return
	}

	addrs := current.DependsOn
	if direction > 0 {
		addrs = current.UsedBy
	}

	var target *resource
	for _, addr := range addrs {
		node := m.grid().ByAddr[addr]
		if node == nil || !m.nodeVisible(node) {
			continue
		}
		// Only travel the way the user asked.
		if (direction < 0 && node.Col >= m.col) || (direction > 0 && node.Col <= m.col) {
			continue
		}
		if target == nil || absInt(node.Col-m.col) < absInt(target.Col-m.col) {
			target = node
		}
	}
	if target != nil {
		m.col, m.row = target.Col, target.Row
		m.clampColScroll()
		return
	}

	for col := m.col + direction; col >= 0 && col <= m.grid().MaxCol(); col += direction {
		if rows := m.visibleRows(col); len(rows) > 0 {
			m.col, m.row = col, nearestInt(rows, m.row)
			m.clampColScroll()
			return
		}
	}
}

// settleSelection re-homes the cursor after a filter change hides it.
func (m *model) settleSelection() {
	if m.nodeVisible(m.grid().At(m.col, m.row)) {
		m.clampListSelection()
		return
	}
	if rows := m.visibleRows(m.col); len(rows) > 0 {
		m.row = nearestInt(rows, m.row)
		m.clampListSelection()
		return
	}
	m.col, m.row = m.firstVisible()
	m.clampColScroll()
	m.clampListSelection()
}

func (m *model) clampListSelection() {
	m.listSel = clampTo(m.listSel, len(m.listItems())-1)
}

// clampColScroll keeps the selected column within the visible band.
func (m *model) clampColScroll() {
	visible := m.columnsAcross()
	if m.col < m.colScroll {
		m.colScroll = m.col
	}
	if m.col >= m.colScroll+visible {
		m.colScroll = m.col - visible + 1
	}
	if m.colScroll < 0 {
		m.colScroll = 0
	}
}

// --- body sync ----------------------------------------------------------------

func (m *model) syncListToGraph() {
	selected := m.grid().At(m.col, m.row)
	if selected == nil {
		m.listSel = 0
		return
	}
	for i, node := range m.listItems() {
		if node.Address == selected.Address {
			m.listSel = i
			return
		}
	}
	m.listSel = 0
}

// cycleBody steps through the three readings of a report: the dependency graph,
// the flat list, and the modules those resources sit in. The selection follows,
// so whatever the reader was looking at stays under the cursor: entering the
// module view lands on the module owning the selected resource, and leaving it
// lands on that module's first resource.
func (m *model) cycleBody() {
	switch m.body {
	case graphBody:
		m.syncListToGraph()
		m.body = listBody
	case listBody:
		selected := m.selected()
		m.body = moduleBody
		m.selectOwningModule(selected)
	default:
		selected := m.selected()
		m.body = graphBody
		m.selectFirstMember(selected)
	}
}

// selectOwningModule puts the cursor on the module that holds a resource, or
// re-homes it when there is nothing to follow.
func (m *model) selectOwningModule(resource *resource) {
	if resource != nil {
		if module := m.grid().ByAddr[resource.Module]; module != nil {
			m.col, m.row = module.Col, module.Row
		}
	}
	m.settleSelection()
}

// selectFirstMember puts the cursor on the first visible resource inside a
// module, or re-homes it when there is nothing to follow.
func (m *model) selectFirstMember(module *resource) {
	if module != nil {
		if at := slices.IndexFunc(module.Members, m.nodeVisible); at >= 0 {
			m.selectResource(module.Members[at])
			return
		}
	}
	m.settleSelection()
}

// --- search -------------------------------------------------------------------

// commitSearch remembers the query and selects its first match at or after
// the cursor, wrapping. The query stays available so n and N can walk the
// remaining matches without retyping it.
func (m *model) commitSearch(query string) {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return
	}
	m.lastQuery = query

	matches := m.matchList(query)
	if len(matches) == 0 {
		m.searchMsg = fmt.Sprintf("no match for %q", query)
		return
	}

	// Prefer the first match at or after the current position so a search
	// reads forward from where the user is looking.
	target := 0
	if selected := m.selected(); selected != nil {
		items := m.listItems()
		from := slices.IndexFunc(items, func(r *resource) bool { return r.Address == selected.Address })
		for i, match := range matches {
			at := slices.IndexFunc(items, func(r *resource) bool { return r.Address == match.Address })
			if at >= from {
				target = i
				break
			}
		}
	}
	m.selectMatch(matches, target)
}

// cycleMatch steps to the next or previous match of the committed query,
// wrapping at either end.
func (m *model) cycleMatch(direction int) {
	if m.lastQuery == "" {
		m.searchMsg = "no previous search; press / to search"
		return
	}
	matches := m.matchList(m.lastQuery)
	if len(matches) == 0 {
		m.searchMsg = fmt.Sprintf("no match for %q", m.lastQuery)
		return
	}

	at := -1
	if selected := m.selected(); selected != nil {
		at = slices.IndexFunc(matches, func(r *resource) bool { return r.Address == selected.Address })
	}
	switch {
	case at >= 0:
		at = (at + direction + len(matches)) % len(matches)
	case direction < 0:
		at = len(matches) - 1 // stepping back from outside the set enters at the end
	default:
		at = 0
	}
	m.selectMatch(matches, at)
}

// selectMatch moves the cursor onto one match and reports the position, so the
// footer can show progress and advertise the keys that continue the search.
func (m *model) selectMatch(matches []*resource, at int) {
	m.selectResource(matches[at])
	m.searchMsg = fmt.Sprintf("%q · match %d of %d · n/N to cycle", m.lastQuery, at+1, len(matches))
}

// selectResource points both bodies at one resource.
func (m *model) selectResource(node *resource) {
	m.col, m.row = node.Col, node.Row
	m.clampColScroll()
	m.syncListToGraph()
}
