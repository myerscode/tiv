package markdown

import (
	"io"

	"github.com/myerscode/tiv/internal/summary"
	"github.com/myerscode/tiv/internal/view"
)

// Summary writes a project summary as one Markdown document: the state, plan
// and configuration sections as tables of the lines the text summary prints,
// then the module overview drawn from the report it was given, which is the
// state report when there is state and the plan report when only a plan was
// given. A nil report, or one with nothing in it, draws no overview.
func Summary(w io.Writer, s *summary.Summary, overview *view.Report) error {
	d := &doc{}
	d.heading(1, "Terraform summary")

	for _, section := range s.Sections() {
		d.heading(2, section.Title)
		if section.Note != "" {
			d.para(prose(section.Note))
			continue
		}
		rows := make([][]string, 0, len(section.Lines))
		for _, line := range section.Lines {
			if line.Warn {
				d.quote("**Warning:** " + prose(line.Value))
				continue
			}
			rows = append(rows, []string{line.Label, prose(line.Value)})
		}
		d.table([]string{"Field", "Value"}, rows)
	}

	if overview != nil && len(indexGraph(overview).nodeID) > 0 {
		d.heading(2, "Modules")
		d.mermaid(moduleOverview(overview))
	}

	_, err := io.WriteString(w, d.String())
	return err
}
