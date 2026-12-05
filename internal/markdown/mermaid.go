package markdown

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/myerscode/tiv/internal/view"
)

// The diagrams are Mermaid flowcharts in the subset every renderer of the last
// few years understands: nested subgraphs, plain and labelled arrows, classDef
// and class. Nodes get generated ids (m1, n17) because addresses carry
// characters and words Mermaid reads as syntax; the address is the quoted
// label.

// How each class of node is drawn: the browser's soft fills with a dark text
// colour, legible on Mermaid's light and dark themes alike.
var classStyles = map[string]string{
	view.ActionCreate:  "fill:#dcfce7,stroke:#16a34a,color:#14532d",
	view.ActionUpdate:  "fill:#fef3c7,stroke:#d97706,color:#451a03",
	view.ActionDelete:  "fill:#fee2e2,stroke:#dc2626,color:#450a0a",
	view.ActionReplace: "fill:#f3e8ff,stroke:#9333ea,color:#3b0764",
	view.ActionRead:    "fill:#e0f2fe,stroke:#0284c7,color:#082f49",
	view.ActionDrift:   "fill:#fce7f3,stroke:#db2777,color:#500724",
	classData:          "fill:#e0f2fe,stroke:#0284c7,color:#082f49",
	classStub:          "fill:#f1f5f9,stroke:#94a3b8,color:#475569,stroke-dasharray:4 3",
	classAffected:      "fill:#ffffff,stroke:#64748b,color:#334155,stroke-dasharray:4 3",
}

const (
	classData = "data"
	classStub = "stub"
	// classAffected draws a resource the plan leaves alone but reaches. It is
	// not the no-op action's name, which Mermaid would not take as a class.
	classAffected = "affected"
)

// classOrder fixes the order classDef lines are written in.
var classOrder = []string{
	view.ActionCreate, view.ActionUpdate, view.ActionDelete, view.ActionReplace,
	view.ActionRead, view.ActionDrift, classAffected, classData, classStub,
}

// severity ranks actions by how much a reader needs to notice them, so a
// module takes the colour of the most consequential thing happening in it.
var severity = []string{view.ActionDelete, view.ActionReplace, view.ActionUpdate, view.ActionCreate, view.ActionRead}

// graphIndex is the report's graph arranged for drawing: modules in report
// order with their children, resources by module, and an id for every node.
type graphIndex struct {
	plan      bool
	modules   []view.GraphNode
	children  map[string][]string         // module id -> child module ids
	resources map[string][]view.GraphNode // module id -> its resource nodes
	owner     map[string]string           // resource id -> module id
	moduleID  map[string]string           // module graph id -> mermaid id
	nodeID    map[string]string           // resource graph id -> mermaid id
	affected  map[string]bool             // resource graph ids the plan leaves alone
	edges     []view.GraphEdge
}

func indexGraph(report *view.Report) *graphIndex {
	g := &graphIndex{
		plan:      report.Plan != nil,
		children:  map[string][]string{},
		resources: map[string][]view.GraphNode{},
		owner:     map[string]string{},
		moduleID:  map[string]string{},
		nodeID:    map[string]string{},
		affected:  map[string]bool{},
	}
	if report.Graph == nil {
		return g
	}
	g.edges = report.Graph.Edges
	modules, resources := 0, 0
	for _, node := range report.Graph.Nodes {
		switch node.Kind {
		case "module":
			modules++
			g.modules = append(g.modules, node)
			g.moduleID[node.ID] = "m" + strconv.Itoa(modules)
			if node.Parent != "" {
				g.children[node.Parent] = append(g.children[node.Parent], node.ID)
			}
		case "resource":
			resources++
			g.nodeID[node.ID] = "n" + strconv.Itoa(resources)
			g.resources[node.Parent] = append(g.resources[node.Parent], node)
			g.owner[node.ID] = node.Parent
			g.affected[node.ID] = node.Action == view.ActionNoop
		}
	}
	return g
}

// topLevel lists the modules drawn at the root of a diagram.
func (g *graphIndex) topLevel() []view.GraphNode {
	var top []view.GraphNode
	for _, module := range g.modules {
		if module.Parent == "" {
			top = append(top, module)
		}
	}
	return top
}

