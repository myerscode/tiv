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
	graph := assembleGraph(resources, edges)

	// Without a configuration block there are no references to resolve, so the
	// graph has neither edges nor labels. Say why rather than leave a reader
	// guessing whether the resources genuinely depend on nothing.
	if len(graph.Nodes) > 0 && (plan.Config == nil || plan.Config.RootModule == nil) {
		graph.LinksNote = noteNoPlanConfig
	}
	return graph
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
	// attribute, so its edges are never labelled. (Task 10 will recover the
	// attributes from the project's HCL when it is present.)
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
			for attr, expr := range r.Expressions {
				for _, ref := range expressionReferences(expr) {
					consumer := consumerName(attr, ref)
					for _, target := range resolver.resolve(moduleAddr, ref, 0) {
						for _, to := range instances.of(target.addr) {
							for _, from := range froms {
								if from != to {
									edges = append(edges, GraphEdge{
										From:  from,
										To:    to,
										Links: linkOf(consumer, target.producer),
									})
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

// consumerName is the near end of an edge's label: the input variable a
// cross-module reference enters through, so both sides read as the module's
// interface, otherwise the attribute the reference sits in.
func consumerName(attr, ref string) string {
	if name, ok := strings.CutPrefix(ref, "var."); ok {
		return strings.SplitN(name, ".", 2)[0]
	}
	return attr
}

// linkOf makes the one-element link slice for an edge, or none unless both
// ends are named: "consumer ← producer" says nothing with half of it missing,
// so a reference to a whole resource with no attribute (and no module output
// to stand in for one) leaves the edge unlabelled.
func linkOf(consumer, producer string) []EdgeLink {
	if consumer == "" || producer == "" {
		return nil
	}
	return []EdgeLink{{From: consumer, To: producer}}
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

// resolved is one endpoint a reference resolves to: the absolute address of
// the depended-on resource, and the name a reader sees it produce under — the
// module output the value came out of when the reference crossed a boundary,
// otherwise the attribute on the resource itself.
type resolved struct {
	addr     string
	producer string
}

// resolve turns one expression reference in moduleAddr's scope into zero or
// more resolved endpoints, following variables up into the parent scope and
// module outputs down into child scopes. The producer name is the output a
// cross-boundary reference entered through, so an edge is labelled by the
// interface the two sides share rather than the private attribute at the far
// end; a reference that stays in one scope keeps the attribute it names.
func (cr *configResolver) resolve(moduleAddr, ref string, depth int) []resolved {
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
		var targets []resolved
		for _, parentRef := range expressionReferences(binding) {
			targets = append(targets, cr.resolve(scope.parent, parentRef, depth+1)...)
		}
		return targets

	case "module":
		// Follow a module output to its defining expression. The output name is
		// what the far end produces as far as a reader at this edge can see, so
		// it labels the endpoint whatever attribute lies behind it.
		if len(parts) < 3 {
			return nil // bare module reference, too coarse to resolve
		}
		childAddr := joinModule(moduleAddr, "module."+parts[1])
		child, ok := cr.scopes[childAddr]
		if !ok {
			return nil
		}
		output := parts[2]
		out, ok := child.config.Outputs[output]
		if !ok || out.Expression == nil {
			return nil
		}
		var targets []resolved
		for _, childRef := range expressionReferences(out.Expression) {
			for _, t := range cr.resolve(childAddr, childRef, depth+1) {
				targets = append(targets, resolved{addr: t.addr, producer: output})
			}
		}
		return targets

	default:
		if address := referenceAddress(ref); address != "" {
			return []resolved{{addr: absoluteAddress(moduleAddr, address), producer: referenceAttribute(ref)}}
		}
		return nil
	}
}

// referenceAttribute is the attribute a direct resource reference names, the
// segment after the address: "aws_vpc.main.id" -> "id",
// "data.aws_region.current.name" -> "name". It is "" when the reference stops
// at the resource, naming no attribute.
func referenceAttribute(ref string) string {
	parts := strings.Split(ref, ".")
	start := 2
	if parts[0] == "data" {
		start = 3
	}
	if len(parts) <= start {
		return ""
	}
	return strings.Join(parts[start:], ".")
}

// expressionReferences collects references from an expression tree. Terraform
// emits a resource reference twice, once with the attribute used
// ("aws_sqs_queue.q.arn") and once bare ("aws_sqs_queue.q"); the bare one is
// dropped when its attributed sibling is present, so the edge is labelled by
// the attribute that actually flows rather than by nothing.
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
	return withoutBareDuplicates(refs)
}

// withoutBareDuplicates drops a reference that is a strict prefix of another in
// the list — the bare whole-resource reference Terraform pairs with each
// attributed one.
func withoutBareDuplicates(refs []string) []string {
	out := refs[:0:0]
	for _, ref := range refs {
		bare := false
		for _, other := range refs {
			if other != ref && strings.HasPrefix(other, ref+".") {
				bare = true
				break
			}
		}
		if !bare {
			out = append(out, ref)
		}
	}
	return out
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
