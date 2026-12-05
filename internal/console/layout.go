package console

import (
	"cmp"
	"maps"
	"slices"

	"github.com/myerscode/tiv/internal/terraform"
	"github.com/myerscode/tiv/internal/view"
)

// resource is one entry in the layered layout: a resource in state, or a
// planned change to one.
type resource struct {
	Address  string
	Label    string // display name: address with the module prefix trimmed
	Module   string // owning module's display name, "root" at the root
	Mode     string // managed or data
	Provider string

	// Attrs holds state values and Rows holds a plan's attribute diff, so
	// whichever report built the layout decides which one is populated.
	Attrs []view.Attr
	Rows  []view.AttrDiff

	// Members are the resources inside a module, Parent is the module enclosing
	// it, and Wiring is what the module is passed and declares. All three are
	// set only on the module nodes that buildModuleLayout produces; Parent only
	// on a nested module, and Wiring only by a plan.
	Members []*resource
	Parent  string
	Wiring  view.ModuleWiring

	// Action, ActionLabel, and HiddenUnchanged describe a planned change and
	// are empty for a state report. Reason says why terraform chose the action,
	// MovedFrom and ImportID where the resource came from, and Drifted that it
	// had also changed outside Terraform; all are empty when there is nothing
	// to say.
	Action          string
	ActionLabel     string
	HiddenUnchanged int
	Reason          string
	MovedFrom       string
	ImportID        string
	Drifted         bool
	// Affected marks a resource the plan leaves alone that uses one it changes.
	Affected bool

	// DependsOn and UsedBy mirror the view model's dependency chips and
	// drive both the ←/→ navigation and the connector arrows.
	DependsOn []string
	UsedBy    []string

	Col, Row int // position in the layered layout
}

// layout is the layered arrangement of a report: resources with no
// dependencies in column 0, each dependent to the right of what it depends on.
type layout struct {
	Columns [][]*resource
	ByAddr  map[string]*resource
}

// buildStateLayout lays out the resources held in state.
func buildStateLayout(sv *view.StateView) *layout {
	var nodes []*resource
	for _, module := range sv.Modules {
		for i := range module.Resources {
			r := &module.Resources[i]
			nodes = append(nodes, &resource{
				Address:   r.Address,
				Label:     terraform.ShortAddress(r.Address, module.Address),
				Module:    moduleName(module.Address),
				Mode:      r.Mode,
				Provider:  r.Provider,
				Attrs:     r.Attributes,
				DependsOn: r.DependsOn,
				UsedBy:    r.UsedBy,
			})
		}
	}
	return newLayout(nodes, compareResources)
}

// buildPlanLayout lays out what a plan will do. The untouched resources are
// laid out alongside the changes so the kind filter can reveal them without
// rebuilding anything; they start hidden. A resource appears once: as the
// change the plan makes to it, flagged if it also drifted; failing that as its
// drift, so a resource changed only outside Terraform is never buried among the
// unchanged; failing that as untouched.
func buildPlanLayout(pv *view.PlanView) *layout {
	var nodes []*resource
	seen := map[string]bool{}
	for _, group := range [][]view.ModuleChanges{pv.Modules, pv.Drift, pv.Untouched} {
		for _, module := range group {
			for i := range module.Changes {
				if c := &module.Changes[i]; !seen[c.Address] {
					seen[c.Address] = true
					nodes = append(nodes, planNode(c, module))
				}
			}
		}
	}
	return newLayout(nodes, compareResources)
}

// planNode turns one planned change into a layout node.
func planNode(c *view.ResourceChange, module view.ModuleChanges) *resource {
	node := &resource{
		Address:     c.Address,
		Label:       terraform.ShortAddress(c.Address, module.Address),
		Module:      moduleName(module.Address),
		Mode:        c.Mode,
		Provider:    c.Provider,
		Action:      c.Action,
		ActionLabel: c.ActionLabel,
		Reason:      c.Reason,
		MovedFrom:   c.MovedFrom,
		ImportID:    c.ImportID,
		Drifted:     c.Drifted,
		Affected:    c.Affected,
		DependsOn:   c.DependsOn,
		UsedBy:      c.UsedBy,
	}

	// Nothing is happening to an untouched resource, so a before-and-after
	// reading of it would be noise. It carries plain values instead, the same
	// way a resource in state does.
	if c.Action == view.ActionNoop {
		node.Attrs = currentValues(c.Rows)
		return node
	}

	node.Rows = c.Rows
	node.HiddenUnchanged = c.HiddenUnchanged
	return node
}

// currentValues reads the settled side of a diff whose sides are equal,
// keeping its shape.
func currentValues(rows []view.AttrDiff) []view.Attr {
	values := make([]view.Attr, 0, len(rows))
	for _, row := range rows {
		attr := view.Attr{Name: row.Name, Value: row.Before, Sensitive: row.Sensitive}
		if len(row.Children) > 0 {
			attr.Children = currentValues(row.Children)
		}
		values = append(values, attr)
	}
	return values
}

// newLayout arranges nodes into layered columns, ordering each column by
// compare. The layer of a node is one past the deepest of its dependencies,
// considering only dependencies that are themselves in the report.
func newLayout(nodes []*resource, compare func(a, b *resource) int) *layout {
	grid := &layout{ByAddr: make(map[string]*resource, len(nodes))}
	for _, node := range nodes {
		grid.ByAddr[node.Address] = node
	}

	depth := layerDepths(grid.ByAddr)
	maxDepth := 0
	for _, d := range depth {
		maxDepth = max(maxDepth, d)
	}

	grid.Columns = make([][]*resource, maxDepth+1)
	for _, node := range nodes {
		col := depth[node.Address]
		node.Col = col
		grid.Columns[col] = append(grid.Columns[col], node)
	}
	for _, column := range grid.Columns {
		slices.SortFunc(column, compare)
		for row, node := range column {
			node.Row = row
		}
	}
	return grid
}

