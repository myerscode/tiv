package view

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	tfjson "github.com/hashicorp/terraform-json"
	"github.com/myerscode/tiv/internal/terraform"
)

// PlanView is the "what will change" report.
type PlanView struct {
	Add       int `json:"add"`
	Change    int `json:"change"`
	Destroy   int `json:"destroy"`
	Replace   int `json:"replace"`
	Read      int `json:"read"`
	Unchanged int `json:"unchanged"`

	// Drifted counts the resources Terraform found changed outside itself when
	// it refreshed, and Drift lists them by module, each with the diff from
	// what state recorded to what exists now. A resource can drift and be
	// planned too: it is listed here and in Modules, where its change is
	// flagged Drifted.
	Drifted int             `json:"drifted"`
	Drift   []ModuleChanges `json:"drift,omitempty"`

	// Outputs lists the root outputs the plan changes, by name;
	// UnchangedOutputs counts the ones it leaves alone.
	Outputs          []OutputChange `json:"outputs"`
	UnchangedOutputs int            `json:"unchanged_outputs,omitempty"`

	// Moves lists the resources a moved block renamed, old address to new. A
	// move is usually all that happens to the resource, so it is listed here
	// as well as marked on the change.
	Moves []Move `json:"moves,omitempty"`

	// Complete is false when the plan was made with -target or -exclude and so
	// covers only part of the configuration; Errored is true when planning
	// stopped on an error. Either way the plan is not the whole story.
	Complete bool `json:"complete"`
	Errored  bool `json:"errored"`

	// Modules groups the changes by module, root first.
	Modules []ModuleChanges `json:"modules"`

	// Untouched groups the resources the plan leaves alone, in the same shape
	// as Modules and counted by Unchanged. They are kept apart so the change
	// list and the dependency graph stay about what changes; a reader who wants
	// the wider picture asks for them.
	//
	// It stays out of the JSON because only the terminal console reads it, and
	// every attribute of every untouched resource would more than double the
	// browser report's payload for data that page never touches.
	Untouched []ModuleChanges `json:"-"`

	// Affected lists, by module, the untouched resources that depend on one
	// the plan changes: the blast radius a reviewer cannot see in the change
	// list. Each is flagged Affected, keeps its no-op action, and names what
	// it uses in DependsOn. Their values are left out (Rows is empty); the
	// copies in Untouched keep them for the console.
	Affected []ModuleChanges `json:"affected,omitempty"`

	// Config is how the project is put together, read from the plan's
	// configuration block, and nil when the plan has none.
	Config *ConfigView `json:"config,omitempty"`
}

// ModuleChanges is the set of planned changes within one module.
type ModuleChanges struct {
	// Address is the module address, "" for the root module.
	Address string `json:"address"`
	// Label is the display name: RootLabel for the root module, otherwise the
	// address with Parent trimmed, so a nested module reads as the call that
	// made it ("module.network") and Parent says where.
	Label string `json:"label"`
	// Parent is the address of the enclosing module, "" for the root module
	// and for modules called from it.
	Parent  string           `json:"parent,omitempty"`
	Changes []ResourceChange `json:"changes"`

	// Wiring is what the module is passed and what it declares, read from the
	// plan's configuration. A state file records neither, so a state report has
	// no equivalent. It stays out of the JSON for the same reason as Untouched:
	// only the terminal console reads it.
	Wiring ModuleWiring `json:"-"`
}

// ResourceChange is one planned resource change with its attribute diff.
type ResourceChange struct {
	Address     string `json:"address"`
	Type        string `json:"type"`
	Name        string `json:"name"`
	Mode        string `json:"mode"`
	Provider    string `json:"provider"`
	Action      string `json:"action"`       // create, update, delete, replace, read, drift
	ActionLabel string `json:"action_label"` // e.g. "replace (delete then create)"

	// Reason says why terraform chose the action when it recorded one, in
	// plain words: "cannot be updated in place", "no longer in configuration".
	Reason string `json:"reason,omitempty"`
	// MovedFrom is the address the resource had before a moved block renamed
	// it. ImportID is the ID an import block brings it in under, when the plan
	// imports it rather than creating it. Drifted marks a planned change to a
	// resource that had also changed outside Terraform.
	MovedFrom string `json:"moved_from,omitempty"`
	ImportID  string `json:"import_id,omitempty"`
	Drifted   bool   `json:"drifted,omitempty"`

	// Rows is the attribute diff to display. For updates only changed
	// attributes are included, with HiddenUnchanged counting the rest.
	Rows            []AttrDiff `json:"rows"`
	HiddenUnchanged int        `json:"hidden_unchanged,omitempty"`

	// DependsOn and UsedBy mirror the graph edges touching this resource.
	DependsOn []string `json:"depends_on,omitempty"`
	UsedBy    []string `json:"used_by,omitempty"`

	// Affected marks a resource the plan leaves alone that depends on one it
	// changes.
	Affected bool `json:"affected,omitempty"`
}

