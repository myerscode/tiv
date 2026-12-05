package summary

import (
	"encoding/json"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-config-inspect/tfconfig"
	tfjson "github.com/hashicorp/terraform-json"
	"github.com/myerscode/tiv/internal/terraform"
	"github.com/myerscode/tiv/internal/view"
)

// BuildState summarizes canonical state representation JSON.
func BuildState(content []byte) (*StateInfo, error) {
	var state tfjson.State
	if err := json.Unmarshal(content, &state); err != nil {
		return nil, fmt.Errorf("parsing state representation: %w", err)
	}

	info := &StateInfo{
		FormatVersion:    state.FormatVersion,
		TerraformVersion: state.TerraformVersion,
		ByType:           map[string]int{},
		ByProvider:       map[string]int{},
		Modules:          []string{},
		Outputs:          []string{},
		Resources:        []ResourceInfo{},
	}

	if state.Values == nil {
		return info, nil
	}

	for name := range state.Values.Outputs {
		info.Outputs = append(info.Outputs, name)
	}
	sort.Strings(info.Outputs)

	modules := map[string]bool{}
	collectStateModule(state.Values.RootModule, info, modules)

	info.Modules = sortedKeys(modules)
	sort.Slice(info.Resources, func(i, j int) bool {
		return info.Resources[i].Address < info.Resources[j].Address
	})

	return info, nil
}

// collectStateModule walks a state module tree, gathering resources and
// module addresses. Module addresses are also derived from resource address
// prefixes, since flattened states keep them there.
func collectStateModule(module *tfjson.StateModule, info *StateInfo, modules map[string]bool) {
	if module == nil {
		return
	}

	if module.Address != "" {
		modules[module.Address] = true
	}

	for _, r := range module.Resources {
		if prefix := terraform.ModuleOf(r.Address); prefix != "" {
			modules[prefix] = true
		}

		info.ResourceCount++
		if r.Mode == tfjson.DataResourceMode {
			info.DataCount++
		} else {
			info.ManagedCount++
		}
		info.ByType[r.Type]++
		if r.ProviderName != "" {
			info.ByProvider[r.ProviderName]++
		}

		info.Resources = append(info.Resources, ResourceInfo{
			Address:  r.Address,
			Mode:     string(r.Mode),
			Type:     r.Type,
			Name:     r.Name,
			Provider: r.ProviderName,
		})
	}

	for _, child := range module.ChildModules {
		collectStateModule(child, info, modules)
	}
}

