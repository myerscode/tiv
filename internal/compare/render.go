package compare

import (
	"fmt"

	"github.com/myerscode/tiv/internal/ui"
)

// Render prints the comparison as human-readable text: the two plans' counts,
// any warning, then what the head plan adds, drops and changes.
func (c *Comparison) Render() {
	ui.Header("Comparing plans")
	ui.Label("Base:")
	ui.Println("%s  %s", c.Base.Source, ui.Style.Muted.Render(counts(c.Base)))
	ui.Label("Head:")
	ui.Println("%s  %s", c.Head.Source, ui.Style.Muted.Render(counts(c.Head)))
	for _, warning := range c.Warnings {
		ui.Label("Warning:")
		ui.Println("%s", ui.Style.Unknown.Render(warning))
	}

	if !c.Differs() {
		ui.Header("No differences")
		ui.Println("Both plans propose the same %d %s.", c.Same, ui.Plural(c.Same, "change"))
		return
	}

	if len(c.Added) > 0 {
		ui.Header("Only in the head plan (%d)", len(c.Added))
		for _, e := range c.Added {
			ui.Println("%s %s  %s", ui.Style.Added.Render("+"), e.Address, ui.Style.Muted.Render(e.Head.ActionLabel))
		}
	}
	if len(c.Removed) > 0 {
		ui.Header("Only in the base plan (%d)", len(c.Removed))
		for _, e := range c.Removed {
			ui.Println("%s %s  %s", ui.Style.Removed.Render("-"), e.Address, ui.Style.Muted.Render(e.Base.ActionLabel))
		}
	}
	if len(c.Changed) > 0 {
		ui.Header("Planned differently (%d)", len(c.Changed))
		for _, e := range c.Changed {
			action := e.Head.ActionLabel
			if e.Base.Action != e.Head.Action {
				action = e.Base.ActionLabel + " → " + e.Head.ActionLabel
			}
			ui.Println("%s %s  %s", ui.Style.Unknown.Render("~"), e.Address, ui.Style.Muted.Render(action))
			for _, a := range e.Attributes {
				ui.Println("    %s: %s → %s", a.Path, Describe(a.Base), Describe(a.Head))
			}
		}
	}
	if len(c.Outputs) > 0 {
		ui.Header("Outputs planned differently (%d)", len(c.Outputs))
		for _, o := range c.Outputs {
			ui.Println("  %s: %s → %s", o.Name, DescribeOutput(o.Base), DescribeOutput(o.Head))
		}
	}
	if c.Same > 0 {
		ui.Println("")
		ui.Println("%s", ui.Style.Muted.Render(fmt.Sprintf("%d planned %s the same in both.", c.Same, sameVerb(c.Same))))
	}
}

// counts is a side's planned changes in the order terraform plan prints them.
func counts(s Side) string {
	return fmt.Sprintf("%d to add, %d to change, %d to destroy, %d to replace", s.Add, s.Change, s.Destroy, s.Replace)
}

// Describe is what one plan does to an attribute: the value it plans, or that
// it leaves the attribute alone.
func Describe(v *Value) string {
	if v == nil {
		return "unchanged"
	}
	return v.After
}

// DescribeOutput is what one plan does to an output: its planned value and
// action, or that it leaves the output alone.
func DescribeOutput(v *OutputValue) string {
	if v == nil {
		return "unchanged"
	}
	return v.After + " (" + v.ActionLabel + ")"
}

func sameVerb(n int) string {
	if n == 1 {
		return "change is"
	}
	return "changes are"
}

// Render prints the comparison as human-readable text: the two states' counts,
// any warning, then the resources the head state adds, drops and changes.
func (c *StateComparison) Render() {
	ui.Header("Comparing states")
	ui.Label("Base:")
	ui.Println("%s  %s", c.Base.Source, ui.Style.Muted.Render(stateCounts(c.Base)))
	ui.Label("Head:")
	ui.Println("%s  %s", c.Head.Source, ui.Style.Muted.Render(stateCounts(c.Head)))
	for _, warning := range c.Warnings {
		ui.Label("Warning:")
		ui.Println("%s", ui.Style.Unknown.Render(warning))
	}

	if !c.Differs() {
		ui.Header("No differences")
		ui.Println("Both states hold the same %d %s.", c.Same, ui.Plural(c.Same, "resource"))
		return
	}

	if len(c.Added) > 0 {
		ui.Header("Only in the head state (%d)", len(c.Added))
		for _, e := range c.Added {
			ui.Println("%s %s", ui.Style.Added.Render("+"), e.Address)
		}
	}
	if len(c.Removed) > 0 {
		ui.Header("Only in the base state (%d)", len(c.Removed))
		for _, e := range c.Removed {
			ui.Println("%s %s", ui.Style.Removed.Render("-"), e.Address)
		}
	}
	if len(c.Changed) > 0 {
		ui.Header("Changed between the states (%d)", len(c.Changed))
		for _, e := range c.Changed {
			ui.Println("%s %s", ui.Style.Unknown.Render("~"), e.Address)
			for _, a := range e.Attributes {
				ui.Println("    %s: %s → %s", a.Path, DescribeState(a.Base), DescribeState(a.Head))
			}
		}
	}
	if len(c.Outputs) > 0 {
		ui.Header("Outputs that differ (%d)", len(c.Outputs))
		for _, o := range c.Outputs {
			ui.Println("  %s: %s → %s", o.Name, DescribeState(o.Base), DescribeState(o.Head))
		}
	}
	if c.Same > 0 {
		ui.Println("")
		ui.Println("%s", ui.Style.Muted.Render(fmt.Sprintf("%d %s the same in both.", c.Same, stateSameVerb(c.Same))))
	}
}

// stateCounts is a side's terraform version and resource counts.
func stateCounts(s StateSide) string {
	text := fmt.Sprintf("%d managed, %d data", s.Managed, s.Data)
	if s.TerraformVersion != "" {
		text = "terraform " + s.TerraformVersion + ", " + text
	}
	return text
}

func stateSameVerb(n int) string {
	if n == 1 {
		return "resource is"
	}
	return "resources are"
}
