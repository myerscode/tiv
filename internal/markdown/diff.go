package markdown

import (
	"fmt"
	"strings"

	"github.com/myerscode/tiv/internal/view"
)

// Attribute diffs are written as the body of a ```diff fence, the one form
// every Markdown renderer shows and most colour: a line starting with "-" is
// the value leaving, "+" the value arriving, and a line starting with a space
// is context, which is what the attribute names and the notes are. Nesting is
// two spaces per level after that first column, the same shape the console
// draws.

// diffBlock renders a change's attribute tree. hidden is the change's count of
// unchanged top-level attributes, noted at the end the way terraform plan does.
func diffBlock(rows []view.AttrDiff, hidden int, action string) string {
	var b strings.Builder
	writeDiffRows(&b, rows, action, 0)
	if hidden > 0 {
		fmt.Fprintf(&b, "  # %d unchanged %s hidden\n", hidden, plural(hidden, "attribute"))
	}
	return b.String()
}

func writeDiffRows(b *strings.Builder, rows []view.AttrDiff, action string, depth int) {
	indent := strings.Repeat("  ", depth)
	for _, row := range rows {
		name := row.Name
		if row.ForcesReplace {
			name += "  # forces replacement"
		}
		b.WriteString("  " + indent + name + "\n")

		if len(row.Children) > 0 {
			writeDiffRows(b, row.Children, action, depth+1)
			if row.HiddenUnchanged > 0 {
				fmt.Fprintf(b, "  %s  # %d unchanged hidden\n", indent, row.HiddenUnchanged)
			}
			continue
		}
		if showsBefore(action) {
			b.WriteString(strings.TrimRight("- "+indent+row.Before, " ") + "\n")
		}
		if showsAfter(action) {
			b.WriteString(strings.TrimRight("+ "+indent+row.After, " ") + "\n")
		}
	}
}

// showsBefore and showsAfter say which sides of a diff an action has: nothing
// exists yet to create or read, and nothing survives a delete.
func showsBefore(action string) bool {
	return action != view.ActionCreate && action != view.ActionRead
}

func showsAfter(action string) bool {
	return action != view.ActionDelete
}

// attrBlock renders a state resource's attribute tree as "name = value" lines,
// an object's or list's members indented beneath its name. Masked values
// arrive already masked and are written as they are.
func attrBlock(attrs []view.Attr) string {
	var b strings.Builder
	writeAttrs(&b, attrs, 0)
	return b.String()
}

func writeAttrs(b *strings.Builder, attrs []view.Attr, depth int) {
	indent := strings.Repeat("  ", depth)
	for _, attr := range attrs {
		if len(attr.Children) > 0 {
			b.WriteString(indent + attr.Name + "\n")
			writeAttrs(b, attr.Children, depth+1)
			continue
		}
		b.WriteString(indent + attr.Name + " = " + attr.Value + "\n")
	}
}
