package view

import (
	"cmp"
	"maps"
	"slices"
	"sort"

	tfjson "github.com/hashicorp/terraform-json"
	"github.com/myerscode/tiv/internal/terraform"
)

// Graph is the node/edge model behind the report's graph panel: module
// container nodes, resource nodes, and dependency edges. It carries no
// coordinates. The frontend computes layout.
type Graph struct {
	Nodes []GraphNode `json:"nodes"`
	Edges []GraphEdge `json:"edges"`

	// LinksNote explains why the edges carry no attribute labels when the
	// source could not supply them: a plan with no configuration block, or a
	// state report, whose format records dependencies but not the attributes
	// that flow across them. It is empty when the edges are labelled, or when
	// there are no edges to label. Renderers show it where they would show the
	// labels.
	LinksNote string `json:"links_note,omitempty"`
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

	// Links names the attributes that flow across the edge, one per reference
	// behind it: the consuming attribute on From and the producing attribute on
	// To, or, where the edge crosses a module boundary, the input variable and
	// the output it was fed from. It is empty for an edge with no nameable
	// endpoints (an explicit depends_on, a reference through a local) and for
	// state edges, whose source records no attribute data.
	Links []EdgeLink `json:"links,omitempty"`
}

// EdgeLink is one attribute flow across a dependency edge: From consumes what
// To produces. Both are plain names, never values.
type EdgeLink struct {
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

// buildPlanGraph builds the graph of changed resources, with dependency edges
// between them, and of the affected resources: the ones the plan leaves alone
// that depend on a changed one, drawn with their no-op action and an edge to
// each changed resource they use. It returns the affected addresses too.
func buildPlanGraph(plan *tfjson.Plan, pv *PlanView, changed map[string]bool) (*Graph, map[string]bool) {
	untouched := map[string]bool{}
	for _, module := range pv.Untouched {
		for _, change := range module.Changes {
			untouched[change.Address] = true
		}
	}
	everything := maps.Clone(changed)
	maps.Copy(everything, untouched)

	// Keep the edges a reader of the plan needs: between changes, and from an
	// untouched resource to a change it depends on. An edge from a change to an
	// untouched resource, or between two untouched ones, is not about the plan.
	affected := map[string]bool{}
	var edges []GraphEdge
	for _, edge := range planEdges(plan, everything) {
		switch {
		case changed[edge.From] && changed[edge.To]:
			edges = append(edges, edge)
		case untouched[edge.From] && changed[edge.To]:
			edges = append(edges, edge)
			affected[edge.From] = true
		}
	}

	var resources []graphResource
	add := func(groups []ModuleChanges, keep func(string) bool) {
		for _, module := range groups {
			for _, change := range module.Changes {
				if keep(change.Address) {
					resources = append(resources, graphResource{
						Address:  change.Address,
						Module:   module.Address,
						Action:   change.Action,
						Provider: terraform.ShortProvider(change.Provider),
						Mode:     change.Mode,
					})
				}
			}
		}
	}
	add(pv.Modules, func(string) bool { return true })
	add(pv.Untouched, func(address string) bool { return affected[address] })

	graph := assembleGraph(resources, edges)

	// Without a configuration block there are no references to resolve, so the
	// graph has neither edges nor labels. Say why rather than leave a reader
	// guessing whether the resources genuinely depend on nothing.
	if len(graph.Nodes) > 0 && (plan.Config == nil || plan.Config.RootModule == nil) {
		graph.LinksNote = noteNoPlanConfig
	}
	return graph, affected
}

// The notes a graph carries when it cannot label its edges, worded as the
// summary's notes are: what is missing, and the command that supplies it.
const (
	noteNoPlanConfig = "Dependencies and their attributes are unavailable — this plan carries no " +
		"configuration. Produce it with `terraform show -json <planfile>` from the project to draw and " +
		"label them."
	noteStateNoConfig = "Dependency attributes are unavailable — state records dependencies but not the " +
		"attributes that flow across them."
)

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

	graph := assembleGraph(resources, edges)
	// State records which resources depend on which, never through which
	// attribute, so its edges are never labelled.
	if len(graph.Edges) > 0 {
		graph.LinksNote = noteStateNoConfig
	}
	return graph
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
// an edge joins each referencing instance to each referenced one.
func planEdges(plan *tfjson.Plan, changed map[string]bool) []GraphEdge {
	var edges []GraphEdge
	if plan.Config == nil || plan.Config.RootModule == nil {
		return edges
	}

	// Merge repeats as they are found: a reference between two resources with
	// many instances each pairs every instance with every other, and keeping
	// each repeat until dedupeEdges ran could hold hundreds of thousands.
	index := map[[2]string]int{}
	add := func(from, to string, links []EdgeLink) {
		key := [2]string{from, to}
		if at, seen := index[key]; seen {
			edges[at].Links = MergeLinks(edges[at].Links, links)
			return
		}
		index[key] = len(edges)
		edges = append(edges, GraphEdge{From: from, To: to, Links: links})
	}

	instances := indexInstances(changed)
	resolver := newConfigResolver(plan.Config.RootModule)
	for moduleAddr, scope := range resolver.scopes {
		for _, r := range scope.config.Resources {
			froms := instances.of(absoluteAddress(moduleAddr, r.Address))
			if len(froms) == 0 {
				continue
			}
			for attr, expr := range r.Expressions {
				for _, ref := range expressionReferences(expr) {
					consumer := consumerName(attr, ref)
					for _, target := range resolver.resolve(moduleAddr, ref, 0) {
						for _, to := range instances.of(target.addr) {
							for _, from := range froms {
								if from != to {
									add(from, to, linkOf(consumer, target.producer))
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
	index := map[[2]string]int{} // From,To -> position in out
	out := make([]GraphEdge, 0, len(edges))
	for _, edge := range edges {
		key := [2]string{edge.From, edge.To}
		pos, seen := index[key]
		if !seen {
			index[key] = len(out)
			out = append(out, GraphEdge{From: edge.From, To: edge.To})
			pos = len(out) - 1
		}
		out[pos].Links = MergeLinks(out[pos].Links, edge.Links)
	}
	for i := range out {
		slices.SortFunc(out[i].Links, func(a, b EdgeLink) int {
			return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To))
		})
	}
	slices.SortFunc(out, func(a, b GraphEdge) int {
		return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To))
	})
	return out
}

// MergeLinks appends the links of from to into, keeping each distinct
// consumer/producer pair once. dedupeEdges uses it to fold a repeated edge's
// labels together; a renderer aggregating several edges into one arrow (the
// module overview) uses it the same way.
func MergeLinks(into, from []EdgeLink) []EdgeLink {
	for _, link := range from {
		if !slices.Contains(into, link) {
			into = append(into, link)
		}
	}
	return into
}
