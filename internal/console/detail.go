package console

import (
	"fmt"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/myerscode/tiv/internal/ui"
	"github.com/myerscode/tiv/internal/view"
)

// This file owns the expanded detail under a resource: the attribute values
// held in state, or the before/after diff a plan will apply. Both bodies share
// it, so a card and a list row can never disagree about what a change says —
// only about how much room they give it.

// nestIndent is the step an object's or list's members sit in from its name.
const nestIndent = "  "

// detailLines renders a node's expanded detail. width is the text budget after
// indent, which the list body uses to sit detail beneath its row and cards
// leave empty.
func (m model) detailLines(node *resource, indent string, width int) []string {
	lines := noteLines(node, indent, width)
	// A resource the plan leaves alone reads as plain values, the same as one in
	// state: it has no before and after to put side by side. So the node decides
	// this, not the report kind.
	if node.Action != "" && node.Action != view.ActionNoop {
		return append(lines, m.diffLines(node, indent, width)...)
	}
	if len(node.Attrs) == 0 {
		return append(lines, ui.Style.Muted.Render(indent+"(no attributes recorded)"))
	}
	return append(lines, attrLines(node.Attrs, indent, width)...)
}

// noteLines say what a change is about beyond its attribute values: why
// terraform chose the action, where the resource came from, and whether it had
// also changed outside Terraform. A state resource has none.
func noteLines(node *resource, indent string, width int) []string {
	var lines []string
	for _, note := range changeNotes(node) {
		lines = append(lines, ui.Style.Muted.Render(indent+truncateTo(note, max(width, 4))))
	}
	return lines
}

// changeNotes lists a change's notes in reading order.
func changeNotes(node *resource) []string {
	var notes []string
	if node.Reason != "" {
		notes = append(notes, node.Reason)
	}
	if node.MovedFrom != "" {
		notes = append(notes, "moved from "+node.MovedFrom)
	}
	if node.ImportID != "" {
		notes = append(notes, "import "+node.ImportID)
	}
	if node.Drifted {
		notes = append(notes, "also changed outside Terraform")
	}
	if node.Affected {
		notes = append(notes, fmt.Sprintf("unchanged, but uses %d %s this plan changes",
			len(node.DependsOn), ui.Plural(len(node.DependsOn), "resource")))
	}
	return notes
}

// attrLines renders values one per line, an object's or list's members
// indented beneath its name the way terraform show prints them.
func attrLines(attrs []view.Attr, indent string, width int) []string {
	var lines []string
	for _, attr := range attrs {
		if len(attr.Children) > 0 {
			lines = append(lines, ui.Style.Subtle.Render(indent+truncateTo(attr.Name, max(width, 4))))
			lines = append(lines, attrLines(attr.Children, indent+nestIndent, max(width-len(nestIndent), 4))...)
			continue
		}
		style := ui.Style.Muted
		if attr.Sensitive {
			style = ui.Style.Sensitive
		}
		name := truncateTo(attr.Name, max(width/2, 4))
		lines = append(lines, detailLine(indent, name+" = ", attr.Value, style, width))
	}
	return lines
}

// diffLines renders a planned change as a unified diff: the attribute name,
// then the value leaving and the value arriving. Reading down the - and +
// columns tells you what applies without having to compare two cells across a
// row, which a narrow card has no room for anyway.
func (m model) diffLines(node *resource, indent string, width int) []string {
	if len(node.Rows) == 0 {
		return []string{ui.Style.Muted.Render(indent + m.changeSummary(node))}
	}

	lines := diffRowLines(node.Rows, node.Action, indent, width)
	if node.HiddenUnchanged > 0 {
		hidden := fmt.Sprintf("%d unchanged %s hidden", node.HiddenUnchanged, ui.Plural(node.HiddenUnchanged, "attribute"))
		lines = append(lines, ui.Style.Muted.Render(indent+truncateTo(hidden, max(width, 4))))
	}
	return lines
}

