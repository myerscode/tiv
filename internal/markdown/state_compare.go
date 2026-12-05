package markdown

import (
	"errors"
	"io"
	"strconv"

	"github.com/myerscode/tiv/internal/compare"
)

// StateComparison writes a state comparison as one Markdown document: the two
// states' counts, any warning, then tables of the resources the head state
// adds, drops and changes, with the attributes each changed resource differs in.
func StateComparison(w io.Writer, c *compare.StateComparison) error {
	if c == nil {
		return errors.New("rendering comparison markdown: no comparison")
	}
	d := &doc{}

	d.heading(1, "State comparison")
	d.table([]string{"State", "Source", "Terraform", "Managed", "Data"}, [][]string{
		stateSideRow("Base", c.Base),
		stateSideRow("Head", c.Head),
	})
	for _, warning := range c.Warnings {
		d.quote("**Warning:** " + prose(warning))
	}

	if !c.Differs() {
		d.para("No differences. Both states hold the same " + strconv.Itoa(c.Same) + " " + plural(c.Same, "resource") + ".")
		_, err := io.WriteString(w, d.String())
		return err
	}

	if len(c.Added) > 0 {
		d.heading(2, "Only in the head state")
		d.table([]string{"Resource"}, addressRows(c.Added))
	}
	if len(c.Removed) > 0 {
		d.heading(2, "Only in the base state")
		d.table([]string{"Resource"}, addressRows(c.Removed))
	}
	if len(c.Changed) > 0 {
		d.heading(2, "Changed between the states")
		d.table([]string{"Resource"}, addressRows(c.Changed))
		for _, e := range c.Changed {
			d.heading(3, code(e.Address))
			attrs := make([][]string, 0, len(e.Attributes))
			for _, a := range e.Attributes {
				attrs = append(attrs, []string{code(a.Path), code(compare.DescribeState(a.Base)), code(compare.DescribeState(a.Head))})
			}
			d.table([]string{"Attribute", "Base", "Head"}, attrs)
		}
	}
	if len(c.Outputs) > 0 {
		d.heading(2, "Outputs that differ")
		rows := make([][]string, 0, len(c.Outputs))
		for _, o := range c.Outputs {
			rows = append(rows, []string{code(o.Name), code(compare.DescribeState(o.Base)), code(compare.DescribeState(o.Head))})
		}
		d.table([]string{"Output", "Base", "Head"}, rows)
	}
	if c.Same > 0 {
		verb := " are"
		if c.Same == 1 {
			verb = " is"
		}
		d.para(strconv.Itoa(c.Same) + " " + plural(c.Same, "resource") + verb + " the same in both.")
	}

	_, err := io.WriteString(w, d.String())
	return err
}

func stateSideRow(name string, s compare.StateSide) []string {
	version := ""
	if s.TerraformVersion != "" {
		version = code(s.TerraformVersion)
	}
	return []string{name, code(s.Source), version, strconv.Itoa(s.Managed), strconv.Itoa(s.Data)}
}

func addressRows(entries []compare.StateEntry) [][]string {
	rows := make([][]string, 0, len(entries))
	for _, e := range entries {
		rows = append(rows, []string{code(e.Address)})
	}
	return rows
}
