package markdown

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/myerscode/tiv/internal/view"
)

// Plan writes a plan report as one Markdown document: the counts, the module
// overview and dependency diagrams, what changed outside Terraform, every
// planned change over its attribute diff, the moves and the outputs. A plan
// that does nothing says so in place of its changes.
func Plan(w io.Writer, report *view.Report) error {
	if report == nil || report.Plan == nil {
		return errors.New("rendering plan markdown: report holds no plan")
	}
	pv := report.Plan
	d := &doc{}

	d.heading(1, "Terraform plan")
	d.para(metaLine(report.ProjectPath, report.TerraformVersion, report.GeneratedAt))
	switch {
	case pv.Errored:
		d.quote("**Warning:** Planning stopped on an error. This plan is incomplete and cannot be applied.")
	case !pv.Complete:
		d.quote("**Warning:** Partial plan, made with -target or -exclude. It covers only part of the configuration.")
	}
	writePlanCounts(d, pv)

	// The plan graph holds only what changes, so there is nothing to draw when
	// there are no changes.
	if len(pv.Modules) > 0 {
		writeDiagrams(d, report)
	}

	if len(pv.Drift) > 0 {
		d.heading(2, "Changed outside Terraform")
		d.para("What refreshing found different from state. A resource here that the plan also changes is noted as drifted in the changes below.")
		writeChangeGroups(d, pv.Drift, driftHeaders, driftRow)
	}

	d.heading(2, "Changes")
	if len(pv.Modules) == 0 {
		d.para("No changes. This plan does nothing.")
	} else {
		writeChangeGroups(d, pv.Modules, changeHeaders, changeRow)
	}

	if len(pv.Affected) > 0 {
		d.heading(2, "Affected")
		d.para("Resources this plan leaves alone that use something it changes. A replace or delete can still break them.")
		for _, module := range pv.Affected {
			d.heading(3, escapeText(moduleTitle(module.Parent, module.Label)))
			rows := make([][]string, 0, len(module.Changes))
			for _, change := range module.Changes {
				rows = append(rows, affectedRow(change))
			}
			d.table(affectedHeaders, rows)
		}
	}

	if len(pv.Moves) > 0 {
		d.heading(2, "Moved")
		rows := make([][]string, 0, len(pv.Moves))
		for _, move := range pv.Moves {
			rows = append(rows, []string{code(move.From), code(move.To)})
		}
		d.table([]string{"From", "To"}, rows)
	}

	if len(pv.Outputs) > 0 || pv.UnchangedOutputs > 0 {
		d.heading(2, "Outputs")
		if len(pv.Outputs) > 0 {
			rows := make([][]string, 0, len(pv.Outputs))
			for _, output := range pv.Outputs {
				rows = append(rows, []string{code(output.Name), output.ActionLabel, code(output.Before), code(output.After)})
			}
			d.table([]string{"Output", "Action", "Before", "After"}, rows)
		}
		if pv.UnchangedOutputs > 0 {
			d.para(fmt.Sprintf("%d unchanged %s.", pv.UnchangedOutputs, plural(pv.UnchangedOutputs, "output")))
		}
	}

	if pv.Config != nil {
		writeConfig(d, pv.Config)
	}

	_, err := io.WriteString(w, d.String())
	return err
}

// writePlanCounts writes the counts as one table row. Add, change, destroy and
// replace are always there, since a zero is a settled fact rather than a
// missing one; the rest appear when there is something to count.
func writePlanCounts(d *doc, pv *view.PlanView) {
	headers := []string{"Add", "Change", "Destroy", "Replace"}
	values := []string{strconv.Itoa(pv.Add), strconv.Itoa(pv.Change), strconv.Itoa(pv.Destroy), strconv.Itoa(pv.Replace)}
	optional := []struct {
		name  string
		count int
	}{
		{"Read", pv.Read},
		{"Drifted", pv.Drifted},
		{"Unchanged", pv.Unchanged},
		{"Outputs changed", len(pv.Outputs)},
		{"Moved", len(pv.Moves)},
	}
	for _, column := range optional {
		if column.count > 0 {
			headers = append(headers, column.name)
			values = append(values, strconv.Itoa(column.count))
		}
	}
	d.table(headers, [][]string{values})
}

// The tables above a module's planned changes and above its drifted resources.
// Every drifted row would carry the same action and no reason, so that table
// says where the resource comes from instead.
var (
	changeHeaders = []string{"Resource", "Action", "Reason", "Notes"}
	driftHeaders  = []string{"Resource", "Provider"}
	// affectedHeaders head the table of resources the plan reaches without
	// changing: each, and the changes it uses.
	affectedHeaders = []string{"Resource", "Uses"}
)