// layerDepths computes each resource's column: 0 for resources with no
// in-report dependencies, otherwise one past the deepest dependency. A
// visited set guards against dependency cycles, which a valid report should
// not contain.
func layerDepths(byAddr map[string]*resource) map[string]int {
	depth := map[string]int{}
	var walk func(addr string, visiting map[string]bool) int
	walk = func(addr string, visiting map[string]bool) int {
		if d, ok := depth[addr]; ok {
			return d
		}
		if visiting[addr] {
			return 0
		}
		node := byAddr[addr]
		if node == nil {
			return -1 // dependency outside the report contributes nothing
		}
		visiting[addr] = true
		deepest := -1
		for _, dep := range node.DependsOn {
			deepest = max(deepest, walk(dep, visiting))
		}
		delete(visiting, addr)
		depth[addr] = deepest + 1
		return depth[addr]
	}
	for addr := range byAddr {
		walk(addr, map[string]bool{})
	}
	return depth
}

// buildModuleLayout condenses a resource layout into one module per node, with
// an edge wherever a resource in one module depends on a resource in another.
// Aggregating the laid-out resources rather than the report means this serves
// state and plans alike, and every module node is a resource node as far as the
// geometry, navigation, and connector code is concerned.
func buildModuleLayout(grid *layout, wiring map[string]view.ModuleWiring) *layout {
	var nodes []*resource
	byLabel := map[string]*resource{}

	// Walk resources by address so members list in the order a reader scans
	// for, not the dependency-depth order the columns happen to hold.
	for _, addr := range slices.Sorted(maps.Keys(grid.ByAddr)) {
		member := grid.ByAddr[addr]
		module, ok := byLabel[member.Module]
		if !ok {
			// The module's full name doubles as the address: it is already unique
			// per module and is what the list shows. A module is its own Module so
			// that the cursor can round-trip between the two views through one
			// field. The card label is the name relative to the parent, the same
			// as the browser's. It has no Provider: its members may well disagree.
			parent := terraform.ParentModule(member.Module)
			module = &resource{
				Address: member.Module,
				Label:   terraform.ShortAddress(member.Module, parent),
				Module:  member.Module,
				Parent:  parent,
				Wiring:  wiring[member.Module],
			}
			byLabel[member.Module] = module
			nodes = append(nodes, module)
		}
		module.Members = append(module.Members, member)
	}

	for _, module := range nodes {
		dependsOn := map[string]bool{}
		usedBy := map[string]bool{}
		for _, member := range module.Members {
			collectModules(grid, member.DependsOn, module.Address, dependsOn)
			collectModules(grid, member.UsedBy, module.Address, usedBy)
		}
		module.DependsOn = slices.Sorted(maps.Keys(dependsOn))
		module.UsedBy = slices.Sorted(maps.Keys(usedBy))
	}

	return newLayout(nodes, compareModules)
}

// moduleName is a module's full name, the one the console keys modules by and
// shows in the list and as a resource's context: the root's label, or the
// whole address, so two modules nested under different parents never merge.
func moduleName(address string) string {
	if address == "" {
		return view.RootLabel
	}
	return address
}

// compareModules orders a column with the root module first and the rest by
// address, matching the browser report and the summary.
func compareModules(a, b *resource) int {
	switch {
	case a.Address == view.RootLabel:
		return -1
	case b.Address == view.RootLabel:
		return 1
	default:
		return cmp.Compare(a.Address, b.Address)
	}
}

// compareResources orders a column by address.
func compareResources(a, b *resource) int {
	return cmp.Compare(a.Address, b.Address)
}

// collectModules records the modules owning the given addresses, skipping the
// module doing the asking so a module never depends on itself.
func collectModules(grid *layout, addrs []string, own string, into map[string]bool) {
	for _, addr := range addrs {
		node := grid.ByAddr[addr]
		if node == nil || node.Module == own {
			continue
		}
		into[node.Module] = true
	}
}

// facet is the node's primary classification and the axis the kind filter
// works on: the action a plan will take on it, or its mode in state. Action is
// only ever set by a plan report.
func (r *resource) facet() string {
	if r.Action != "" {
		return r.Action
	}
	return r.Mode
}

// facetsPresent lists the facet values the report actually contains, keeping
// the given display order, so cycling the filter never lands on a value that
// would hide everything.
func facetsPresent(order []string, grid *layout) []string {
	present := make(map[string]bool, len(order))
	for _, node := range grid.ByAddr {
		present[node.facet()] = true
	}
	var values []string
	for _, value := range order {
		if present[value] {
			values = append(values, value)
		}
	}
	return values
}

// MaxCol returns the index of the rightmost column, -1 when empty.
func (l *layout) MaxCol() int { return len(l.Columns) - 1 }

// At returns the node at a column/row position, nil when out of range.
func (l *layout) At(col, row int) *resource {
	if col < 0 || col >= len(l.Columns) {
		return nil
	}
	if row < 0 || row >= len(l.Columns[col]) {
		return nil
	}
	return l.Columns[col][row]
}