// AttrDiff is one attribute in a before/after diff. A scalar carries its two
// rendered sides. An object, list, set or block carries its members in
// Children instead and is changed when any member is; on an update or replace
// it keeps only the members that change and counts the rest in
// HiddenUnchanged, the way terraform plan prints "(n unchanged attributes
// hidden)". A sensitive or not-yet-known value is a leaf whatever its shape,
// so the structure of a secret is never shown either.
type AttrDiff struct {
	Name      string `json:"name"`
	Before    string `json:"before"`
	After     string `json:"after"`
	Changed   bool   `json:"changed"`
	Unknown   bool   `json:"unknown"`   // after is (known after apply)
	Sensitive bool   `json:"sensitive"` // either side was masked

	// ForcesReplace marks the attribute whose change makes terraform replace the
	// resource rather than update it in place.
	ForcesReplace   bool       `json:"forces_replace,omitempty"`
	Children        []AttrDiff `json:"children,omitempty"`
	HiddenUnchanged int        `json:"hidden_unchanged,omitempty"`
}

// Move is a resource a moved block renamed.
type Move struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// OutputChange is what a plan does to one root output: the action, and the
// value's two sides rendered the way an attribute's are, masked when the
// output is sensitive and "(known after apply)" when it is not known yet.
type OutputChange struct {
	Name        string `json:"name"`
	Action      string `json:"action"`
	ActionLabel string `json:"action_label"`
	Before      string `json:"before"`
	After       string `json:"after"`
	Unknown     bool   `json:"unknown"`
	Sensitive   bool   `json:"sensitive"`
}

// BuildPlan builds the plan report view from canonical plan JSON.
func BuildPlan(content []byte, projectPath string) (*Report, error) {
	var plan tfjson.Plan
	if err := json.Unmarshal(content, &plan); err != nil {
		return nil, fmt.Errorf("parsing plan representation: %w", err)
	}

	// Complete arrived in Terraform 1.8 and is absent from older plans, which
	// were always complete. Errored is newer still and not in the library's
	// struct, so it is read on its own.
	pv := &PlanView{Complete: plan.Complete == nil || *plan.Complete}
	var flags struct {
		Errored bool `json:"errored"`
	}
	_ = json.Unmarshal(content, &flags) // already known to parse as a plan
	pv.Errored = flags.Errored

	// Drift is what refreshing found changed outside Terraform. Each drifted
	// resource shows the diff from what state recorded to what exists now, and
	// a planned change to the same resource is flagged, so the reader knows the
	// plan is partly a reaction.
	driftByModule := map[string][]ResourceChange{}
	drifted := map[string]bool{}
	for _, rc := range plan.ResourceDrift {
		if rc.Change == nil {
			continue
		}
		change := buildChange(rc, ActionDrift, "changed outside Terraform")
		change.Rows, change.HiddenUnchanged = buildDiff(rc.Change, ActionUpdate)
		driftByModule[rc.ModuleAddress] = append(driftByModule[rc.ModuleAddress], change)
		drifted[rc.Address] = true
		pv.Drifted++
	}
	pv.Drift = groupChanges(driftByModule)

	byModule := map[string][]ResourceChange{}
	untouchedByModule := map[string][]ResourceChange{}
	changed := map[string]bool{} // addresses that appear in the graph

	for _, rc := range plan.ResourceChanges {
		if rc.Change == nil {
			continue
		}

		action, label := classifyActions(rc.Change.Actions)
		switch action {
		case ActionCreate:
			pv.Add++
		case ActionUpdate:
			pv.Change++
		case ActionDelete:
			pv.Destroy++
		case ActionReplace:
			pv.Replace++
		case ActionRead:
			pv.Read++
		default:
			pv.Unchanged++
		}

		change := buildChange(rc, action, label)
		change.Drifted = drifted[rc.Address]
		change.Rows, change.HiddenUnchanged = buildDiff(rc.Change, action)
		if change.MovedFrom != "" {
			pv.Moves = append(pv.Moves, Move{From: change.MovedFrom, To: change.Address})
		}

		// No-ops are recorded but kept out of the change list and the graph, so
		// both keep describing what the plan will do.
		if action == ActionNoop {
			untouchedByModule[rc.ModuleAddress] = append(untouchedByModule[rc.ModuleAddress], change)
			continue
		}

		byModule[rc.ModuleAddress] = append(byModule[rc.ModuleAddress], change)
		changed[rc.Address] = true
	}

	pv.Modules = groupChanges(byModule)
	pv.Untouched = groupChanges(untouchedByModule)
	pv.Outputs, pv.UnchangedOutputs = buildOutputChanges(plan.OutputChanges)
	slices.SortFunc(pv.Moves, func(a, b Move) int { return strings.Compare(a.To, b.To) })

	if plan.Config != nil && plan.Config.RootModule != nil {
		wiring := map[string]ModuleWiring{}
		collectModuleWiring("", plan.Config.RootModule.ModuleCalls, wiring)
		wiring[""] = ModuleWiring{Outputs: slices.Sorted(maps.Keys(plan.Config.RootModule.Outputs))}
		applyModuleWiring(pv.Modules, wiring)
		applyModuleWiring(pv.Untouched, wiring)
	}

	report := &Report{
		Kind:             "plan",
		ProjectPath:      projectPath,
		TerraformVersion: plan.TerraformVersion,
		GeneratedAt:      time.Now(),
		Plan:             pv,
	}
	var affected map[string]bool
	report.Graph, affected = buildPlanGraph(&plan, pv, changed)

	deps, usedBy := dependencyIndex(report.Graph)
	for _, group := range [][]ModuleChanges{pv.Modules, pv.Untouched} {
		for i := range group {
			for j := range group[i].Changes {
				change := &group[i].Changes[j]
				change.DependsOn = deps[change.Address]
				change.UsedBy = usedBy[change.Address]
				change.Affected = affected[change.Address]
			}
		}
	}
	pv.Affected = affectedChanges(pv.Untouched)
	pv.Config = buildConfig(&plan)

	return report, nil
}