func changeRow(change view.ResourceChange) []string {
	return []string{code(change.Address), change.ActionLabel, escapeText(change.Reason), changeNotes(change)}
}

func affectedRow(change view.ResourceChange) []string {
	return []string{code(change.Address), strings.Join(mapStrings(change.DependsOn, code), ", ")}
}

func driftRow(change view.ResourceChange) []string {
	return []string{code(change.Address), escapeText(change.Provider)}
}

// changeNotes collects what the browser shows as tags on a change: that it is
// a data source, where a moved block brought it from, the ID an import block
// gives it, and that it also changed outside Terraform.
func changeNotes(change view.ResourceChange) string {
	var notes []string
	if change.Mode == "data" {
		notes = append(notes, "data source")
	}
	if change.MovedFrom != "" {
		notes = append(notes, "moved from "+code(change.MovedFrom))
	}
	if change.ImportID != "" {
		notes = append(notes, "import "+code(change.ImportID))
	}
	if change.Drifted {
		notes = append(notes, "drifted")
	}
	return strings.Join(notes, ", ")
}

// writeChangeGroups writes changes by module: a heading per module over a
// table of its changes, then a heading per change over its diff.
func writeChangeGroups(d *doc, modules []view.ModuleChanges, headers []string, row func(view.ResourceChange) []string) {
	for _, module := range modules {
		d.heading(3, escapeText(moduleTitle(module.Parent, module.Label)))
		rows := make([][]string, 0, len(module.Changes))
		for _, change := range module.Changes {
			rows = append(rows, row(change))
		}
		d.table(headers, rows)

		for _, change := range module.Changes {
			d.heading(4, code(change.Address))
			if body := diffBlock(change.Rows, change.HiddenUnchanged, change.Action); body != "" {
				d.fence("diff", body)
			} else {
				d.para("No attribute changes.")
			}
		}
	}
}

// writeConfig writes the configuration as three tables: the module calls in
// tree order, the root variables and the provider configurations. It holds
// references rather than values, so the only value shown is a variable's.
func writeConfig(d *doc, cv *view.ConfigView) {
	d.heading(2, "Configuration")
	d.para("How the project is put together, from the plan's configuration. Inputs and outputs list the references they use, not constant values.")

	if len(cv.Modules) > 0 {
		d.heading(3, "Modules")
		rows := make([][]string, 0, len(cv.Modules))
		for _, m := range cv.Modules {
			inputs := make([]string, 0, len(m.Inputs))
			for _, in := range m.Inputs {
				inputs = append(inputs, configBinding(in.Name, in.References, false))
			}
			outputs := make([]string, 0, len(m.Outputs))
			for _, out := range m.Outputs {
				outputs = append(outputs, configBinding(out.Name, out.References, out.Sensitive))
			}
			rows = append(rows, []string{
				code(m.Address), code(m.Source), code(m.Version), m.Repeat,
				strings.Join(inputs, "; "), strings.Join(outputs, "; "), strconv.Itoa(m.Resources),
			})
		}
		d.table([]string{"Module", "Source", "Version", "Repeat", "Inputs", "Outputs", "Resources"}, rows)
	}

	if len(cv.Variables) > 0 {
		d.heading(3, "Variables")
		rows := make([][]string, 0, len(cv.Variables))
		for _, v := range cv.Variables {
			rows = append(rows, []string{code(v.Name), escapeText(v.Description), yesNo(v.Required), yesNo(v.Sensitive), code(v.Value)})
		}
		d.table([]string{"Variable", "Description", "Required", "Sensitive", "Value"}, rows)
	}

	if len(cv.Providers) > 0 {
		d.heading(3, "Providers")
		rows := make([][]string, 0, len(cv.Providers))
		for _, p := range cv.Providers {
			rows = append(rows, []string{code(p.Name), code(p.Alias), code(p.Version), code(p.ModuleAddress), strconv.Itoa(p.Resources)})
		}
		d.table([]string{"Provider", "Alias", "Version", "Module", "Resources"}, rows)
	}
}

// configBinding writes one input or output as its name and, when it uses any,
// the references it reads, e.g. `queue_arn` ← `module.ordering.queue_arn`.
func configBinding(name string, references []string, sensitive bool) string {
	text := code(name)
	if len(references) > 0 {
		text += " ← " + strings.Join(mapStrings(references, code), ", ")
	}
	if sensitive {
		text += " (sensitive)"
	}
	return text
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
