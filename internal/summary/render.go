package summary

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/myerscode/tiv/internal/ui"
)

// Section is one part of the summary the way its renderers show it: a title
// over labelled lines, or over the note that says why the source was
// unavailable. The text renderer prints it to the terminal and the Markdown
// renderer writes it as a table, so what the summary says is decided once,
// here.
type Section struct {
	Title string
	// Note is set, and Lines empty, when the section's source was unavailable.
	Note  string
	Lines []Line
}

// Line is one labelled fact in a section, such as "Resources" and "33, 4 data
// sources". Warn marks the plan's warning that it is not the whole story,
// which renderers set apart from the facts.
type Line struct {
	Label string
	Value string
	Warn  bool
}

// Sections lays the summary out as its renderers show it: state, plan and
// configuration in that order, each with the lines its source supports.
func (s *Summary) Sections() []Section {
	return []Section{s.stateSection(), s.planSection(), s.hclSection()}
}

func (s *Summary) stateSection() Section {
	section := Section{Title: "State"}
	st := s.State
	if st == nil {
		section.Note = s.StateNote
		return section
	}
	add := section.add

	source := st.Source
	if st.Path != "" {
		source = fmt.Sprintf("%s (%s)", st.Source, st.Path)
	}
	add("Source", source)
	if st.BackendLocation != "" {
		add("Location", st.BackendLocation)
	}
	if st.LastModified != nil {
		add("Updated", st.LastModified.Format("2006-01-02 15:04:05"))
	}
	if st.TerraformVersion != "" {
		add("Terraform", st.TerraformVersion)
	}
	if st.Serial > 0 {
		add("Serial", strconv.FormatUint(st.Serial, 10))
	}
	resources := strconv.Itoa(st.ManagedCount)
	if st.DataCount > 0 {
		resources += fmt.Sprintf(", %d %s", st.DataCount, ui.Plural(st.DataCount, "data source"))
	}
	add("Resources", resources)
	if len(st.ByProvider) > 0 {
		add("Providers", formatCounts(st.ByProvider))
	}
	if len(st.Modules) > 0 {
		add("Modules", strings.Join(st.Modules, ", "))
	}
	if len(st.Outputs) > 0 {
		add("Outputs", fmt.Sprintf("%d (%s)", len(st.Outputs), strings.Join(st.Outputs, ", ")))
	}
	return section
}

func (s *Summary) planSection() Section {
	section := Section{Title: "Plan"}
	p := s.Plan
	if p == nil {
		section.Note = s.PlanNote
		return section
	}
	add := section.add

	// A plan that is not the whole story says so before its numbers.
	switch {
	case p.Errored:
		section.Lines = append(section.Lines, Line{Label: "Warning", Warn: true,
			Value: "planning stopped on an error; this plan is incomplete and cannot be applied"})
	case !p.Complete:
		section.Lines = append(section.Lines, Line{Label: "Warning", Warn: true,
			Value: "partial plan (-target or -exclude); it covers part of the configuration"})
	}
	add("Source", p.Source)
	changes := fmt.Sprintf("%d to add, %d to change, %d to destroy", p.Add, p.Change, p.Destroy)
	if p.Replace > 0 {
		changes += fmt.Sprintf(", %d to replace", p.Replace)
	}
	// A read is an action, not a no-op.
	if p.Read > 0 {
		changes += fmt.Sprintf(", %d to read", p.Read)
	}
	if p.Unchanged > 0 {
		changes += fmt.Sprintf(" (%d unchanged)", p.Unchanged)
	}
	add("Changes", changes)
	if len(p.Drifted) > 0 {
		add("Drifted", fmt.Sprintf("%d changed outside Terraform — %s", len(p.Drifted), strings.Join(p.Drifted, ", ")))
	}
	if len(p.Moved) > 0 {
		moves := make([]string, 0, len(p.Moved))
		for _, move := range p.Moved {
			moves = append(moves, move.From+" → "+move.To)
		}
		add("Moved", fmt.Sprintf("%d — %s", len(moves), strings.Join(moves, ", ")))
	}
	if len(p.Affected) > 0 {
		affected := make([]string, 0, len(p.Affected))
		for _, a := range p.Affected {
			affected = append(affected, a.Address+" (uses "+strings.Join(a.Uses, ", ")+")")
		}
		add("Affected", fmt.Sprintf("%d untouched but using a changed resource — %s", len(affected), strings.Join(affected, "; ")))
	}
	if outputs := formatOutputChanges(p.OutputsByAction); outputs != "" {
		add("Outputs", outputs)
	}
	return section
}

