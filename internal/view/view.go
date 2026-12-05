// Package view builds render-ready view models from canonical Terraform
// plan and state JSON: attribute diffs, module-grouped change and resource
// lists, and the dependency graph.
package view

import (
	"time"
)

// Report is the top-level view model served to the browser. Exactly one of
// Plan or State is set, indicated by Kind.
type Report struct {
	Kind             string    `json:"kind"` // "plan" or "state"
	ProjectPath      string    `json:"project_path"`
	TerraformVersion string    `json:"terraform_version,omitempty"`
	GeneratedAt      time.Time `json:"generated_at"`

	Plan  *PlanView  `json:"plan,omitempty"`
	State *StateView `json:"state,omitempty"`
	Graph *Graph     `json:"graph"`
}

// The actions a plan can take on a resource. Terraform expresses a replace as
// a delete and a create together, so ActionReplace has no tfjson equivalent
// and is derived. These are the display vocabulary shared by the browser
// report, the terminal console, and the summary.
const (
	ActionCreate  = "create"
	ActionUpdate  = "update"
	ActionDelete  = "delete"
	ActionReplace = "replace"
	ActionRead    = "read"
	ActionNoop    = "no-op"

	// ActionDrift is not something the plan will do: it marks a resource
	// Terraform found changed outside itself when it refreshed, and to which
	// the plan then does nothing. A drifted resource the plan does act on keeps
	// its planned action and is flagged Drifted instead.
	ActionDrift = "drift"
)

// PlanActions lists the actions in report order, the order the browser shows
// its chips and the console cycles its filter.
var PlanActions = []string{ActionCreate, ActionUpdate, ActionDelete, ActionReplace, ActionRead, ActionDrift}

// ActionSign is the one-character marker for an action, the sign on the
// browser's chips and the console's cards. A read has none: its colour and
// data badge already say what it is.
func ActionSign(action string) string {
	switch action {
	case ActionCreate:
		return "+"
	case ActionUpdate:
		return "~"
	case ActionDelete:
		return "−"
	case ActionReplace:
		return "±"
	case ActionDrift:
		return "≠"
	default:
		return ""
	}
}
