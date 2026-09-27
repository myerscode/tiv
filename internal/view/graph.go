package view

import (
	"cmp"
	"slices"
	"sort"
	"strings"

	tfjson "github.com/hashicorp/terraform-json"
	"github.com/myerscode/tiv/internal/terraform"
)

// Graph is the node/edge model behind the report's graph panel: module
// container nodes, resource nodes, and dependency edges. It carries no
// coordinates. The frontend computes layout.
type Graph struct {
	Nodes []GraphNode `json:"nodes"`
	Edges []GraphEdge `json:"edges"`
}

// GraphNode is a module container or resource node.
type GraphNode struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Kind  string `json:"kind"` // "module" or "resource"
	// Parent is the ID of the container this node is drawn inside: the owning
	// module for a resource, the enclosing module for a nested module, and
	// empty for the root module and the modules called from it.
	Parent string `json:"parent,omitempty"`
	// Action colors plan nodes (create/update/delete/replace/read).
	// Empty for state reports.
	Action string `json:"action,omitempty"`
	// Provider colors state nodes (short provider name).
	Provider string `json:"provider,omitempty"`
	Mode     string `json:"mode,omitempty"` // "managed" or "data"
}

// GraphEdge is a dependency edge between two resource nodes.
type GraphEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// graphResource is the input for graph building, source-agnostic.
type graphResource struct {
	Address  string
	Module   string
	Action   string
	Provider string
	Mode     string
}

// buildPlanGraph builds the graph of changed resources, with dependency
// edges between changed resources only.
func buildPlanGraph(plan *tfjson.Plan, pv *PlanView, changed map[string]bool) *Graph {
	var resources []graphResource
	for _, module := range pv.Modules {
		for _, change := range module.Changes {
			resources = append(resources, graphResource{
				Address:  change.Address,
				Module:   module.Address,
				Action:   change.Action,
				Provider: terraform.ShortProvider(change.Provider),
				Mode:     change.Mode,
			})
		}
	}

	edges := planEdges(plan, changed)
	return assembleGraph(resources, edges)
}

// buildStateGraph builds the graph of everything in state, with dependency
// edges from depends_on.
func buildStateGraph(state *tfjson.State, sv *StateView) *Graph {
	var resources []graphResource
	var edges []GraphEdge
	present := map[string]bool{}

	for _, module := range sv.Modules {
		for _, resource := range module.Resources {
			resources = append(resources, graphResource{
				Address:  resource.Address,
				Module:   module.Address,
				Provider: terraform.ShortProvider(resource.Provider),
				Mode:     resource.Mode,
			})
			present[resource.Address] = true
		}
	}

	if state.Values != nil {
		collectDependsOn(state.Values.RootModule, present, &edges)
	}

	return assembleGraph(resources, edges)
}

// collectDependsOn walks state modules gathering depends_on edges between
// resources present in the graph. depends_on entries are absolute
// addresses, so they match without module prefixing.
func collectDependsOn(module *tfjson.StateModule, present map[string]bool, edges *[]GraphEdge) {
	if module == nil {
		return
	}
	for _, r := range module.Resources {
		for _, dep := range r.DependsOn {
			if present[dep] && dep != r.Address {
				*edges = append(*edges, GraphEdge{From: r.Address, To: dep})
			}
		}
	}
	for _, child := range module.ChildModules {
		collectDependsOn(child, present, edges)
	}
}

// planEdges derives edges between changed resources from configuration
// expression references. References to module variables and outputs
// resolve down to the concrete resources behind them. The configuration
// names a resource once however many instances count or for_each give it,
// so each configuration address stands for every changed instance of it, and
// an edge joins each referencing instance to each referenced one. Duplicates
// are left for dedupeEdges.
func planEdges(plan *tfjson.Plan, changed map[string]bool) []GraphEdge {
	var edges []GraphEdge
	if plan.Config == nil || plan.Config.RootModule == nil {
		return edges
	}

	instances := indexInstances(changed)
	resolver := newConfigResolver(plan.Config.RootModule)
	for moduleAddr, scope := range resolver.scopes {
		for _, r := range scope.config.Resources {
			froms := instances.of(absoluteAddress(moduleAddr, r.Address))
			if len(froms) == 0 {
				continue
			}
			for _, expr := range r.Expressions {
				for _, ref := range expressionReferences(expr) {
					for _, target := range resolver.resolve(moduleAddr, ref, 0) {
						for _, to := range instances.of(target) {
							for _, from := range froms {
								if from != to {
									edges = append(edges, GraphEdge{From: from, To: to})
								}
							}
						}
					}
				}
			}
		}
	}
	return edges
}