func (s *Summary) hclSection() Section {
	section := Section{Title: "Configuration (HCL)"}
	h := s.HCL
	if h == nil {
		section.Note = s.HCLNote
		return section
	}
	add := section.add

	add("Path", h.Path)
	if len(h.RequiredCore) > 0 {
		add("Terraform", "required "+strings.Join(h.RequiredCore, ", "))
	}
	resources := strconv.Itoa(h.ManagedCount)
	if h.DataCount > 0 {
		resources += fmt.Sprintf(", %d %s", h.DataCount, ui.Plural(h.DataCount, "data source"))
	}
	add("Resources", resources)
	if len(h.ByType) > 0 {
		add("Types", formatCounts(h.ByType))
	}
	if len(h.RequiredProviders) > 0 {
		add("Providers", formatProviders(h.RequiredProviders))
	}
	if len(h.ModuleCalls) > 0 {
		calls := make([]string, 0, len(h.ModuleCalls))
		for _, call := range h.ModuleCalls {
			calls = append(calls, fmt.Sprintf("%s (%s)", call.Name, call.Source))
		}
		add("Modules", fmt.Sprintf("%d called — %s", len(calls), strings.Join(calls, ", ")))
	}
	if len(h.Variables) > 0 {
		required := 0
		for _, v := range h.Variables {
			if v.Required {
				required++
			}
		}
		add("Variables", fmt.Sprintf("%d (%d required)", len(h.Variables), required))
	}
	if len(h.Outputs) > 0 {
		add("Outputs", strconv.Itoa(len(h.Outputs)))
	}
	return section
}

// add appends one labelled line.
func (s *Section) add(label, value string) {
	s.Lines = append(s.Lines, Line{Label: label, Value: value})
}

// Render prints the summary as human-readable text.
func (s *Summary) Render() {
	warn := ui.Style.Unknown
	if s.Plan != nil && s.Plan.Errored {
		warn = ui.Style.Removed
	}
	for _, section := range s.Sections() {
		ui.Header("%s", section.Title)
		if section.Note != "" {
			ui.Println("%s", ui.Style.Muted.Render(section.Note))
			continue
		}
		for _, line := range section.Lines {
			ui.Label("%s:", line.Label)
			if line.Warn {
				ui.Println("%s", warn.Render(line.Value))
			} else {
				ui.Println("%s", line.Value)
			}
		}
	}
}

// formatOutputChanges renders what a plan does to its outputs in the words the
// Changes line uses: "1 to add, 2 to change (4 unchanged)", naming the changed
// ones. It is "" when the plan records no outputs at all.
func formatOutputChanges(byAction map[string][]string) string {
	var parts, names []string
	for _, action := range []struct{ key, verb string }{
		{"create", "add"}, {"update", "change"}, {"delete", "destroy"}, {"replace", "replace"},
	} {
		if outputs := byAction[action.key]; len(outputs) > 0 {
			parts = append(parts, fmt.Sprintf("%d to %s", len(outputs), action.verb))
			names = append(names, outputs...)
		}
	}
	text := strings.Join(parts, ", ")
	if len(names) > 0 {
		sort.Strings(names)
		text += " — " + strings.Join(names, ", ")
	}
	if unchanged := len(byAction["no-op"]); unchanged > 0 {
		if text == "" {
			return fmt.Sprintf("%d unchanged", unchanged)
		}
		text += fmt.Sprintf(" (%d unchanged)", unchanged)
	}
	return text
}

// formatCounts renders a count map as "aws (11), random (1)", sorted by
// count descending then name.
func formatCounts(counts map[string]int) string {
	type entry struct {
		name  string
		count int
	}
	entries := make([]entry, 0, len(counts))
	for name, count := range counts {
		entries = append(entries, entry{name, count})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].count != entries[j].count {
			return entries[i].count > entries[j].count
		}
		return entries[i].name < entries[j].name
	})

	parts := make([]string, len(entries))
	for i, e := range entries {
		parts[i] = fmt.Sprintf("%s (%d)", e.name, e.count)
	}
	return strings.Join(parts, ", ")
}

// formatProviders renders provider requirements as
// "aws (hashicorp/aws >= 5.0), random (hashicorp/random)".
func formatProviders(providers map[string]ProviderRequirement) string {
	keys := make([]string, 0, len(providers))
	for name := range providers {
		keys = append(keys, name)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, name := range keys {
		req := providers[name]
		detail := req.Source
		if len(req.VersionConstraints) > 0 {
			if detail != "" {
				detail += " "
			}
			detail += strings.Join(req.VersionConstraints, ", ")
		}
		if detail == "" {
			parts = append(parts, name)
		} else {
			parts = append(parts, fmt.Sprintf("%s (%s)", name, detail))
		}
	}
	return strings.Join(parts, ", ")
}

func sortedKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
