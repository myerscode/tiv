package view

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"

	tfjson "github.com/hashicorp/terraform-json"
	"github.com/myerscode/tiv/internal/terraform"
)

// StateView is the "show everything" report.
type StateView struct {
	Managed   int            `json:"managed"`
	Data      int            `json:"data"`
	Providers map[string]int `json:"providers"`
	Outputs   []Output       `json:"outputs"`

	// Modules groups the resources by module, root first.
	Modules []ModuleResources `json:"modules"`
}

// ModuleResources is the set of resources within one module. Address, Label,
// and Parent mean what they do on ModuleChanges.
type ModuleResources struct {
	Address   string          `json:"address"`
	Label     string          `json:"label"`
	Parent    string          `json:"parent,omitempty"`
	Resources []StateResource `json:"resources"`
}

// ChildModules counts the declared modules, excluding the root grouping that
// Modules carries for display.
func (sv *StateView) ChildModules() int {
	count := 0
	for _, module := range sv.Modules {
		if module.Address != "" {
			count++
		}
	}
	return count
}

// StateResource is one resource in state with its attribute values.
type StateResource struct {
	Address    string `json:"address"`
	Type       string `json:"type"`
	Name       string `json:"name"`
	Mode       string `json:"mode"`
	Provider   string `json:"provider"`
	Attributes []Attr `json:"attributes"`

	// DependsOn and UsedBy mirror the graph edges touching this resource.
	DependsOn []string `json:"depends_on,omitempty"`
	UsedBy    []string `json:"used_by,omitempty"`
}

// Attr is one attribute value in state. An object or list carries its members
// in Children and has no Value of its own, unless it is sensitive, in which
// case it is masked whole.
type Attr struct {
	Name      string `json:"name"`
	Value     string `json:"value"`
	Sensitive bool   `json:"sensitive"`
	Children  []Attr `json:"children,omitempty"`
}

// Output is a root module output value.
type Output struct {
	Name      string `json:"name"`
	Value     string `json:"value"`
	Sensitive bool   `json:"sensitive"`
}

// BuildState builds the state report view from canonical state JSON.
func BuildState(content []byte, projectPath string) (*Report, error) {
	var state tfjson.State
	if err := json.Unmarshal(content, &state); err != nil {
		return nil, fmt.Errorf("parsing state representation: %w", err)
	}

	sv := &StateView{Providers: map[string]int{}}
	byModule := map[string][]StateResource{}

	if state.Values != nil {
		collectModule(state.Values.RootModule, sv, byModule)

		for name, output := range state.Values.Outputs {
			value := "(sensitive)"
			if !output.Sensitive {
				value = renderValue(output.Value)
			}
			sv.Outputs = append(sv.Outputs, Output{Name: name, Value: value, Sensitive: output.Sensitive})
		}
		sort.Slice(sv.Outputs, func(i, j int) bool { return sv.Outputs[i].Name < sv.Outputs[j].Name })
	}

	sv.Modules = groupResources(byModule)

	report := &Report{
		Kind:             "state",
		ProjectPath:      projectPath,
		TerraformVersion: state.TerraformVersion,
		GeneratedAt:      time.Now(),
		State:            sv,
	}
	report.Graph = buildStateGraph(&state, sv)

	deps, usedBy := dependencyIndex(report.Graph)
	for i := range sv.Modules {
		for j := range sv.Modules[i].Resources {
			resource := &sv.Modules[i].Resources[j]
			resource.DependsOn = deps[resource.Address]
			resource.UsedBy = usedBy[resource.Address]
		}
	}

	return report, nil
}

// collectModule walks a state module tree gathering resources per module.
func collectModule(module *tfjson.StateModule, sv *StateView, byModule map[string][]StateResource) {
	if module == nil {
		return
	}

	for _, r := range module.Resources {
		if r.Mode == tfjson.DataResourceMode {
			sv.Data++
		} else {
			sv.Managed++
		}
		if r.ProviderName != "" {
			sv.Providers[r.ProviderName]++
		}

		moduleAddr := terraform.ModuleOf(r.Address)
		byModule[moduleAddr] = append(byModule[moduleAddr], StateResource{
			Address:    r.Address,
			Type:       r.Type,
			Name:       r.Name,
			Mode:       string(r.Mode),
			Provider:   r.ProviderName,
			Attributes: buildAttributes(r),
		})
	}

	for _, child := range module.ChildModules {
		collectModule(child, sv, byModule)
	}
}