// diffRowLines renders one level of the diff tree: a value's name then its
// sides, or an object's or list's name then its members indented beneath it,
// closing with how many unchanged members the update left out.
func diffRowLines(rows []view.AttrDiff, action, indent string, width int) []string {
	var lines []string
	for _, row := range rows {
		lines = append(lines, nameLine(row, indent, width))
		if len(row.Children) > 0 {
			inner, innerWidth := indent+nestIndent, max(width-len(nestIndent), 4)
			lines = append(lines, diffRowLines(row.Children, action, inner, innerWidth)...)
			if row.HiddenUnchanged > 0 {
				hidden := fmt.Sprintf("%d unchanged hidden", row.HiddenUnchanged)
				lines = append(lines, ui.Style.Muted.Render(inner+truncateTo(hidden, innerWidth)))
			}
			continue
		}
		if showsBefore(action) {
			lines = append(lines, detailLine(indent, "- ", row.Before, beforeStyle(row), width))
		}
		if showsAfter(action) {
			lines = append(lines, detailLine(indent, "+ ", row.After, afterStyle(row), width))
		}
	}
	return lines
}

// nameLine is a row's name, marked in the replace colour when its change is
// what makes terraform replace the resource rather than update it.
func nameLine(row view.AttrDiff, indent string, width int) string {
	if !row.ForcesReplace {
		return ui.Style.Subtle.Render(indent + truncateTo(row.Name, max(width, 4)))
	}
	const note = " forces replacement"
	name := truncateTo(row.Name, max(width-ansi.StringWidth(note), 4))
	return ui.Style.Subtle.Render(indent+name) +
		lipgloss.NewStyle().Foreground(ui.ActionColor(view.ActionReplace)).Render(note)
}

// detailLine lays out one "prefix then value" line, giving the value whatever
// room the prefix leaves.
func detailLine(indent, prefix, value string, style lipgloss.Style, width int) string {
	room := max(width-ansi.StringWidth(prefix), 4)
	return ui.Style.Subtle.Render(indent+prefix) + style.Render(truncateTo(value, room))
}

// showsBefore and showsAfter say which sides of a diff an action has: nothing
// exists yet to create or read, and nothing survives a delete.
func showsBefore(action string) bool {
	return action != view.ActionCreate && action != view.ActionRead
}

func showsAfter(action string) bool {
	return action != view.ActionDelete
}

// beforeStyle and afterStyle colour the two sides of a diff row, matching the
// browser: a masked value reads as sensitive rather than as a change, and a
// value Terraform cannot know yet is called out in its own colour.
func beforeStyle(row view.AttrDiff) lipgloss.Style {
	if row.Sensitive {
		return ui.Style.Sensitive
	}
	return ui.Style.Removed
}

func afterStyle(row view.AttrDiff) lipgloss.Style {
	switch {
	case row.Unknown:
		return ui.Style.Unknown
	case row.Sensitive:
		return ui.Style.Sensitive
	default:
		return ui.Style.Added
	}
}

// nodeMark is the coloured marker leading a node: the sign for the action a
// plan will take, or a dot for a resource sitting in state.
func (m model) nodeMark(node *resource) string {
	if sign := view.ActionSign(node.Action); sign != "" {
		return sign
	}
	return "●"
}

// nodeBadges are the short words that follow a node's name wherever it is
// listed: "data" for a data source, "import" for a resource an import block
// brings in, "drifted" for a planned change to a resource that had also changed
// outside Terraform. Each is led by a space, so the result appends as it is.
func nodeBadges(node *resource) string {
	badges := ""
	if node.Mode == modeData {
		badges += " " + ui.Style.Badge.Render(modeData)
	}
	if node.ImportID != "" {
		badges += " " + lipgloss.NewStyle().Foreground(ui.ColorCreate).Render("import")
	}
	if node.Drifted {
		badges += " " + lipgloss.NewStyle().Foreground(ui.ColorDrift).Render("drifted")
	}
	if node.Affected {
		badges += " " + ui.Style.Muted.Render("affected")
	}
	return badges
}