func (g *graphIndex) module(id string) view.GraphNode {
	for _, module := range g.modules {
		if module.ID == id {
			return module
		}
	}
	return view.GraphNode{}
}

// flow builds one flowchart: a body of lines and the classes used, written
// out in a fixed order so the same graph always gives the same text.
type flow struct {
	lines   []string
	classes map[string][]string // class -> node ids, in order of first use
	used    []string
}

func newFlow() *flow {
	return &flow{lines: []string{"flowchart LR"}, classes: map[string][]string{}}
}

func (f *flow) line(depth int, format string, args ...any) {
	f.lines = append(f.lines, strings.Repeat("  ", depth+1)+fmt.Sprintf(format, args...))
}

func (f *flow) classify(id, class string) {
	if class == "" {
		return
	}
	if _, seen := f.classes[class]; !seen {
		f.used = append(f.used, class)
	}
	f.classes[class] = append(f.classes[class], id)
}

func (f *flow) String() string {
	lines := f.lines
	for _, class := range classOrder {
		ids, ok := f.classes[class]
		if !ok {
			continue
		}
		lines = append(lines, "  classDef "+class+" "+classStyles[class])
		lines = append(lines, "  class "+strings.Join(ids, ",")+" "+class)
	}
	return strings.Join(lines, "\n") + "\n"
}

// label makes text safe inside a quoted Mermaid label. Mermaid reads # as the
// start of an entity code and " as the end of the label, so both become
// entity codes, as do angle brackets, which its sanitiser would otherwise
// strip along with whatever followed.
func label(text string) string {
	text = strings.ReplaceAll(text, "#", "#35;")
	text = strings.ReplaceAll(text, `"`, "#quot;")
	text = strings.ReplaceAll(text, "<", "#60;")
	return strings.ReplaceAll(text, ">", "#62;")
}

// A diagram is one flowchart and the title it is shown under. The title is
// empty when a report is drawn whole.
type diagram struct {
	Title string
	Body  string
}

// Mermaid refuses a diagram past about 50,000 characters or 500 edges, and
// one approaching that is unreadable anyway, so a dependency graph beyond
// these bounds is drawn one module at a time.
const (
	splitAtNodes = 150
	splitAtEdges = 400
)

// dependencyGraph draws every resource inside its module, nested as the
// overview nests them, with an arrow from each resource to what it depends on.
// A graph small enough to read is one diagram; a larger one becomes one
// diagram per module, each with the module's own resources plus grey stubs for
// the far ends of its cross-module dependencies, so no edge is lost in the
// split.
func dependencyGraph(report *view.Report) []diagram {
	g := indexGraph(report)
	if len(g.nodeID) == 0 {
		return nil
	}
	if len(g.nodeID) <= splitAtNodes && len(g.edges) <= splitAtEdges {
		return []diagram{{Body: g.wholeGraph()}}
	}

	var diagrams []diagram
	for _, module := range g.modules {
		if len(g.resources[module.ID]) == 0 {
			continue
		}
		diagrams = append(diagrams, diagram{Title: g.fullLabel(module), Body: g.moduleGraph(module)})
	}
	return diagrams
}

// wholeGraph draws every module and resource in one flowchart.
func (g *graphIndex) wholeGraph() string {
	f := newFlow()
	for _, module := range g.topLevel() {
		g.writeModuleResources(f, module, 0)
	}
	for _, edge := range g.edges {
		g.writeEdge(f, edge)
	}
	return f.String()
}

// writeEdge draws one dependency arrow, labelled with the attributes that flow
// across it when the plan named any: "consumer ← producer", one per line.
func (g *graphIndex) writeEdge(f *flow, edge view.GraphEdge) {
	from, to := g.nodeID[edge.From], g.nodeID[edge.To]
	// An affected resource's edge is dotted, as the browser dashes it.
	arrow := "-->"
	if g.affected[edge.From] {
		arrow = "-.->"
	}
	if lbl := edgeLabel(edge.Links); lbl != "" {
		f.line(0, `%s %s|"%s"| %s`, from, arrow, lbl, to)
	} else {
		f.line(0, "%s %s %s", from, arrow, to)
	}
}

