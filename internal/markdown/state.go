package markdown

import (
	"errors"
	"io"
	"strconv"

	"github.com/myerscode/tiv/internal/view"
)

// State writes a state report as one Markdown document: the counts, the module
// overview and dependency diagrams, every resource by module over its
// attributes, and the outputs. Sensitive values arrive from the view already
// masked and stay so.
func State(w io.Writer, report *view.Report) error {
	if report == nil || report.State == nil {
		return errors.New("rendering state markdown: report holds no state")
	}
	sv := report.State
	d := &doc{}

	d.heading(1, "Terraform state")
	d.para(metaLine(report.ProjectPath, report.TerraformVersion, report.GeneratedAt))
	writeStateCounts(d, sv)

	// Modules lists only the modules that hold resources, so an empty state
	// has nothing to draw.
	if len(sv.Modules) > 0 {
		writeDiagrams(d, report)
	}

	d.heading(2, "Resources")
	if len(sv.Modules) == 0 {
		d.para("State is empty.")
	}
	for _, module := range sv.Modules {
		d.heading(3, escapeText(moduleTitle(module.Parent, module.Label)))
		rows := make([][]string, 0, len(module.Resources))
		for _, resource := range module.Resources {
			note := ""
			if resource.Mode == "data" {
				note = "data source"
			}
			rows = append(rows, []string{code(resource.Address), escapeText(resource.Type), escapeText(resource.Provider), note})
		}
		d.table([]string{"Resource", "Type", "Provider", "Notes"}, rows)

		for _, resource := range module.Resources {
			d.heading(4, code(resource.Address))
			if body := attrBlock(resource.Attributes); body != "" {
				d.fence("text", body)
			} else {
				d.para("No attributes.")
			}
		}
	}

	if len(sv.Outputs) > 0 {
		d.heading(2, "Outputs")
		rows := make([][]string, 0, len(sv.Outputs))
		for _, output := range sv.Outputs {
			rows = append(rows, []string{code(output.Name), code(output.Value)})
		}
		d.table([]string{"Output", "Value"}, rows)
	}

	_, err := io.WriteString(w, d.String())
	return err
}

// writeStateCounts writes the counts as one table row: the resources always,
// and data sources, modules, providers and outputs when there are any.
func writeStateCounts(d *doc, sv *view.StateView) {
	headers := []string{"Resources"}
	values := []string{strconv.Itoa(sv.Managed)}
	optional := []struct {
		name  string
		count int
	}{
		{"Data sources", sv.Data},
		{"Modules", sv.ChildModules()},
		{"Providers", len(sv.Providers)},
		{"Outputs", len(sv.Outputs)},
	}
	for _, column := range optional {
		if column.count > 0 {
			headers = append(headers, column.name)
			values = append(values, strconv.Itoa(column.count))
		}
	}
	d.table(headers, [][]string{values})
}
