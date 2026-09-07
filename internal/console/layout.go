package console

import (
	"cmp"
	"slices"

	"github.com/myerscode/tiv/internal/terraform"
	"github.com/myerscode/tiv/internal/view"
)

// resource is one state resource placed in the layered layout.
type resource struct {
	Address  string
	Label    string // display name: address with the module prefix trimmed
	Module   string // owning module's display name, "root" at the root
	Mode     string // managed or data
	Provider string
	Attrs    []view.Attr

	// DependsOn and UsedBy mirror the view model's dependency chips and
	// drive both the ←/→ navigation and the connector arrows.
	DependsOn []string
	UsedBy    []string

	Col, Row int // position in the layered layout
}

// layout is the layered arrangement of a state report: resources
// with no dependencies in column 0, each dependent to the right of what it
// depends on.
type layout struct {
	Columns [][]*resource
	ByAddr  map[string]*resource
}

// buildLayout flattens a StateView into layered columns. The layer
// of a resource is one past the deepest of its dependencies, considering
// only dependencies that are themselves in the report.
func buildLayout(sv *view.StateView) *layout {
	grid := &layout{ByAddr: map[string]*resource{}}

	var nodes []*resource
	for _, module := range sv.Modules {
		for i := range module.Resources {
			r := &module.Resources[i]
			node := &resource{
				Address:   r.Address,
				Label:     terraform.ShortAddress(r.Address, module.Address),
				Module:    module.Label,
				Mode:      r.Mode,
				Provider:  r.Provider,
				Attrs:     r.Attributes,
				DependsOn: r.DependsOn,
				UsedBy:    r.UsedBy,
			}
			nodes = append(nodes, node)
			grid.ByAddr[node.Address] = node
		}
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
		slices.SortFunc(column, func(a, b *resource) int { return cmp.Compare(a.Address, b.Address) })
		for row, node := range column {
			node.Row = row
		}
	}
	return grid
}

// layerDepths computes each resource's column: 0 for resources with no
// in-report dependencies, otherwise one past the deepest dependency. A
// visited set guards against dependency cycles, which valid state should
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
