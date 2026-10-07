// Package summary builds an overview of a Terraform project from state,
// an optional plan, and HCL configuration. Structs carry more fields than
// the text renderer prints. The JSON output exposes them all.
package summary

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-config-inspect/tfconfig"
	tfjson "github.com/hashicorp/terraform-json"
	"github.com/myerscode/tiv/internal/ui"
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
	// outputs by what the plan does to them, no-op included. A script watching
	// a plan cares about all three, whatever the resource counts say.
	Drifted         []string            `json:"drifted"`
	Moved           []MoveInfo          `json:"moved"`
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
		if prefix := moduleFromAddress(r.Address); prefix != "" {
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

// moduleFromAddress returns the module prefix of a resource address, e.g.
// "module.a.module.b" from "module.a.module.b.aws_x.y", or "" for root.
func moduleFromAddress(address string) string {
	parts := strings.Split(address, ".")
	i := 0
	for i+1 < len(parts) && parts[i] == "module" {
		i += 2
	}
	if i == 0 {
		return ""
	}
	return strings.Join(parts[:i], ".")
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

		key := actionKey(rc.Change.Actions)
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
			key := actionKey(change.Actions)
			info.OutputsByAction[key] = append(info.OutputsByAction[key], name)
		}
	}

	for _, addresses := range info.ByAction {
		sort.Strings(addresses)
	}
	for _, names := range info.OutputsByAction {
		sort.Strings(names)
	}
	sort.Strings(info.Drifted)
	sort.Slice(info.Moved, func(i, j int) bool { return info.Moved[i].To < info.Moved[j].To })

	return info, nil
}

