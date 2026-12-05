package terraform

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-config-inspect/tfconfig"
)

// InspectHCL loads the Terraform HCL configuration in dir and returns the
// full module inspection: resources, data sources, module calls, variables,
// outputs, and provider requirements.
func InspectHCL(dir string) (*tfconfig.Module, error) {
	module, diags := tfconfig.LoadModule(dir)
	if diags.HasErrors() {
		return nil, fmt.Errorf("loading terraform module: %s", diags.Error())
	}
	return module, nil
}

// ScanHCL parses the Terraform HCL configuration in dir and returns it in
// the canonical state representation format. Resources carry configuration
// metadata (source file and position) rather than real values, since
// nothing has been applied. Calls to local modules (a ./ or ../ source) are
// followed, so their resources appear under the module's address; a count or
// for_each on a resource or call is not expanded, as its value is unknown.
func ScanHCL(dir string) ([]byte, error) {
	resources, err := scanModule(dir, dir, "", 0)
	if err != nil {
		return nil, err
	}
	if len(resources) == 0 {
		return nil, fmt.Errorf("no resources found in HCL configuration in %s", dir)
	}

	rep := map[string]any{
		"format_version": "1.0",
		"values": map[string]any{
			"root_module": map[string]any{
				"resources": resources,
			},
		},
	}

	out, err := json.Marshal(rep)
	if err != nil {
		return nil, fmt.Errorf("encoding state representation: %w", err)
	}
	return out, nil
}

// hclResource is a resource in the state representation format.
type hclResource struct {
	Address      string         `json:"address"`
	Mode         string         `json:"mode"`
	Type         string         `json:"type"`
	Name         string         `json:"name"`
	ProviderName string         `json:"provider_name"`
	Values       map[string]any `json:"values"`
}

// maxModuleDepth stops a module that calls itself, directly or not.
const maxModuleDepth = 16

// scanModule collects the resources declared in the module at dir and in the
// local modules it calls, addressed under prefix. root is the directory
// positions are shown relative to.
func scanModule(root, dir, prefix string, depth int) ([]hclResource, error) {
	if depth > maxModuleDepth {
		return nil, fmt.Errorf("module calls nest deeper than %d levels at %s", maxModuleDepth, dir)
	}
	module, diags := tfconfig.LoadModule(dir)
	if diags.HasErrors() {
		return nil, fmt.Errorf("loading terraform module: %s", diags.Error())
	}

	var resources []hclResource
	add := func(r *tfconfig.Resource, mode, address string) {
		if prefix != "" {
			address = prefix + "." + address
		}
		resources = append(resources, hclResource{
			Address:      address,
			Mode:         mode,
			Type:         r.Type,
			Name:         r.Name,
			ProviderName: inferProvider(r.Type),
			Values: map[string]any{
				"source": "HCL",
				"pos":    position(root, r.Pos),
			},
		})
	}
	for _, r := range module.ManagedResources {
		add(r, "managed", r.Type+"."+r.Name)
	}
	for _, r := range module.DataResources {
		add(r, "data", "data."+r.Type+"."+r.Name)
	}

	for _, call := range module.ModuleCalls {
		if !strings.HasPrefix(call.Source, "./") && !strings.HasPrefix(call.Source, "../") {
			continue // a registry or remote module is not on disk until init
		}
		child := "module." + call.Name
		if prefix != "" {
			child = prefix + "." + child
		}
		nested, err := scanModule(root, filepath.Join(dir, call.Source), child, depth+1)
		if err != nil {
			return nil, err
		}
		resources = append(resources, nested...)
	}

	// Stable order: maps in the module make declaration order unreliable.
	slices.SortFunc(resources, func(a, b hclResource) int { return strings.Compare(a.Address, b.Address) })
	return resources, nil
}

// position formats a source position relative to dir, so the report does not
// carry the absolute path of the user's home directory.
func position(dir string, pos tfconfig.SourcePos) string {
	name := pos.Filename
	if rel, err := filepath.Rel(dir, name); err == nil {
		name = rel
	}
	return fmt.Sprintf("%s:%d", name, pos.Line)
}

// knownProviders maps resource type prefixes to registry source addresses.
var knownProviders = map[string]string{
	"aws":        "registry.terraform.io/hashicorp/aws",
	"azurerm":    "registry.terraform.io/hashicorp/azurerm",
	"google":     "registry.terraform.io/hashicorp/google",
	"kubernetes": "registry.terraform.io/hashicorp/kubernetes",
	"helm":       "registry.terraform.io/hashicorp/helm",
	"local":      "registry.terraform.io/hashicorp/local",
	"null":       "registry.terraform.io/hashicorp/null",
	"random":     "registry.terraform.io/hashicorp/random",
	"tls":        "registry.terraform.io/hashicorp/tls",
}

// inferProvider infers the provider from a resource type prefix. Unknown
// prefixes are returned as-is rather than guessing a registry address.
func inferProvider(resourceType string) string {
	prefix, _, _ := strings.Cut(resourceType, "_")
	if prefix == "" {
		return "unknown"
	}
	if source, ok := knownProviders[prefix]; ok {
		return source
	}
	return prefix
}
