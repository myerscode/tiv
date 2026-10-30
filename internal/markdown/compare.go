package markdown

import (
	"errors"
	"io"
	"strconv"

	"github.com/myerscode/tiv/internal/compare"
)

// Comparison writes a plan comparison as one Markdown document: the two plans'
// counts, any warning, then tables of what the head plan adds, drops and
// changes, with the attributes each changed resource is planned differently.
func Comparison(w io.Writer, c *compare.Comparison) error {
	if c == nil {
		return errors.New("rendering comparison markdown: no comparison")
	}
	d := &doc{}

	d.heading(1, "Plan comparison")
	d.table([]string{"Plan", "Source", "Add", "Change", "Destroy", "Replace"}, [][]string{
		sideRow("Base", c.Base),
		sideRow("Head", c.Head),
	})
	for _, warning := range c.Warnings {
		d.quote("**Warning:** " + prose(warning))
	}

	if !c.Differs() {
		d.para("No differences. Both plans propose the same " + strconv.Itoa(c.Same) + " " + plural(c.Same, "change") + ".")
		_, err := io.WriteString(w, d.String())
		return err
	}

	if len(c.Added) > 0 {
		d.heading(2, "Only in the head plan")
		rows := make([][]string, 0, len(c.Added))
		for _, e := range c.Added {
			rows = append(rows, []string{code(e.Address), e.Head.ActionLabel})
		}
		d.table([]string{"Resource", "Head plans"}, rows)
	}
	if len(c.Removed) > 0 {
		d.heading(2, "Only in the base plan")
		rows := make([][]string, 0, len(c.Removed))
		for _, e := range c.Removed {
			rows = append(rows, []string{code(e.Address), e.Base.ActionLabel})
		}
		d.table([]string{"Resource", "Base planned"}, rows)
	}
	if len(c.Changed) > 0 {
		d.heading(2, "Planned differently")
		rows := make([][]string, 0, len(c.Changed))
		for _, e := range c.Changed {
			rows = append(rows, []string{code(e.Address), e.Base.ActionLabel, e.Head.ActionLabel})
		}
		d.table([]string{"Resource", "Base plans", "Head plans"}, rows)
		for _, e := range c.Changed {
			if len(e.Attributes) == 0 {
				continue
			}
			d.heading(3, code(e.Address))
			attrs := make([][]string, 0, len(e.Attributes))
			for _, a := range e.Attributes {
				attrs = append(attrs, []string{code(a.Path), code(compare.Describe(a.Base)), code(compare.Describe(a.Head))})
			}
			d.table([]string{"Attribute", "Base plans", "Head plans"}, attrs)
		}
	}
	if len(c.Outputs) > 0 {
		d.heading(2, "Outputs planned differently")
		rows := make([][]string, 0, len(c.Outputs))
		for _, o := range c.Outputs {
			rows = append(rows, []string{code(o.Name), code(compare.DescribeOutput(o.Base)), code(compare.DescribeOutput(o.Head))})
		}
		d.table([]string{"Output", "Base plans", "Head plans"}, rows)
	}
	if c.Same > 0 {
		verb := " are"
		if c.Same == 1 {
			verb = " is"
		}
		d.para(strconv.Itoa(c.Same) + " planned " + plural(c.Same, "change") + verb + " the same in both.")
	}

	_, err := io.WriteString(w, d.String())
	return err
}

func sideRow(name string, s compare.Side) []string {
	return []string{name, code(s.Source), strconv.Itoa(s.Add), strconv.Itoa(s.Change), strconv.Itoa(s.Destroy), strconv.Itoa(s.Replace)}
}