// instanceIndex answers which changed instances an address refers to.
type instanceIndex struct {
	changed  map[string]bool
	byConfig map[string][]string
}

// indexInstances groups the changed addresses by their configuration address,
// so aws_subnet.private reaches private[0] and private[1] alike.
func indexInstances(changed map[string]bool) instanceIndex {
	index := instanceIndex{changed: changed, byConfig: map[string][]string{}}
	for address := range changed {
		config := terraform.ConfigAddress(address)
		index.byConfig[config] = append(index.byConfig[config], address)
	}
	for _, addresses := range index.byConfig {
		sort.Strings(addresses)
	}
	return index
}

// of resolves a referenced address to changed instances: an exact instance
// address names itself, a configuration address names every changed instance
// of it, and anything else (an unchanged instance, an unknown resource) names
// nothing.
func (index instanceIndex) of(address string) []string {
	switch {
	case address == "":
		return nil
	case index.changed[address]:
		return []string{address}
	case address == terraform.ConfigAddress(address):
		return index.byConfig[address]
	default:
		return nil
	}
}

// maxResolveDepth caps reference chains (var -> module output -> var ...)
// to guard against pathological or cyclic configurations.
const maxResolveDepth = 8

// moduleScope is one module in the configuration tree with what its
// references resolve against: variable bindings live in the parent scope,
// output expressions live in this scope's config.
type moduleScope struct {
	parent      string
	config      *tfjson.ConfigModule
	varBindings map[string]*tfjson.Expression
}

// configResolver resolves expression references to absolute resource
// addresses across module boundaries.
type configResolver struct {
	scopes map[string]*moduleScope
}

func newConfigResolver(root *tfjson.ConfigModule) *configResolver {
	resolver := &configResolver{scopes: map[string]*moduleScope{}}
	resolver.add("", "", root, nil)
	return resolver
}

func (cr *configResolver) add(addr, parent string, config *tfjson.ConfigModule, bindings map[string]*tfjson.Expression) {
	if config == nil {
		return
	}
	cr.scopes[addr] = &moduleScope{parent: parent, config: config, varBindings: bindings}
	for name, call := range config.ModuleCalls {
		if call != nil {
			cr.add(joinModule(addr, "module."+name), addr, call.Module, call.Expressions)
		}
	}
}

// resolve turns one expression reference in moduleAddr's scope into zero or
// more absolute resource addresses, following variables up into the parent
// scope and module outputs down into child scopes.
func (cr *configResolver) resolve(moduleAddr, ref string, depth int) []string {
	if depth > maxResolveDepth {
		return nil
	}
	scope, ok := cr.scopes[moduleAddr]
	if !ok {
		return nil
	}

	parts := strings.Split(ref, ".")
	switch parts[0] {
	case "var":
		// Follow the variable to what the parent bound it to.
		if len(parts) < 2 || scope.varBindings == nil {
			return nil
		}
		binding, ok := scope.varBindings[parts[1]]
		if !ok {
			return nil
		}
		var targets []string
		for _, parentRef := range expressionReferences(binding) {
			targets = append(targets, cr.resolve(scope.parent, parentRef, depth+1)...)
		}
		return targets

	case "module":
		// Follow a module output to its defining expression.
		if len(parts) < 3 {
			return nil // bare module reference, too coarse to resolve
		}
		childAddr := joinModule(moduleAddr, "module."+parts[1])
		child, ok := cr.scopes[childAddr]
		if !ok {
			return nil
		}
		out, ok := child.config.Outputs[parts[2]]
		if !ok || out.Expression == nil {
			return nil
		}
		var targets []string
		for _, childRef := range expressionReferences(out.Expression) {
			targets = append(targets, cr.resolve(childAddr, childRef, depth+1)...)
		}
		return targets

	default:
		if address := referenceAddress(ref); address != "" {
			return []string{absoluteAddress(moduleAddr, address)}
		}
		return nil
	}
}