// edgeLabel renders an edge's links as "consumer ← producer" lines, one per
// link, joined by Mermaid's line break. It is "" for an edge with no links,
// which is drawn as a plain arrow.
func edgeLabel(links []view.EdgeLink) string {
	if len(links) == 0 {
		return ""
	}
	lines := make([]string, len(links))
	for i, link := range links {
		lines[i] = label(link.From + " ← " + link.To)
	}
	return strings.Join(lines, "<br/>")
}

// writeModuleResources writes a module's subgraph with its resources as nodes,
// then the modules called from it.
func (g *graphIndex) writeModuleResources(f *flow, module view.GraphNode, depth int) {
	f.line(depth, `subgraph %s["%s"]`, g.moduleID[module.ID], label(module.Label))
	for _, resource := range g.resources[module.ID] {
		g.writeResource(f, resource, depth+1)
	}
	for _, child := range g.children[module.ID] {
		g.writeModuleResources(f, g.module(child), depth+1)
	}
	f.line(depth, "end")
}

// writeResource writes one resource node: a stadium for a data source, a box
// for a managed resource, classed by its action in a plan or its mode in state.
func (g *graphIndex) writeResource(f *flow, resource view.GraphNode, depth int) {
	id := g.nodeID[resource.ID]
	if resource.Mode == "data" {
		f.line(depth, `%s(["%s"])`, id, label(resource.Label))
	} else {
		f.line(depth, `%s["%s"]`, id, label(resource.Label))
	}
	switch {
	case g.plan && resource.Action == view.ActionNoop:
		f.classify(id, classAffected)
	case g.plan:
		f.classify(id, resource.Action)
	case resource.Mode == "data":
		f.classify(id, classData)
	}
}

// moduleGraph draws one module on its own: its resources, the edges among them,
// and a stub for every resource outside the module that one of them depends
// on or is used by.
func (g *graphIndex) moduleGraph(module view.GraphNode) string {
	f := newFlow()
	f.line(0, `subgraph %s["%s"]`, g.moduleID[module.ID], label(g.fullLabel(module)))
	for _, resource := range g.resources[module.ID] {
		g.writeResource(f, resource, 1)
	}
	f.line(0, "end")

	// Stubs are drawn once each, in edge order, labelled with the full
	// address since the reader cannot see which module they sit in.
	stubbed := map[string]bool{}
	stub := func(id string) {
		if stubbed[id] {
			return
		}
		stubbed[id] = true
		f.line(0, `%s["%s"]`, g.nodeID[id], label(id))
		f.classify(g.nodeID[id], classStub)
	}
	for _, edge := range g.edges {
		fromHere, toHere := g.owner[edge.From] == module.ID, g.owner[edge.To] == module.ID
		if !fromHere && !toHere {
			continue
		}
		if !fromHere {
			stub(edge.From)
		}
		if !toHere {
			stub(edge.To)
		}
		g.writeEdge(f, edge)
	}
	return f.String()
}

// writeDiagrams writes the two diagram sections of a document: the module
// overview, then the dependency diagram, or one diagram per module under its
// own heading when the graph was too large to draw whole.
func writeDiagrams(d *doc, report *view.Report) {
	d.heading(2, "Modules")
	d.mermaid(moduleOverview(report))

	diagrams := dependencyGraph(report)
	if len(diagrams) == 0 {
		return
	}
	d.heading(2, "Dependencies")
	if report.Graph != nil && report.Graph.LinksNote != "" {
		d.quote(report.Graph.LinksNote)
	}
	for _, diagram := range diagrams {
		if diagram.Title != "" {
			d.heading(3, code(diagram.Title))
		}
		d.mermaid(diagram.Body)
	}
}

// fullLabel names a module for a heading or a standalone diagram, where the
// nesting that would otherwise show its parent is not drawn.
func (g *graphIndex) fullLabel(module view.GraphNode) string {
	if module.Parent == "" {
		return module.Label
	}
	return g.fullLabel(g.module(module.Parent)) + " › " + module.Label
}

