package view

import (
	"sort"

	"github.com/myerscode/tiv/internal/terraform"
)

// dependencyIndex inverts graph edges into per-resource "depends on" and
// "used by" address lists.
func dependencyIndex(graph *Graph) (deps, usedBy map[string][]string) {
	deps = map[string][]string{}
	usedBy = map[string][]string{}
	for _, edge := range graph.Edges {
		deps[edge.From] = append(deps[edge.From], edge.To)
		usedBy[edge.To] = append(usedBy[edge.To], edge.From)
	}
	for _, index := range []map[string][]string{deps, usedBy} {
		for _, addresses := range index {
			sort.Strings(addresses)
		}
	}
	return deps, usedBy
}

// groupChanges orders grouped changes: root module first, then modules
// alphabetically, changes by address within each.
func groupChanges(byModule map[string][]ResourceChange) []ModuleChanges {
	modules := make([]ModuleChanges, 0, len(byModule))
	for address, changes := range byModule {
		sort.Slice(changes, func(i, j int) bool { return changes[i].Address < changes[j].Address })
		modules = append(modules, ModuleChanges{
			Address: address,
			Label:   moduleLabel(address),
			Parent:  terraform.ParentModule(address),
			Changes: changes,
		})
	}
	sort.Slice(modules, func(i, j int) bool { return moduleLess(modules[i].Address, modules[j].Address) })
	return modules
}

// groupResources orders grouped state resources the same way.
func groupResources(byModule map[string][]StateResource) []ModuleResources {
	modules := make([]ModuleResources, 0, len(byModule))
	for address, resources := range byModule {
		sort.Slice(resources, func(i, j int) bool { return resources[i].Address < resources[j].Address })
		modules = append(modules, ModuleResources{
			Address:   address,
			Label:     moduleLabel(address),
			Parent:    terraform.ParentModule(address),
			Resources: resources,
		})
	}
	sort.Slice(modules, func(i, j int) bool { return moduleLess(modules[i].Address, modules[j].Address) })
	return modules
}

// moduleLess orders module addresses with the root module ("") first.
func moduleLess(a, b string) bool {
	if a == "" || b == "" {
		return a == "" && b != ""
	}
	return a < b
}

// RootLabel is the display name of the root module, whose address is empty.
const RootLabel = "root"

// moduleLabel is the display name for a module address: the root's name, or
// the address relative to the module enclosing it.
func moduleLabel(address string) string {
	if address == "" {
		return RootLabel
	}
	return terraform.ShortAddress(address, terraform.ParentModule(address))
}