// actionKey names a change's action the way the plan report does: one word,
// replace for a delete-and-create pair, no-op when nothing happens.
func actionKey(actions tfjson.Actions) string {
	switch {
	case actions.Replace():
		return "replace"
	case actions.Create():
		return "create"
	case actions.Update():
		return "update"
	case actions.Delete():
		return "delete"
	case actions.Read():
		return "read"
	default:
		return "no-op"
	}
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

// Section is one part of the summary the way its renderers show it: a title
// over labelled lines, or over the note that says why the source was
// unavailable. The text renderer prints it to the terminal and the Markdown
// renderer writes it as a table, so what the summary says is decided once,
// here.
type Section struct {
	Title string
	// Note is set, and Lines empty, when the section's source was unavailable.
	Note  string
	Lines []Line
}

// Line is one labelled fact in a section, such as "Resources" and "33, 4 data
// sources". Warn marks the plan's warning that it is not the whole story,
// which renderers set apart from the facts.
type Line struct {
	Label string
	Value string
	Warn  bool
}

// Sections lays the summary out as its renderers show it: state, plan and
// configuration in that order, each with the lines its source supports.
func (s *Summary) Sections() []Section {
	return []Section{s.stateSection(), s.planSection(), s.hclSection()}
}

func (s *Summary) stateSection() Section {
	section := Section{Title: "State"}
	st := s.State
	if st == nil {
		section.Note = s.StateNote
		return section
	}
	add := section.add

	source := st.Source
	if st.Path != "" {
		source = fmt.Sprintf("%s (%s)", st.Source, st.Path)
	}
	add("Source", source)
	if st.BackendLocation != "" {
		add("Location", st.BackendLocation)
	}
	if st.LastModified != nil {
		add("Updated", st.LastModified.Format("2006-01-02 15:04:05"))
	}
	if st.TerraformVersion != "" {
		add("Terraform", st.TerraformVersion)
	}
	if st.Serial > 0 {
		add("Serial", strconv.FormatUint(st.Serial, 10))
	}
	resources := strconv.Itoa(st.ManagedCount)
	if st.DataCount > 0 {
		resources += fmt.Sprintf(", %d %s", st.DataCount, ui.Plural(st.DataCount, "data source"))
	}
	add("Resources", resources)
	if len(st.ByProvider) > 0 {
		add("Providers", formatCounts(st.ByProvider))
	}
	if len(st.Modules) > 0 {
		add("Modules", strings.Join(st.Modules, ", "))
	}
	if len(st.Outputs) > 0 {
		add("Outputs", fmt.Sprintf("%d (%s)", len(st.Outputs), strings.Join(st.Outputs, ", ")))
	}
	return section
}

func (s *Summary) planSection() Section {
	section := Section{Title: "Plan"}
	p := s.Plan
	if p == nil {
		section.Note = s.PlanNote
		return section
	}
	add := section.add

	// A plan that is not the whole story says so before its numbers.
	switch {
	case p.Errored:
		section.Lines = append(section.Lines, Line{Label: "Warning", Warn: true,
			Value: "planning stopped on an error; this plan is incomplete and cannot be applied"})
	case !p.Complete:
		section.Lines = append(section.Lines, Line{Label: "Warning", Warn: true,
			Value: "partial plan (-target or -exclude); it covers part of the configuration"})
	}
	add("Source", p.Source)
	changes := fmt.Sprintf("%d to add, %d to change, %d to destroy", p.Add, p.Change, p.Destroy)
	if p.Replace > 0 {
		changes += fmt.Sprintf(", %d to replace", p.Replace)
	}
	// A read is an action, not a no-op.
	if p.Read > 0 {
		changes += fmt.Sprintf(", %d to read", p.Read)
	}
	if p.Unchanged > 0 {
		changes += fmt.Sprintf(" (%d unchanged)", p.Unchanged)
	}
	add("Changes", changes)
	if len(p.Drifted) > 0 {
		add("Drifted", fmt.Sprintf("%d changed outside Terraform — %s", len(p.Drifted), strings.Join(p.Drifted, ", ")))
	}
	if len(p.Moved) > 0 {
		moves := make([]string, 0, len(p.Moved))
		for _, move := range p.Moved {
			moves = append(moves, move.From+" → "+move.To)
		}
		add("Moved", fmt.Sprintf("%d — %s", len(moves), strings.Join(moves, ", ")))
	}
	if outputs := formatOutputChanges(p.OutputsByAction); outputs != "" {
		add("Outputs", outputs)
	}
	return section
}

func (s *Summary) hclSection() Section {
	section := Section{Title: "Configuration (HCL)"}
	h := s.HCL
	if h == nil {
		section.Note = s.HCLNote
		return section
	}
	add := section.add

	add("Path", h.Path)
	if len(h.RequiredCore) > 0 {
		add("Terraform", "required "+strings.Join(h.RequiredCore, ", "))
	}
	resources := strconv.Itoa(h.ManagedCount)
	if h.DataCount > 0 {
		resources += fmt.Sprintf(", %d %s", h.DataCount, ui.Plural(h.DataCount, "data source"))
	}
	add("Resources", resources)
	if len(h.ByType) > 0 {
		add("Types", formatCounts(h.ByType))
	}
	if len(h.RequiredProviders) > 0 {
		add("Providers", formatProviders(h.RequiredProviders))
	}
	if len(h.ModuleCalls) > 0 {
		calls := make([]string, 0, len(h.ModuleCalls))
		for _, call := range h.ModuleCalls {
			calls = append(calls, fmt.Sprintf("%s (%s)", call.Name, call.Source))
		}
		add("Modules", fmt.Sprintf("%d called — %s", len(calls), strings.Join(calls, ", ")))
	}
	if len(h.Variables) > 0 {
		required := 0
		for _, v := range h.Variables {
			if v.Required {
				required++
			}
		}
		add("Variables", fmt.Sprintf("%d (%d required)", len(h.Variables), required))
	}
	if len(h.Outputs) > 0 {
		add("Outputs", strconv.Itoa(len(h.Outputs)))
	}
	return section
}

// add appends one labelled line.
func (s *Section) add(label, value string) {
	s.Lines = append(s.Lines, Line{Label: label, Value: value})
}

// Render prints the summary as human-readable text.
func (s *Summary) Render() {
	warn := ui.Style.Unknown
	if s.Plan != nil && s.Plan.Errored {
		warn = ui.Style.Removed
	}
	for _, section := range s.Sections() {
		ui.Header("%s", section.Title)
		if section.Note != "" {
			ui.Println("%s", ui.Style.Muted.Render(section.Note))
			continue
		}
		for _, line := range section.Lines {
			ui.Label("%s:", line.Label)
			if line.Warn {
				ui.Println("%s", warn.Render(line.Value))
			} else {
				ui.Println("%s", line.Value)
			}
		}
	}
}

// formatOutputChanges renders what a plan does to its outputs in the words the
// Changes line uses: "1 to add, 2 to change (4 unchanged)", naming the changed
// ones. It is "" when the plan records no outputs at all.
func formatOutputChanges(byAction map[string][]string) string {
	var parts, names []string
	for _, action := range []struct{ key, verb string }{
		{"create", "add"}, {"update", "change"}, {"delete", "destroy"}, {"replace", "replace"},
	} {
		if outputs := byAction[action.key]; len(outputs) > 0 {
			parts = append(parts, fmt.Sprintf("%d to %s", len(outputs), action.verb))
			names = append(names, outputs...)
		}
	}
	text := strings.Join(parts, ", ")
	if len(names) > 0 {
		sort.Strings(names)
		text += " — " + strings.Join(names, ", ")
	}
	if unchanged := len(byAction["no-op"]); unchanged > 0 {
		if text == "" {
			return fmt.Sprintf("%d unchanged", unchanged)
		}
		text += fmt.Sprintf(" (%d unchanged)", unchanged)
	}
	return text
}

// formatCounts renders a count map as "aws (11), random (1)", sorted by
// count descending then name.
func formatCounts(counts map[string]int) string {
	type entry struct {
		name  string
		count int
	}
	entries := make([]entry, 0, len(counts))
	for name, count := range counts {
		entries = append(entries, entry{name, count})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].count != entries[j].count {
			return entries[i].count > entries[j].count
		}
		return entries[i].name < entries[j].name
	})

	parts := make([]string, len(entries))
	for i, e := range entries {
		parts[i] = fmt.Sprintf("%s (%d)", e.name, e.count)
	}
	return strings.Join(parts, ", ")
}

// formatProviders renders provider requirements as
// "aws (hashicorp/aws >= 5.0), random (hashicorp/random)".
func formatProviders(providers map[string]ProviderRequirement) string {
	keys := make([]string, 0, len(providers))
	for name := range providers {
		keys = append(keys, name)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, name := range keys {
		req := providers[name]
		detail := req.Source
		if len(req.VersionConstraints) > 0 {
			if detail != "" {
				detail += " "
			}
			detail += strings.Join(req.VersionConstraints, ", ")
		}
		if detail == "" {
			parts = append(parts, name)
		} else {
			parts = append(parts, fmt.Sprintf("%s (%s)", name, detail))
		}
	}
	return strings.Join(parts, ", ")
}

func sortedKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