// AffectedCount is how many resources Affected lists.
func (pv *PlanView) AffectedCount() int {
	n := 0
	for _, module := range pv.Affected {
		n += len(module.Changes)
	}
	return n
}

// affectedChanges picks the affected resources out of the untouched ones,
// keeping the module grouping and dropping their values, which a reader of
// the blast radius does not need and which would bloat the browser payload.
func affectedChanges(untouched []ModuleChanges) []ModuleChanges {
	var out []ModuleChanges
	for _, module := range untouched {
		var changes []ResourceChange
		for _, change := range module.Changes {
			if change.Affected {
				change.Rows, change.HiddenUnchanged = []AttrDiff{}, 0
				changes = append(changes, change)
			}
		}
		if len(changes) > 0 {
			// Wiring is console-only, and the console reads it from Untouched.
			module.Changes, module.Wiring = changes, ModuleWiring{}
			out = append(out, module)
		}
	}
	return out
}

// ModuleWiring is what one module is handed and what it hands back.
type ModuleWiring struct {
	Inputs  []string
	Outputs []string
}

// collectModuleWiring walks the configuration's module calls, keying each
// module's wiring by its address so nested calls line up with the addresses the
// rest of the report uses.
func collectModuleWiring(prefix string, calls map[string]*tfjson.ModuleCall, out map[string]ModuleWiring) {
	for name, call := range calls {
		address := "module." + name
		if prefix != "" {
			address = prefix + ".module." + name
		}

		wiring := ModuleWiring{Inputs: slices.Sorted(maps.Keys(call.Expressions))}
		if call.Module != nil {
			wiring.Outputs = slices.Sorted(maps.Keys(call.Module.Outputs))
			collectModuleWiring(address, call.Module.ModuleCalls, out)
		}
		out[address] = wiring
	}
}

// applyModuleWiring copies the collected wiring onto the grouped modules. The
// configuration describes a module call once, so every instance of a call made
// with count or for_each shares its wiring.
func applyModuleWiring(modules []ModuleChanges, wiring map[string]ModuleWiring) {
	for i := range modules {
		if found, ok := wiring[terraform.ConfigAddress(modules[i].Address)]; ok {
			modules[i].Wiring = found
		}
	}
}

