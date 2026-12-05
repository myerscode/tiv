// Package summary builds an overview of a Terraform project from state,
// an optional plan, and HCL configuration. Structs carry more fields than
// the text renderer prints. The JSON output exposes them all.
package summary

import (
	"time"
)

// Summary is the full project overview. Sections are nil when their source
// was unavailable, with the accompanying note explaining why.
type Summary struct {
	State     *StateInfo `json:"state"`
	StateNote string     `json:"state_note,omitempty"`
	Plan      *PlanInfo  `json:"plan"`
	PlanNote  string     `json:"plan_note,omitempty"`
	HCL       *HCLInfo   `json:"hcl"`
	HCLNote   string     `json:"hcl_note,omitempty"`
}

// ResourceInfo is a single resource seen in state or configuration.
type ResourceInfo struct {
	Address  string `json:"address"`
	Mode     string `json:"mode"`
	Type     string `json:"type"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
}

// StateInfo summarizes Terraform state.
type StateInfo struct {
	// Source describes where the state came from, e.g. "local file" or
	// "backend (s3)".
	Source       string     `json:"source"`
	Path         string     `json:"path,omitempty"`
	LastModified *time.Time `json:"last_modified,omitempty"`

	// Backend details, known when the working directory has an
	// initialized backend recorded by terraform init.
	BackendType     string         `json:"backend_type,omitempty"`
	BackendLocation string         `json:"backend_location,omitempty"`
	BackendConfig   map[string]any `json:"backend_config,omitempty"`

	FormatVersion    string `json:"format_version"`
	TerraformVersion string `json:"terraform_version,omitempty"`
	// Serial and Lineage are only known when the source was a raw
	// terraform.tfstate file.
	Serial  uint64 `json:"serial,omitempty"`
	Lineage string `json:"lineage,omitempty"`

	ResourceCount int `json:"resource_count"`
	ManagedCount  int `json:"managed_count"`
	DataCount     int `json:"data_count"`

	ByType     map[string]int `json:"by_type"`
	ByProvider map[string]int `json:"by_provider"`
	Modules    []string       `json:"modules"`
	Outputs    []string       `json:"outputs"`
	Resources  []ResourceInfo `json:"resources"`
}

// PlanInfo summarizes a Terraform plan.
type PlanInfo struct {
	// Source describes where the plan came from, e.g. "generated
	// (terraform plan)" or a file path.
	Source           string `json:"source"`
	FormatVersion    string `json:"format_version"`
	TerraformVersion string `json:"terraform_version,omitempty"`

	Total     int `json:"total"`
	Add       int `json:"add"`
	Change    int `json:"change"`
	Destroy   int `json:"destroy"`
	Replace   int `json:"replace"`
	Read      int `json:"read"`
	Unchanged int `json:"unchanged"`

	// ByAction maps an action (create, update, delete, replace, read,
	// no-op) to the affected resource addresses.
	ByAction map[string][]string `json:"by_action"`

	// Drifted lists the resources refreshing found changed outside Terraform,
	// Moved the ones a moved block renamed, and OutputsByAction the root
	// outputs by what the plan does to them, no-op included. Affected lists the
	// resources the plan leaves alone that use a resource it changes. A script
	// watching a plan cares about all of them, whatever the resource counts say.
	Drifted         []string            `json:"drifted"`
	Moved           []MoveInfo          `json:"moved"`
	Affected        []AffectedInfo      `json:"affected"`
	OutputsByAction map[string][]string `json:"outputs_by_action"`

	// Complete is false when the plan was made with -target or -exclude and so
	// covers only part of the configuration; Errored is true when planning
	// stopped on an error. Either way the counts are not the whole story.
	Complete bool `json:"complete"`
	Errored  bool `json:"errored"`
}

// MoveInfo is a resource a moved block renamed.
type MoveInfo struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// AffectedInfo is a resource the plan leaves alone that uses resources the
// plan changes.
type AffectedInfo struct {
	Address string   `json:"address"`
	Uses    []string `json:"uses"`
}

// ProviderRequirement is a provider required by the HCL configuration.
type ProviderRequirement struct {
	Source             string   `json:"source,omitempty"`
	VersionConstraints []string `json:"version_constraints,omitempty"`
}

// ModuleCallInfo is a module call in the HCL configuration.
type ModuleCallInfo struct {
	Name    string `json:"name"`
	Source  string `json:"source"`
	Version string `json:"version,omitempty"`
}

// VariableInfo is an input variable declared in the HCL configuration.
type VariableInfo struct {
	Name        string `json:"name"`
	Type        string `json:"type,omitempty"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required"`
	Sensitive   bool   `json:"sensitive"`
}

// HCLInfo summarizes the Terraform configuration on disk.
type HCLInfo struct {
	Path string `json:"path"`

	ManagedCount int `json:"managed_count"`
	DataCount    int `json:"data_count"`

	ByType            map[string]int                 `json:"by_type"`
	RequiredCore      []string                       `json:"required_core,omitempty"`
	RequiredProviders map[string]ProviderRequirement `json:"required_providers"`
	ModuleCalls       []ModuleCallInfo               `json:"module_calls"`
	Variables         []VariableInfo                 `json:"variables"`
	Outputs           []string                       `json:"outputs"`
	Resources         []ResourceInfo                 `json:"resources"`
}
