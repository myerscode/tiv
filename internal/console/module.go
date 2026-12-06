package console

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/myerscode/tiv/internal/ui"
	"github.com/myerscode/tiv/internal/view"
)

// This file owns the module reading of a report: one card per module, showing
// what it holds and, for a plan, what it is passed and declares. The modules
// are laid out by buildModuleLayout, so everything here is presentation.

// moduleCardLines builds a module card: the module's name, a summary of what it
// holds, and when expanded the resources themselves plus their wiring. A nested
// module leads with the module enclosing it, the way a resource card leads with
// its module, so the short name underneath still says where it sits.
func (m model) moduleCardLines(node *resource, rel relation) []string {
	labelW := cardText
	marker := ""
	if glyph := rel.glyph(); glyph != "" {
		marker = ui.Style.Arrow.Render(glyph) + " "
		labelW -= ansi.StringWidth(glyph) + 1
	}

	var lines []string
	if node.Parent != "" {
		lines = append(lines, ui.Style.Subtle.Render(truncateTo(node.Parent, cardText)))
	}
	lines = append(lines,
		marker+ui.Style.Strong.Render(truncateTo(node.Label, max(labelW, 4))),
		m.moduleSummary(node, cardText),
	)
	if !m.expanded[node.Address] {
		return lines
	}

	for _, member := range node.Members {
		if !m.nodeVisible(member) {
			continue
		}
		lines = append(lines, m.memberLine(member, cardText))
	}
	return append(lines, m.wiringLines(node, cardText)...)
}

// moduleSummary says what a module holds: its resources by kind in a state
// report, or what the plan will do to them. Only what the filters leave visible
// is counted, so the summary always describes the card below it. A module with
// nothing visible is never drawn, so there is always something to count.
func (m model) moduleSummary(node *resource, width int) string {
	const affectedKey = "affected"
	counts := map[string]int{}
	for _, member := range node.Members {
		if m.nodeVisible(member) {
			counts[member.facet()]++
			if member.Affected {
				// Counted apart from the unchanged: it is a no-op that a
				// change elsewhere reaches.
				counts[affectedKey]++
				counts[member.facet()]--
			}
		}
	}

	if !m.isPlan() {
		summary := fmt.Sprintf("%d %s", counts[modeManaged], modeNoun(modeManaged, counts[modeManaged]))
		if data := counts[modeData]; data > 0 {
			summary += fmt.Sprintf(" · %d %s", data, modeNoun(modeData, data))
		}
		return ui.Style.Muted.Render(truncateTo(summary, width))
	}

	// Each count is styled on its own so truncation keeps the colours of the
	// parts that survive. Unchanged comes last, after the actions, and only
	// shows when the toggle has revealed those resources.
	var parts []string
	for _, action := range slices.Concat(view.PlanActions, []string{view.ActionNoop, affectedKey}) {
		if counts[action] == 0 {
			continue
		}
		part := view.ActionSign(action) + strconv.Itoa(counts[action])
		if view.ActionSign(action) == "" {
			// A read and a no-op have no sign, so they say their name.
			part = fmt.Sprintf("%d %s", counts[action], actionNoun(action))
		}
		parts = append(parts, lipgloss.NewStyle().Foreground(ui.ActionColor(action)).Render(part))
	}
	return truncateTo(strings.Join(parts, " "), width)
}

// actionNoun names the actions that have no sign of their own.
func actionNoun(action string) string {
	if action == view.ActionNoop {
		return "unchanged"
	}
	return action
}

// memberLine renders one resource inside a module, marked the way it is marked
// everywhere else so the module view reads consistently with the others.
func (m model) memberLine(member *resource, width int) string {
	mark := m.nodeMark(member)
	styled := lipgloss.NewStyle().Foreground(m.facetColor(member.facet())).Render(mark)
	room := max(width-ansi.StringWidth(mark)-1, 4)
	return styled + " " + ui.Style.Subtle.Render(truncateTo(member.Label, room))
}

// wiringLines report what a module is passed and what it declares. Only a plan
// records either, so a state report shows nothing here.
func (m model) wiringLines(node *resource, width int) []string {
	var lines []string
	for _, wiring := range []struct {
		label string
		names []string
	}{
		{"inputs", node.Wiring.Inputs},
		{"outputs", node.Wiring.Outputs},
	} {
		if len(wiring.names) == 0 {
			continue
		}
		prefix := wiring.label + " "
		room := max(width-ansi.StringWidth(prefix), 4)
		lines = append(lines, ui.Style.Muted.Render(prefix)+
			ui.Style.Subtle.Render(truncateTo(strings.Join(wiring.names, ", "), room)))
	}
	return lines
}