// BuildPlan summarizes canonical plan representation JSON.
func BuildPlan(content []byte) (*PlanInfo, error) {
	var plan tfjson.Plan
	if err := json.Unmarshal(content, &plan); err != nil {
		return nil, fmt.Errorf("parsing plan representation: %w", err)
	}

	// Complete arrived in Terraform 1.8 and is absent from older plans, which
	// were always complete. Errored is newer still and not in the library's
	// struct, so it is read on its own.
	info := &PlanInfo{
		FormatVersion:    plan.FormatVersion,
		TerraformVersion: plan.TerraformVersion,
		ByAction:         map[string][]string{},
		Drifted:          []string{},
		Moved:            []MoveInfo{},
		Affected:         []AffectedInfo{},
		OutputsByAction:  map[string][]string{},
		Complete:         plan.Complete == nil || *plan.Complete,
	}
	var flags struct {
		Errored bool `json:"errored"`
	}
	_ = json.Unmarshal(content, &flags) // already known to parse as a plan
	info.Errored = flags.Errored

	for _, rc := range plan.ResourceChanges {
		if rc.Change == nil {
			continue
		}
		info.Total++

		key := view.ActionOf(rc.Change.Actions)
		switch key {
		case "replace":
			info.Replace++
		case "create":
			info.Add++
		case "update":
			info.Change++
		case "delete":
			info.Destroy++
		case "read":
			info.Read++
		default:
			info.Unchanged++
		}
		info.ByAction[key] = append(info.ByAction[key], rc.Address)
		if rc.PreviousAddress != "" {
			info.Moved = append(info.Moved, MoveInfo{From: rc.PreviousAddress, To: rc.Address})
		}
	}
	for _, rc := range plan.ResourceDrift {
		if rc.Change != nil {
			info.Drifted = append(info.Drifted, rc.Address)
		}
	}
	for name, change := range plan.OutputChanges {
		if change != nil {
			key := view.ActionOf(change.Actions)
			info.OutputsByAction[key] = append(info.OutputsByAction[key], name)
		}
	}

	for _, addresses := range info.ByAction {
		sort.Strings(addresses)
	}
	for _, names := range info.OutputsByAction {
		sort.Strings(names)
	}
	// The view already resolves references between resources, so the blast
	// radius is read from it rather than worked out a second time.
	report, err := view.BuildPlan(content, "")
	if err != nil {
		return nil, err
	}
	for _, module := range report.Plan.Affected {
		for _, rc := range module.Changes {
			info.Affected = append(info.Affected, AffectedInfo{Address: rc.Address, Uses: rc.DependsOn})
		}
	}
	sort.Slice(info.Affected, func(i, j int) bool { return info.Affected[i].Address < info.Affected[j].Address })
	sort.Strings(info.Drifted)
	sort.Slice(info.Moved, func(i, j int) bool { return info.Moved[i].To < info.Moved[j].To })

	return info, nil
}

// BuildHCL summarizes an inspected HCL module.
func BuildHCL(module *tfconfig.Module) *HCLInfo {
	info := &HCLInfo{
		Path:              module.Path,
		ByType:            map[string]int{},
		RequiredCore:      module.RequiredCore,
		RequiredProviders: map[string]ProviderRequirement{},
		ModuleCalls:       []ModuleCallInfo{},
		Variables:         []VariableInfo{},
		Outputs:           []string{},
		Resources:         []ResourceInfo{},
	}

	for name, req := range module.RequiredProviders {
		info.RequiredProviders[name] = ProviderRequirement{
			Source:             req.Source,
			VersionConstraints: req.VersionConstraints,
		}
	}

	addResource := func(r *tfconfig.Resource, mode string) {
		address := r.Type + "." + r.Name
		if mode == "data" {
			address = "data." + address
		}
		info.ByType[r.Type]++
		info.Resources = append(info.Resources, ResourceInfo{
			Address:  address,
			Mode:     mode,
			Type:     r.Type,
			Name:     r.Name,
			Provider: r.Provider.Name,
		})
	}

	for _, r := range module.ManagedResources {
		info.ManagedCount++
		addResource(r, "managed")
	}
	for _, r := range module.DataResources {
		info.DataCount++
		addResource(r, "data")
	}
	sort.Slice(info.Resources, func(i, j int) bool {
		return info.Resources[i].Address < info.Resources[j].Address
	})

	for _, call := range module.ModuleCalls {
		info.ModuleCalls = append(info.ModuleCalls, ModuleCallInfo{
			Name:    call.Name,
			Source:  call.Source,
			Version: call.Version,
		})
	}
	sort.Slice(info.ModuleCalls, func(i, j int) bool {
		return info.ModuleCalls[i].Name < info.ModuleCalls[j].Name
	})

	for _, v := range module.Variables {
		info.Variables = append(info.Variables, VariableInfo{
			Name:        v.Name,
			Type:        v.Type,
			Description: v.Description,
			Required:    v.Required,
			Sensitive:   v.Sensitive,
		})
	}
	sort.Slice(info.Variables, func(i, j int) bool {
		return info.Variables[i].Name < info.Variables[j].Name
	})

	for name := range module.Outputs {
		info.Outputs = append(info.Outputs, name)
	}
	sort.Strings(info.Outputs)

	return info
}