// expressionReferences collects references from an expression tree.
func expressionReferences(expr *tfjson.Expression) []string {
	if expr == nil || expr.ExpressionData == nil {
		return nil
	}
	refs := append([]string{}, expr.References...)
	for _, block := range expr.NestedBlocks {
		for _, nested := range block {
			refs = append(refs, expressionReferences(nested)...)
		}
	}
	return refs
}

// referenceAddress trims an expression reference down to a resource
// address, e.g. "aws_vpc.main.id" -> "aws_vpc.main". Non-resource
// references (var.x, local.y, module outputs) return "".
func referenceAddress(ref string) string {
	parts := strings.Split(ref, ".")
	if len(parts) < 2 {
		return ""
	}
	switch parts[0] {
	case "var", "local", "each", "count", "path", "terraform", "module":
		return ""
	case "data":
		if len(parts) < 3 {
			return ""
		}
		return strings.Join(parts[:3], ".")
	default:
		return strings.Join(parts[:2], ".")
	}
}

// absoluteAddress prefixes a module-relative address with its module.
func absoluteAddress(moduleAddr, address string) string {
	if moduleAddr == "" || address == "" || strings.HasPrefix(address, moduleAddr+".") {
		return address
	}
	return moduleAddr + "." + address
}

func joinModule(parent, child string) string {
	if parent == "" {
		return child
	}
	return parent + "." + child
}

// assembleGraph emits one container node per module and a child node per
// resource, both in sorted order so output is stable across runs. A nested
// module's container is parented to its enclosing module's, so every ancestor
// gets a container even when it holds no resources of its own.
func assembleGraph(resources []graphResource, edges []GraphEdge) *Graph {
	graph := &Graph{Nodes: []GraphNode{}, Edges: dedupeEdges(edges)}

	byModule := map[string][]graphResource{}
	for _, r := range resources {
		byModule[r.Module] = append(byModule[r.Module], r)
		for parent := terraform.ParentModule(r.Module); parent != ""; parent = terraform.ParentModule(parent) {
			if _, ok := byModule[parent]; !ok {
				byModule[parent] = nil
			}
		}
	}

	moduleAddrs := make([]string, 0, len(byModule))
	for addr := range byModule {
		moduleAddrs = append(moduleAddrs, addr)
	}
	sort.Slice(moduleAddrs, func(i, j int) bool { return moduleLess(moduleAddrs[i], moduleAddrs[j]) })

	for _, moduleAddr := range moduleAddrs {
		members := byModule[moduleAddr]
		sort.Slice(members, func(i, j int) bool { return members[i].Address < members[j].Address })

		moduleID := "module:" + moduleAddr
		node := GraphNode{ID: moduleID, Label: moduleLabel(moduleAddr), Kind: "module"}
		if parent := terraform.ParentModule(moduleAddr); parent != "" {
			node.Parent = "module:" + parent
		}
		graph.Nodes = append(graph.Nodes, node)

		for _, member := range members {
			graph.Nodes = append(graph.Nodes, GraphNode{
				ID:       member.Address,
				Label:    terraform.ShortAddress(member.Address, moduleAddr),
				Kind:     "resource",
				Parent:   moduleID,
				Action:   member.Action,
				Provider: member.Provider,
				Mode:     member.Mode,
			})
		}
	}

	return graph
}

// dedupeEdges drops repeated edges and fixes their order. Plan edges come from
// walking the configuration, a tree of maps, so without this the served report
// would differ from one run to the next.
func dedupeEdges(edges []GraphEdge) []GraphEdge {
	seen := map[GraphEdge]bool{}
	out := make([]GraphEdge, 0, len(edges))
	for _, edge := range edges {
		if !seen[edge] {
			seen[edge] = true
			out = append(out, edge)
		}
	}
	slices.SortFunc(out, func(a, b GraphEdge) int {
		return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To))
	})
	return out
}