// buildChange carries what terraform recorded about one resource change into
// the view: the action and label the caller classified, why terraform chose the
// action, and where the resource came from when a moved or import block brought
// it here. The attribute diff is the caller's to add.
func buildChange(rc *tfjson.ResourceChange, action, label string) ResourceChange {
	change := ResourceChange{
		Address:     rc.Address,
		Type:        rc.Type,
		Name:        rc.Name,
		Mode:        string(rc.Mode),
		Provider:    rc.ProviderName,
		Action:      action,
		ActionLabel: label,
		Reason:      reasonText(rc.ActionReason),
		MovedFrom:   rc.PreviousAddress,
	}
	if rc.Change.Importing != nil {
		change.ImportID = rc.Change.Importing.ID
		if change.ImportID == "" {
			change.ImportID = "(known after apply)"
		}
	}
	return change
}

// reasonText puts terraform's action reasons into the words its own plan
// output uses, so the report explains why as well as what. A reason this
// version does not know is shown as it came, spaces for underscores.
func reasonText(reason tfjson.ActionReason) string {
	switch reason {
	case tfjson.ActionReasonNone:
		return ""
	case tfjson.ActionReasonReplaceBecauseCannotUpdate:
		return "cannot be updated in place"
	case tfjson.ActionReasonReplaceBecauseTainted:
		return "tainted, so must be replaced"
	case tfjson.ActionReasonReplaceByRequest:
		return "replacement requested"
	case tfjson.ActionReasonReplaceByTriggers:
		return "replaced by replace_triggered_by"
	case tfjson.ActionReasonDeleteBecauseNoResourceConfig:
		return "no longer in configuration"
	case tfjson.ActionReasonDeleteBecauseWrongRepetition:
		return "instance key does not match count or for_each"
	case tfjson.ActionReasonDeleteBecauseCountIndex:
		return "index is beyond count"
	case tfjson.ActionReasonDeleteBecauseEachKey:
		return "key no longer in for_each"
	case tfjson.ActionReasonDeleteBecauseNoModule:
		return "module no longer in configuration"
	case tfjson.ActionReasonDeleteBecauseNoMoveTarget:
		return "moved block has no target"
	case tfjson.ActionReasonReadBecauseConfigUnknown:
		return "configuration not known until apply"
	case tfjson.ActionReasonReadBecauseDependencyPending:
		return "waiting on a pending change"
	case tfjson.ActionReasonReadBecauseCheckNested:
		return "read for a check block"
	default:
		return strings.ReplaceAll(string(reason), "_", " ")
	}
}

// buildOutputChanges lists the root outputs a plan changes, by name, and
// counts the ones it leaves alone. An output is one value, so its diff is one
// row's two sides, masked and marked the way an attribute's are.
func buildOutputChanges(changes map[string]*tfjson.Change) ([]OutputChange, int) {
	outputs := make([]OutputChange, 0, len(changes))
	unchanged := 0
	for _, name := range slices.Sorted(maps.Keys(changes)) {
		change := changes[name]
		if change == nil {
			continue
		}
		action, label := classifyActions(change.Actions)
		if action == ActionNoop {
			unchanged++
			continue
		}
		row, _ := diffBuilder{}.node(name, name, change.Before, change.After, change.AfterUnknown, change.BeforeSensitive, change.AfterSensitive)
		if len(row.Children) > 0 {
			// A structured output reads as one value here, the way state's
			// outputs list does.
			row.Before, row.After = renderValue(change.Before), renderValue(change.After)
		}
		outputs = append(outputs, OutputChange{
			Name:        name,
			Action:      action,
			ActionLabel: label,
			Before:      row.Before,
			After:       row.After,
			Unknown:     row.Unknown,
			Sensitive:   row.Sensitive,
		})
	}
	return outputs, unchanged
}

// ActionOf names a change's action in one word: one of the Action constants.
func ActionOf(actions tfjson.Actions) string {
	action, _ := classifyActions(actions)
	return action
}

// classifyActions maps tfjson change actions to a single action name and a
// display label.
func classifyActions(actions tfjson.Actions) (string, string) {
	switch {
	case actions.Replace():
		if actions.CreateBeforeDestroy() {
			return ActionReplace, "replace (create then delete)"
		}
		return ActionReplace, "replace (delete then create)"
	case actions.Create():
		return ActionCreate, ActionCreate
	case actions.Update():
		return ActionUpdate, ActionUpdate
	case actions.Delete():
		return ActionDelete, ActionDelete
	case actions.Read():
		return ActionRead, ActionRead
	default:
		return ActionNoop, "no changes"
	}
}