// moduleOverview draws the report's modules: every module a subgraph nested in
// the module that calls it, holding one node that counts what is inside, and
// one arrow per pair of modules labelled with how many resource dependencies
// cross between them. It is the picture of a project at a glance, and all that
// a summary draws.
func moduleOverview(report *view.Report) string {
	g := indexGraph(report)
	f := newFlow()

	for _, module := range g.topLevel() {
		g.writeModuleOverview(f, module, 0)
	}

	// Aggregate resource edges into module edges, keyed by the module pair in
	// report order so the arrows come out the same every time. Each pair keeps
	// how many resource dependencies cross it and the distinct boundary
	// crossings behind them, in first-seen order.
	type pair struct{ from, to string }
	type crossing struct {
		count int
		links []view.EdgeLink
	}
	crossings := map[pair]*crossing{}
	for _, edge := range g.edges {
		from, to := g.owner[edge.From], g.owner[edge.To]
		if from == "" || to == "" || from == to {
			continue
		}
		p := pair{from, to}
		c := crossings[p]
		if c == nil {
			c = &crossing{}
			crossings[p] = c
		}
		c.count++
		c.links = view.MergeLinks(c.links, edge.Links)
	}
	pairs := make([]pair, 0, len(crossings))
	for p := range crossings {
		pairs = append(pairs, p)
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].from != pairs[j].from {
			return g.moduleID[pairs[i].from] < g.moduleID[pairs[j].from]
		}
		return g.moduleID[pairs[i].to] < g.moduleID[pairs[j].to]
	})
	for _, p := range pairs {
		c := crossings[p]
		from, to := g.moduleID[p.from]+"n", g.moduleID[p.to]+"n"
		// Name the crossings when the plan resolved any, else fall back to the
		// count: an explicit depends_on or a local gives nothing to name.
		if lbl := edgeLabel(c.links); lbl != "" {
			f.line(0, `%s -->|"%s"| %s`, from, lbl, to)
		} else {
			f.line(0, "%s -->|%d| %s", from, c.count, to)
		}
	}

	return f.String()
}

// writeModuleOverview writes one module's subgraph: its counts node when it
// holds resources, then the modules called from it.
func (g *graphIndex) writeModuleOverview(f *flow, module view.GraphNode, depth int) {
	id := g.moduleID[module.ID]
	f.line(depth, `subgraph %s["%s"]`, id, label(module.Label))
	if members := g.resources[module.ID]; len(members) > 0 {
		counts, class := g.summarise(members)
		f.line(depth+1, `%sn("%s")`, id, label(counts))
		f.classify(id+"n", class)
	}
	for _, child := range g.children[module.ID] {
		g.writeModuleOverview(f, g.module(child), depth+1)
	}
	f.line(depth, "end")
}

// summarise counts a module's resources the way the console's module card
// does ("+1 ~2 ±1", or "3 resources · 1 data source") and names the class the
// module is drawn in: for a plan the most consequential action present, for
// state none.
func (g *graphIndex) summarise(members []view.GraphNode) (string, string) {
	if !g.plan {
		managed, data := 0, 0
		for _, member := range members {
			if member.Mode == "data" {
				data++
			} else {
				managed++
			}
		}
		text := fmt.Sprintf("%d %s", managed, plural(managed, "resource"))
		if data > 0 {
			text += fmt.Sprintf(" · %d %s", data, plural(data, "data source"))
		}
		return text, ""
	}

	counts := map[string]int{}
	for _, member := range members {
		counts[member.Action]++
	}
	var parts []string
	for _, action := range view.PlanActions {
		if counts[action] == 0 {
			continue
		}
		if sign := view.ActionSign(action); sign != "" {
			parts = append(parts, sign+strconv.Itoa(counts[action]))
		} else {
			parts = append(parts, fmt.Sprintf("%d %s", counts[action], action))
		}
	}
	if n := counts[view.ActionNoop]; n > 0 {
		parts = append(parts, fmt.Sprintf("%d affected", n))
	}
	class := ""
	for _, action := range severity {
		if counts[action] > 0 {
			class = action
			break
		}
	}
	return strings.Join(parts, " "), class
}
