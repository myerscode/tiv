package console

import (
	"maps"
	"slices"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/myerscode/tiv/internal/terraform"
	"github.com/myerscode/tiv/internal/view"
)

// bodyView is which body the console shows.
type bodyView int

const (
	graphBody bodyView = iota
	listBody
	moduleBody
)

// model is the bubbletea model for the console report.
//
// Init, Update, and View take a value receiver, per the bubbletea contract:
// Update mutates its own copy and returns it as the next model. The helper
// mutators in update.go take pointer receivers so they can act on that copy
// in place; they are never called on a shared instance.
type model struct {
	report   *view.Report
	layout   *layout // resources
	byModule *layout // the same resources condensed to one node per module
	keys     keyMap
	help     help.Model
	search   textinput.Model

	width, height int
	ready         bool

	body      bodyView
	col, row  int // graph selection
	colScroll int // leftmost visible column
	listSel   int // list selection

	expanded map[string]bool

	showUnchanged  bool     // reveal the resources a plan leaves alone
	hideAffected   bool     // hide the untouched resources that use a change
	facetFilter    string   // "", or one of facets
	facets         []string // facet values present, in display order, for cycling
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

	// Only one of the two views is ever populated, so this must branch rather
	// than build a default and override it: the other pointer is nil.
	var grid *layout
	var facetOrder []string
	if report.Plan != nil {
		grid, facetOrder = buildPlanLayout(report.Plan), view.PlanActions
	} else {
		grid, facetOrder = buildStateLayout(report.State), []string{modeManaged, modeData}
	}

	// Reading the providers off the laid-out nodes covers both report kinds
	// and lists only what is on screen: a plan's no-ops never reach here.
	providerSet := map[string]struct{}{}
	for _, node := range grid.ByAddr {
		if node.Provider != "" {
			providerSet[terraform.ShortProvider(node.Provider)] = struct{}{}
		}
	}

	m := model{
		report:    report,
		layout:    grid,
		byModule:  buildModuleLayout(grid, wiringOf(report)),
		keys:      newKeyMap(),
		help:      help.New(),
		search:    input,
		expanded:  map[string]bool{},
		facets:    facetsPresent(facetOrder, grid),
		providers: slices.Sorted(maps.Keys(providerSet)),
	}
	m.col, m.row = m.firstVisible()
	return m
}

// hasUnchanged reports whether the plan left anything alone, and so whether the
// reveal toggle has anything to offer.
func (m model) hasUnchanged() bool {
	return m.isPlan() && len(m.report.Plan.Untouched) > 0
}

// grid is the layout the active body reads: resources, or the same resources
// condensed into their modules. Everything downstream of this — layering,
// windowing, navigation, connectors, search — works the same either way.
func (m model) grid() *layout {
	if m.body == moduleBody {
		return m.byModule
	}
	return m.layout
}

// wiringOf keys each module's wiring by its full name, which is how the layout
// names modules. Only a plan records any.
func wiringOf(report *view.Report) map[string]view.ModuleWiring {
	wiring := map[string]view.ModuleWiring{}
	if report.Plan == nil {
		return wiring
	}
	for _, group := range [][]view.ModuleChanges{report.Plan.Modules, report.Plan.Untouched} {
		for _, module := range group {
			wiring[moduleName(module.Address)] = module.Wiring
		}
	}
	return wiring
}

// isPlan reports whether the console is showing a plan. The report's populated
// view decides, so a mislabelled Kind cannot send rendering down the wrong
// path.
func (m model) isPlan() bool { return m.report.Plan != nil }

func (m model) Init() tea.Cmd { return nil }

// --- filtering and visibility ------------------------------------------------

// nodeVisible applies the facet and provider filters. A module stands or falls
// with its contents, so filtering by action or provider narrows the module view
// to the modules that still hold something.
func (m model) nodeVisible(node *resource) bool {
	if node == nil {
		return false
	}
	if node.Members != nil {
		return slices.ContainsFunc(node.Members, m.nodeVisible)
	}
	// A plan is about what changes, so what it leaves alone stays out of the
	// way until asked for. An affected resource is part of what the plan
	// reaches, so it shows from the start unless a hides it.
	if node.Action == view.ActionNoop && !m.showUnchanged && (!node.Affected || m.hideAffected) {
		return false
	}
	if m.facetFilter != "" && node.facet() != m.facetFilter {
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
	if col < 0 || col > m.grid().MaxCol() {
		return nil
	}
	var rows []int
	for row, node := range m.grid().Columns[col] {
		if m.nodeVisible(node) {
			rows = append(rows, row)
		}
	}
	return rows
}

// anyVisible reports whether any resource survives the active filters.
func (m model) anyVisible() bool {
	for _, column := range m.grid().Columns {
		if slices.ContainsFunc(column, m.nodeVisible) {
			return true
		}
	}
	return false
}

// emptyMessage explains an empty body: a genuinely empty report reads
// differently from one filtered down to nothing. An empty plan is the ordinary
// good outcome rather than an anomaly, so it is worded as such.
func (m model) emptyMessage() string {
	if m.isPlan() && m.report.Plan.Add+m.report.Plan.Change+m.report.Plan.Destroy+
		m.report.Plan.Replace+m.report.Plan.Read+m.report.Plan.Drifted == 0 {
		if m.hasUnchanged() && !m.showUnchanged {
			return "No changes. This plan does nothing. Press u to see what it leaves alone."
		}
		return "No changes. This plan does nothing."
	}
	if len(m.grid().ByAddr) == 0 {
		return "This state contains no resources."
	}
	return "No resources match the active filters. Press m or p to clear them."
}

// listItems flattens visible resources in column order for list mode.
func (m model) listItems() []*resource {
	var items []*resource
	for _, column := range m.grid().Columns {
		for _, node := range column {
			if m.nodeVisible(node) {
				items = append(items, node)
			}
		}
	}
	return items
}

func (m model) firstVisible() (int, int) {
	for col := 0; col <= m.grid().MaxCol(); col++ {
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
	return m.grid().At(m.col, m.row)
}

// matchList returns the visible nodes whose address contains query, in the same
// order the list body shows them. query must already be lowercased.
//
// A module matches on the resources it holds as well as its own name, so
// searching for a resource still finds it while reading the module view.
func (m model) matchList(query string) []*resource {
	var out []*resource
	for _, node := range m.listItems() {
		if matchesQuery(node, query) {
			out = append(out, node)
		}
	}
	return out
}

func matchesQuery(node *resource, query string) bool {
	if strings.Contains(strings.ToLower(node.Address), query) {
		return true
	}
	return slices.ContainsFunc(node.Members, func(member *resource) bool {
		return strings.Contains(strings.ToLower(member.Address), query)
	})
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
