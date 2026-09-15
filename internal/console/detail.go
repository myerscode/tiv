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

// detailLines renders a node's expanded detail. width is the text budget after
// indent, which the list body uses to sit detail beneath its row and cards
// leave empty.
func (m model) detailLines(node *resource, indent string, width int) []string {
	// A resource the plan leaves alone reads as plain values, the same as one in
	// state: it has no before and after to put side by side. So the node decides
	// this, not the report kind.
	if node.Action != "" && node.Action != view.ActionNoop {
		return m.diffLines(node, indent, width)
	}
	if len(node.Attrs) == 0 {
		return []string{ui.Style.Muted.Render(indent + "(no attributes recorded)")}
	}

	lines := make([]string, 0, len(node.Attrs))
	for _, attr := range node.Attrs {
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

	var lines []string
	for _, row := range node.Rows {
		lines = append(lines, ui.Style.Subtle.Render(indent+truncateTo(row.Name, max(width, 4))))
		if showsBefore(node.Action) {
			lines = append(lines, detailLine(indent, "- ", row.Before, beforeStyle(row), width))
		}
		if showsAfter(node.Action) {
			lines = append(lines, detailLine(indent, "+ ", row.After, afterStyle(row), width))
		}
	}
	if node.HiddenUnchanged > 0 {
		hidden := fmt.Sprintf("%d unchanged %s hidden", node.HiddenUnchanged, ui.Plural(node.HiddenUnchanged, "attribute"))
		lines = append(lines, ui.Style.Muted.Render(indent+truncateTo(hidden, max(width, 4))))
	}
	return lines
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

// actionSign is the one-character marker for an action, matching the signs on
// the browser's change chips. A read has no sign there and none here: its
// colour and data badge already say what it is.
func actionSign(action string) string {
	switch action {
	case view.ActionCreate:
		return "+"
	case view.ActionUpdate:
		return "~"
	case view.ActionDelete:
		return "−"
	case view.ActionReplace:
		return "±"
	default:
		return ""
	}
}

// nodeMark is the coloured marker leading a node: the sign for the action a
// plan will take, or a dot for a resource sitting in state.
func (m model) nodeMark(node *resource) string {
	if sign := actionSign(node.Action); sign != "" {
		return sign
	}
	return "●"
}
