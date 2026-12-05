package terraform

import (
	"encoding/json"
	"fmt"
	"path/filepath"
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
// nothing has been applied.
func ScanHCL(dir string) ([]byte, error) {
	module, diags := tfconfig.LoadModule(dir)
	if diags.HasErrors() {
		return nil, fmt.Errorf("loading terraform module: %s", diags.Error())
	}

	type repResource struct {
		Address      string         `json:"address"`
		Mode         string         `json:"mode"`
		Type         string         `json:"type"`
		Name         string         `json:"name"`
		ProviderName string         `json:"provider_name"`
		Values       map[string]any `json:"values"`
	}

	resources := make([]repResource, 0)

	for _, r := range module.ManagedResources {
		resources = append(resources, repResource{
			Address:      r.Type + "." + r.Name,
			Mode:         "managed",
			Type:         r.Type,
			Name:         r.Name,
			ProviderName: inferProvider(r.Type),
			Values: map[string]any{
				"source": "HCL",
				"pos":    position(dir, r.Pos),
			},
		})
	}

	for _, r := range module.DataResources {
		resources = append(resources, repResource{
			Address:      "data." + r.Type + "." + r.Name,
			Mode:         "data",
			Type:         r.Type,
			Name:         r.Name,
			ProviderName: inferProvider(r.Type),
			Values: map[string]any{
				"source": "HCL",
				"pos":    position(dir, r.Pos),
			},
		})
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
