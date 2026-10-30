// Package markdown renders a view.Report as portable Markdown: tables for the
// facts, Mermaid flowcharts for the module overview and the dependency graph,
// and fenced diff blocks for attribute changes. It is a third reader of the
// report beside the console and the browser and decides nothing about what a
// report means; it only writes what the view says in a form the user can
// keep, paste or commit.
//
// The output assumes nothing about where it will be read. Diagrams use the
// Mermaid flowchart subset that renders on GitHub, GitLab, Azure DevOps, Gitea,
// Obsidian and the like, and where Mermaid is not supported they fall back to
// readable source; everything a diagram shows is also in a table.
package markdown

import (
	"strings"
	"time"

	"github.com/myerscode/tiv/internal/view"
)

// doc accumulates a Markdown document. Each method writes one block and the
// blank line Markdown needs between blocks.
type doc struct {
	buf strings.Builder
}

// write appends text. A strings.Builder cannot fail, so the error is dropped
// here once rather than at every call.
func (d *doc) write(text string) {
	_, _ = d.buf.WriteString(text)
}

func (d *doc) String() string { return d.buf.String() }

func (d *doc) heading(level int, text string) {
	d.write(strings.Repeat("#", level) + " " + escapeText(text) + "\n\n")
}

func (d *doc) para(text string) {
	d.write(text + "\n\n")
}

// quote writes a blockquote; a plain one, since alert syntaxes such as
// GitHub's "[!WARNING]" render as literal text elsewhere.
func (d *doc) quote(text string) {
	d.write("> " + text + "\n\n")
}

// table writes a pipe table. Cells are escaped so a value containing a pipe
// or a line break cannot break the row.
func (d *doc) table(headers []string, rows [][]string) {
	d.write("| " + strings.Join(mapStrings(headers, cell), " | ") + " |\n")
	d.write("|" + strings.Repeat(" --- |", len(headers)) + "\n")
	for _, row := range rows {
		d.write("| " + strings.Join(mapStrings(row, cell), " | ") + " |\n")
	}
	d.write("\n")
}

// fence writes a fenced code block. The fence grows past any backtick run in
// the body, so a body containing ``` cannot close it early.
func (d *doc) fence(lang, body string) {
	marker := "```"
	for strings.Contains(body, marker) {
		marker += "`"
	}
	d.write(marker + lang + "\n")
	d.write(body)
	if !strings.HasSuffix(body, "\n") {
		d.write("\n")
	}
	d.write(marker + "\n\n")
}

// mermaid writes a diagram as a Mermaid fence.
func (d *doc) mermaid(body string) {
	d.fence("mermaid", body)
}

// cell prepares text for a table cell: pipes escaped, line breaks collapsed.
func cell(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\n", " ")
	return strings.ReplaceAll(text, "|", `\|`)
}

// escapeText neutralises the characters that let a value from a plan or state
// (a for_each key, a tag, a reason) inject HTML or a link when the output is
// pasted into a pull request or issue.
func escapeText(text string) string {
	return strings.NewReplacer("<", "&lt;", "[", `\[`, "]", `\]`).Replace(text)
}

// code wraps text in inline code, choosing a delimiter longer than any
// backtick run inside it. Markdown reads nothing inside a code span, so this
// is how every value taken from the input is written. Text that starts or ends
// with a backtick is padded with a space, which the reader strips, so the
// backtick is not taken as part of the delimiter. Empty text stays empty
// rather than becoming “.
func code(text string) string {
	if text == "" {
		return ""
	}
	marker := "`"
	for strings.Contains(text, marker) {
		marker += "`"
	}
	if strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`") {
		text = " " + text + " "
	}
	return marker + text + marker
}

// inlineMarkup holds the characters that can start inline Markdown or HTML:
// emphasis, links and images, raw tags, entities and strikethrough. Escaping
// them leaves the text reading the same. Pipes are left to cell, which escapes
// them where they matter; escaping them here too would double the backslash.
var inlineMarkup = strings.NewReplacer(
	`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`,
	"<", `\<`, ">", `\>`, "&", `\&`, "~", `\~`,
)

// prose prepares text that mixes words with values from the input, such as a
// path or an error message, for a paragraph or a table cell. Line breaks are collapsed so no
// line can start a heading, list or HTML block, and inline markup is escaped.
func prose(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return inlineMarkup.Replace(strings.ReplaceAll(text, "\n", " "))
}

func mapStrings(values []string, f func(string) string) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = f(v)
	}
	return out
}

// plural appends an "s" to noun unless count is exactly one.
func plural(count int, noun string) string {
	if count == 1 {
		return noun
	}
	return noun + "s"
}

// moduleTitle names a module group the way the browser does: its label, led by
// the enclosing module's address when it is nested. Both are module addresses,
// whose instance keys can hold any text, so each is written as code. The root
// module's label is tiv's own name for it, not an address, so it stays plain.
func moduleTitle(parent, label string) string {
	if parent == "" && label == view.RootLabel {
		return label
	}
	if parent == "" {
		return code(label)
	}
	return code(parent) + " › " + code(label)
}

// metaLine is the line under a report's title: where it is about, which
// terraform built it, and when.
func metaLine(projectPath, terraformVersion string, generatedAt time.Time) string {
	parts := []string{code(projectPath)}
	if terraformVersion != "" {
		parts = append(parts, "terraform "+terraformVersion)
	}
	parts = append(parts, "generated "+generatedAt.Format("2006-01-02 15:04"))
	return strings.Join(parts, " · ")
}
