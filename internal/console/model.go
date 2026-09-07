package console

import (
	"maps"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/myerscode/tiv/internal/terraform"
	"github.com/myerscode/tiv/internal/view"
)

// bodyView is which body the console shows.
type bodyView int

const (
	graphBody bodyView = iota
	listBody
)

// model is the bubbletea model for the console report.
//
// Init, Update, and View take a value receiver, per the bubbletea contract:
// Update mutates its own copy and returns it as the next model. The helper
// mutators in update.go take pointer receivers so they can act on that copy
// in place; they are never called on a shared instance.
type model struct {
	report *view.Report
	layout *layout
	keys   keyMap
	help   help.Model
	search textinput.Model

	width, height int
	ready         bool

	body      bodyView
	col, row  int // graph selection
	colScroll int // leftmost visible column
	listSel   int // list selection

	expanded map[string]bool

	modeFilter     string   // "", modeManaged, or modeData
	providerFilter string   // "", or a provider type
	providers      []string // distinct provider types, sorted, for cycling

	searching bool
	searchMsg string
	lastQuery string // committed search, replayed by n and N
	showHelp  bool
}

func newModel(report *view.Report) model {
	input := textinput.New()
	input.Prompt = "/"
	input.Placeholder = "part of an address, Enter to jump"
	input.CharLimit = 120
	// Width is set from the terminal size on the first WindowSizeMsg. It must
	// end up non-zero: bubbles sizes its placeholder buffer to Width+1 runes,
	// so a zero Width silently collapses the placeholder to a single letter.

	providerSet := map[string]struct{}{}
	for provider := range report.State.Providers {
		providerSet[terraform.ShortProvider(provider)] = struct{}{}
	}

	m := model{
		report:    report,
		layout:    buildLayout(report.State),
		keys:      newKeyMap(),
		help:      help.New(),
		search:    input,
		expanded:  map[string]bool{},
		providers: slices.Sorted(maps.Keys(providerSet)),
	}
	m.col, m.row = m.firstVisible()
	return m
}

func (m model) Init() tea.Cmd { return nil }

// --- filtering and visibility ------------------------------------------------

// nodeVisible applies the mode and provider filters.
func (m model) nodeVisible(node *resource) bool {
	if node == nil {
		return false
	}
	if m.modeFilter != "" && node.Mode != m.modeFilter {
		return false
	}
	if m.providerFilter != "" && terraform.ShortProvider(node.Provider) != m.providerFilter {
		return false
	}
	return true
}

// visibleRows lists the row indices of visible resources in one column.
// Navigation uses it between frames; rendering uses the precomputed frame in
// render.go instead, which already knows the same set.
func (m model) visibleRows(col int) []int {
	if col < 0 || col > m.layout.MaxCol() {
		return nil
	}
	var rows []int
	for row, node := range m.layout.Columns[col] {
		if m.nodeVisible(node) {
			rows = append(rows, row)
		}
	}
	return rows
}

// anyVisible reports whether any resource survives the active filters.
func (m model) anyVisible() bool {
	for _, column := range m.layout.Columns {
		if slices.ContainsFunc(column, m.nodeVisible) {
			return true
		}
	}
	return false
}

// emptyMessage explains an empty body: a genuinely empty report reads
// differently from one filtered down to nothing.
func (m model) emptyMessage() string {
	if len(m.layout.ByAddr) == 0 {
		return "This state contains no resources."
	}
	return "No resources match the active filters. Press m or p to clear them."
}

// listItems flattens visible resources in column order for list mode.
func (m model) listItems() []*resource {
	var items []*resource
	for _, column := range m.layout.Columns {
		for _, node := range column {
			if m.nodeVisible(node) {
				items = append(items, node)
			}
		}
	}
	return items
}

func (m model) firstVisible() (int, int) {
	for col := 0; col <= m.layout.MaxCol(); col++ {
		if rows := m.visibleRows(col); len(rows) > 0 {
			return col, rows[0]
		}
	}
	return 0, 0
}

// selected returns the resource under the cursor in the active body.
func (m model) selected() *resource {
	if m.body == listBody {
		items := m.listItems()
		if m.listSel >= 0 && m.listSel < len(items) {
			return items[m.listSel]
		}
		return nil
	}
	return m.layout.At(m.col, m.row)
}

// matchList returns the visible resources whose address contains query, in
// the same order the list body shows them. query must already be lowercased.
func (m model) matchList(query string) []*resource {
	var out []*resource
	for _, node := range m.listItems() {
		if strings.Contains(strings.ToLower(node.Address), query) {
			out = append(out, node)
		}
	}
	return out
}

// --- relationships ------------------------------------------------------------

// relation describes how a resource relates to the current selection.
type relation int

const (
	unrelated  relation = iota
	upstream            // the selection depends on this resource
	downstream          // this resource depends on the selection
)

// glyph is the marker drawn on a related resource: ◂ points back toward what
// the selection needs, ▸ points on to what needs the selection.
func (r relation) glyph() string {
	switch r {
	case upstream:
		return "◂"
	case downstream:
		return "▸"
	default:
		return ""
	}
}

// relations maps addresses to their relationship with the current selection.
// Every related resource carries a marker wherever it sits, so a dependency
// several columns away stays visible even though connector arrows can only be
// drawn in the gutters immediately beside the selection.
func (m model) relations() map[string]relation {
	selected := m.selected()
	if selected == nil {
		return nil
	}
	rels := make(map[string]relation, len(selected.DependsOn)+len(selected.UsedBy))
	for _, addr := range selected.DependsOn {
		rels[addr] = upstream
	}
	for _, addr := range selected.UsedBy {
		rels[addr] = downstream
	}
	delete(rels, selected.Address) // never mark the selection itself
	return rels
}

// --- small helpers -------------------------------------------------------------

// nextModeFilter cycles all → managed → data → all.
func nextModeFilter(current string) string {
	switch current {
	case "":
		return modeManaged
	case modeManaged:
		return modeData
	default:
		return ""
	}
}

// nextInCycle cycles "" → values… → "".
func nextInCycle(values []string, current string) string {
	if len(values) == 0 {
		return ""
	}
	if current == "" {
		return values[0]
	}
	for i, v := range values {
		if v == current {
			if i+1 < len(values) {
				return values[i+1]
			}
			return ""
		}
	}
	return ""
}

// nearestInt returns the value closest to want.
func nearestInt(values []int, want int) int {
	best := values[0]
	for _, v := range values[1:] {
		if absInt(v-want) < absInt(best-want) {
			best = v
		}
	}
	return best
}

// clampTo clamps v into [0, high]; a negative high (an empty range) yields 0.
func clampTo(v, high int) int {
	if high < 0 {
		return 0
	}
	return min(max(v, 0), high)
}

func absInt(v int) int {
	return max(v, -v)
}
