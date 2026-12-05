package view

import (
	"sort"
	"strings"

	tfjson "github.com/hashicorp/terraform-json"
	"github.com/myerscode/tiv/internal/terraform"
)

// consumerName is the near end of an edge's label: the input variable a
// cross-module reference enters through, so both sides read as the module's
// interface, otherwise the attribute the reference sits in.
func consumerName(attr, ref string) string {
	if name, ok := strings.CutPrefix(ref, "var."); ok {
		return terraform.BaseName(terraform.SplitAddress(name)[0])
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

	parts := terraform.SplitAddress(ref)
	switch parts[0] {
	case "var":
		// Follow the variable to what the parent bound it to.
		if len(parts) < 2 || scope.varBindings == nil {
			return nil
		}
		binding, ok := scope.varBindings[terraform.BaseName(parts[1])]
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
		// Scopes are keyed by the call, whichever instance the reference names.
		childAddr := joinModule(moduleAddr, "module."+terraform.BaseName(parts[1]))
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
	parts := terraform.SplitAddress(ref)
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
	parts := terraform.SplitAddress(ref)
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
