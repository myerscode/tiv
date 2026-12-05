package view

import (
	"maps"
	"slices"

	tfjson "github.com/hashicorp/terraform-json"
)

// MaskedValue stands in for the value of a sensitive variable.
const MaskedValue = "(sensitive)"

// ConfigView shows how the project is put together, read from the plan's
// configuration block: the module calls, the root variables and the provider
// configurations. It holds references and names, never the constant values a
// module is passed, and it has no locals because plan JSON does not carry them.
type ConfigView struct {
	// Modules lists the module calls in tree order: a call, then the calls it
	// makes in turn. The root module is not listed; its resources are the plan.
	Modules   []ConfigModule   `json:"modules,omitempty"`
	Variables []ConfigVariable `json:"variables,omitempty"`
	Providers []ConfigProvider `json:"providers,omitempty"`
}

// ConfigModule is one module call.
type ConfigModule struct {
	// Address uses the call names only, as module addresses do elsewhere in the
	// report, so a call made with count or for_each is one entry. Depth is how
	// far down the tree it sits: 0 for a call from the root module.
	Address string `json:"address"`
	Depth   int    `json:"depth"`
	Source  string `json:"source"`
	Version string `json:"version,omitempty"`
	// Repeat is "count" or "for_each" when the call is made more than once,
	// otherwise empty.
	Repeat    string         `json:"repeat,omitempty"`
	Inputs    []ConfigInput  `json:"inputs,omitempty"`
	Outputs   []ConfigOutput `json:"outputs,omitempty"`
	Resources int            `json:"resources"`
}

// ConfigInput is an input variable of a module and what the call binds it to.
// References is empty when the call passes a constant.
type ConfigInput struct {
	Name       string   `json:"name"`
	References []string `json:"references,omitempty"`
}

// ConfigOutput is an output a module declares and what it exposes.
type ConfigOutput struct {
	Name       string   `json:"name"`
	References []string `json:"references,omitempty"`
	Sensitive  bool     `json:"sensitive,omitempty"`
}

// ConfigVariable is a root module variable and the value this plan used.
// Value is MaskedValue when the variable is sensitive, and empty when the plan
// recorded no value for it.
type ConfigVariable struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required"`
	Sensitive   bool   `json:"sensitive,omitempty"`
	Value       string `json:"value,omitempty"`
}

// ConfigProvider is a provider configuration and the resources that use it.
type ConfigProvider struct {
	Name          string `json:"name"`
	Alias         string `json:"alias,omitempty"`
	Version       string `json:"version,omitempty"`
	ModuleAddress string `json:"module_address,omitempty"`
	Resources     int    `json:"resources"`
}

// buildConfig reads the configuration view from a plan, or returns nil when
// the plan has no configuration block.
func buildConfig(plan *tfjson.Plan) *ConfigView {
	if plan.Config == nil || plan.Config.RootModule == nil {
		return nil
	}
	root := plan.Config.RootModule
	cv := &ConfigView{}
	byProvider := map[string]int{}
	countProviders(root, byProvider)
	collectConfigModules("", 0, root.ModuleCalls, cv)

	for _, name := range slices.Sorted(maps.Keys(root.Variables)) {
		variable := root.Variables[name]
		if variable == nil {
			continue
		}
		cvar := ConfigVariable{
			Name:        name,
			Description: variable.Description,
			Required:    variable.Default == nil,
			Sensitive:   variable.Sensitive,
		}
		if variable.Sensitive {
			cvar.Value = MaskedValue
		} else if used, ok := plan.Variables[name]; ok && used != nil {
			cvar.Value = renderValue(used.Value)
		}
		cv.Variables = append(cv.Variables, cvar)
	}

	for _, key := range slices.Sorted(maps.Keys(plan.Config.ProviderConfigs)) {
		provider := plan.Config.ProviderConfigs[key]
		if provider == nil {
			continue
		}
		cv.Providers = append(cv.Providers, ConfigProvider{
			Name:          provider.Name,
			Alias:         provider.Alias,
			Version:       provider.VersionConstraint,
			ModuleAddress: provider.ModuleAddress,
			Resources:     byProvider[key],
		})
	}
	return cv
}

// countProviders counts the configured resources each provider configuration
// key is used by, across every module.
func countProviders(module *tfjson.ConfigModule, out map[string]int) {
	for _, resource := range module.Resources {
		out[resource.ProviderConfigKey]++
	}
	for _, call := range module.ModuleCalls {
		if call != nil && call.Module != nil {
			countProviders(call.Module, out)
		}
	}
}

// collectConfigModules appends the module calls in tree order, each followed
// by the calls it makes, with the calls at one level sorted by name.
func collectConfigModules(prefix string, depth int, calls map[string]*tfjson.ModuleCall, cv *ConfigView) {
	for _, name := range slices.Sorted(maps.Keys(calls)) {
		call := calls[name]
		if call == nil {
			continue
		}
		address := joinModule(prefix, "module."+name)
		module := ConfigModule{Address: address, Depth: depth, Source: call.Source, Version: call.VersionConstraint}
		switch {
		case call.CountExpression != nil:
			module.Repeat = "count"
		case call.ForEachExpression != nil:
			module.Repeat = "for_each"
		}
		for _, input := range slices.Sorted(maps.Keys(call.Expressions)) {
			module.Inputs = append(module.Inputs, ConfigInput{Name: input, References: configReferences(call.Expressions[input])})
		}
		if call.Module != nil {
			module.Resources = len(call.Module.Resources)
			for _, output := range slices.Sorted(maps.Keys(call.Module.Outputs)) {
				if out := call.Module.Outputs[output]; out != nil {
					module.Outputs = append(module.Outputs, ConfigOutput{Name: output, References: configReferences(out.Expression), Sensitive: out.Sensitive})
				}
			}
		}
		cv.Modules = append(cv.Modules, module)
		if call.Module != nil {
			collectConfigModules(address, depth+1, call.Module.ModuleCalls, cv)
		}
	}
}

// configReferences is expressionReferences with nil for none, so a view that
// is saved and reopened compares equal to the one it came from.
func configReferences(expr *tfjson.Expression) []string {
	if refs := expressionReferences(expr); len(refs) > 0 {
		return refs
	}
	return nil
}
