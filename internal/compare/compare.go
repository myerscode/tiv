// Package compare compares two plan reports: the resource changes the head plan
// adds, drops or makes differently from the base plan, and the output changes
// that differ. It answers what a change to the configuration does to the plan,
// working from the two reports alone; it runs nothing and reads no state.
package compare

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/myerscode/tiv/internal/view"
)

// Comparison is how the head plan differs from the base plan.
type Comparison struct {
	Base Side `json:"base"`
	Head Side `json:"head"`

	// Added are changes the head plans and the base does not.
	Added []Entry `json:"added"`
	// Removed are changes the base planned and the head no longer makes.
	Removed []Entry `json:"removed"`
	// Changed are changes both plan, with a different action or different
	// planned attribute values.
	Changed []Entry `json:"changed"`
	// Same counts the changes both plans make identically.
	Same int `json:"same"`

	Outputs []OutputEntry `json:"outputs"`

	// Warnings say when the comparison cannot be the whole story, because a
	// plan stopped on an error or covers only part of the configuration.
	Warnings []string `json:"warnings,omitempty"`
}

// Side describes one of the two plans.
type Side struct {
	Source   string `json:"source"`
	Add      int    `json:"add"`
	Change   int    `json:"change"`
	Destroy  int    `json:"destroy"`
	Replace  int    `json:"replace"`
	Complete bool   `json:"complete"`
	Errored  bool   `json:"errored"`
}

// Entry is one resource the two plans treat differently.
type Entry struct {
	Address string `json:"address"`
	// Base and Head are what each plan does to the resource, nil when that
	// plan leaves it alone.
	Base *Planned `json:"base"`
	Head *Planned `json:"head"`
	// Attributes lists the attributes the plans change differently, for a
	// resource both plans change and neither destroys.
	Attributes []Attribute `json:"attributes,omitempty"`
}

// Planned is what one plan does to a resource.
type Planned struct {
	Action      string `json:"action"`
	ActionLabel string `json:"action_label"`
}

// Attribute is one attribute the two plans change differently, by its path:
// nested attributes are joined with dots and list elements indexed, as in
// "ingress[0].cidr_blocks".
type Attribute struct {
	Path string `json:"path"`
	// Base and Head are the value each plan moves the attribute between, nil
	// when that plan leaves it alone.
	Base *Value `json:"base"`
	Head *Value `json:"head"`
}

// Value is an attribute's value before and after one plan applies.
type Value struct {
	Before string `json:"before"`
	After  string `json:"after"`

	sensitive bool // either side was masked
}

// OutputEntry is one root output the two plans change differently.
type OutputEntry struct {
	Name string       `json:"name"`
	Base *OutputValue `json:"base"`
	Head *OutputValue `json:"head"`
}

// OutputValue is what one plan does to an output.
type OutputValue struct {
	ActionLabel string `json:"action_label"`
	Before      string `json:"before"`
	After       string `json:"after"`
}

// Plans compares head against base. Both must be plan reports; their sources
// name them in the result.
func Plans(base, head *view.Report, baseSource, headSource string) (*Comparison, error) {
	if base == nil || base.Plan == nil || head == nil || head.Plan == nil {
		return nil, errors.New("comparing plans: both reports must be plans")
	}
	c := &Comparison{
		Base:    side(base.Plan, baseSource),
		Head:    side(head.Plan, headSource),
		Added:   []Entry{},
		Removed: []Entry{},
		Changed: []Entry{},
		Outputs: []OutputEntry{},
	}
	c.Warnings = append(warnings("base", base.Plan), warnings("head", head.Plan)...)

	masked := 0
	baseChanges, headChanges := changes(base.Plan), changes(head.Plan)
	for _, address := range unionKeys(baseChanges, headChanges) {
		b, inBase := baseChanges[address]
		h, inHead := headChanges[address]
		switch {
		case !inBase:
			c.Added = append(c.Added, Entry{Address: address, Head: planned(h)})
		case !inHead:
			c.Removed = append(c.Removed, Entry{Address: address, Base: planned(b)})
		default:
			// A plan that destroys the resource sets none of its attributes, so
			// the action alone says how the plans differ.
			var attributes []Attribute
			if b.Action != view.ActionDelete && h.Action != view.ActionDelete {
				var hidden int
				attributes, hidden = compareAttributes(b.Rows, h.Rows)
				masked += hidden
			}
			if b.Action == h.Action && len(attributes) == 0 {
				c.Same++
				continue
			}
			c.Changed = append(c.Changed, Entry{Address: address, Base: planned(b), Head: planned(h), Attributes: attributes})
		}
	}

	if masked > 0 {
		c.Warnings = append(c.Warnings, fmt.Sprintf(
			"%d sensitive attribute value(s) are masked in both plans, so a difference between them cannot be seen", masked))
	}
	c.Outputs = compareOutputs(base.Plan.Outputs, head.Plan.Outputs)
	return c, nil
}

// Differs reports whether the plans differ at all.
func (c *Comparison) Differs() bool {
	return len(c.Added)+len(c.Removed)+len(c.Changed)+len(c.Outputs) > 0
}

func side(pv *view.PlanView, source string) Side {
	return Side{
		Source: source, Add: pv.Add, Change: pv.Change, Destroy: pv.Destroy, Replace: pv.Replace,
		Complete: pv.Complete, Errored: pv.Errored,
	}
}

// warnings says why a plan cannot settle the comparison: a change missing from
// a partial or errored plan may still be needed.
func warnings(name string, pv *view.PlanView) []string {
	switch {
	case pv.Errored:
		return []string{"the " + name + " plan stopped on an error, so changes missing from it may still be needed"}
	case !pv.Complete:
		return []string{"the " + name + " plan is partial (-target or -exclude), so changes missing from it may still be needed"}
	}
	return nil
}

// changes indexes a plan's planned resource changes by address.
func changes(pv *view.PlanView) map[string]view.ResourceChange {
	byAddress := map[string]view.ResourceChange{}
	for _, module := range pv.Modules {
		for _, change := range module.Changes {
			byAddress[change.Address] = change
		}
	}
	return byAddress
}

func planned(change view.ResourceChange) *Planned {
	return &Planned{Action: change.Action, ActionLabel: change.ActionLabel}
}

// compareAttributes lists the attributes two diffs of one resource change
// differently, by path. masked counts the attributes both diffs mask: they
// compare equal as text whatever the secret behind them, so the caller warns.
func compareAttributes(base, head []view.AttrDiff) (out []Attribute, masked int) {
	baseValues, headValues := map[string]Value{}, map[string]Value{}
	flatten("", base, baseValues)
	flatten("", head, headValues)

	for _, path := range unionKeys(baseValues, headValues) {
		b, inBase := baseValues[path]
		h, inHead := headValues[path]
		if inBase && inHead && b == h {
			if b.sensitive {
				masked++
			}
			continue
		}
		attribute := Attribute{Path: path}
		if inBase {
			attribute.Base = &b
		}
		if inHead {
			attribute.Head = &h
		}
		out = append(out, attribute)
	}
	return out, masked
}

// flatten records each leaf of an attribute diff by its path. A plan that
// leaves an attribute alone hides it from an update's diff, so a leaf present
// in only one diff is an attribute only that plan changes.
func flatten(prefix string, rows []view.AttrDiff, out map[string]Value) {
	for _, row := range rows {
		path := row.Name
		if prefix != "" {
			if strings.HasPrefix(row.Name, "[") {
				path = prefix + row.Name
			} else {
				path = prefix + "." + row.Name
			}
		}
		if len(row.Children) > 0 {
			flatten(path, row.Children, out)
			continue
		}
		out[path] = Value{Before: row.Before, After: row.After, sensitive: row.Sensitive}
	}
}

// compareOutputs lists the root outputs the plans change differently.
func compareOutputs(base, head []view.OutputChange) []OutputEntry {
	index := func(outputs []view.OutputChange) map[string]OutputValue {
		byName := map[string]OutputValue{}
		for _, o := range outputs {
			byName[o.Name] = OutputValue{ActionLabel: o.ActionLabel, Before: o.Before, After: o.After}
		}
		return byName
	}
	baseOutputs, headOutputs := index(base), index(head)

	out := []OutputEntry{}
	for _, name := range unionKeys(baseOutputs, headOutputs) {
		b, inBase := baseOutputs[name]
		h, inHead := headOutputs[name]
		if inBase && inHead && b == h {
			continue
		}
		entry := OutputEntry{Name: name}
		if inBase {
			entry.Base = &b
		}
		if inHead {
			entry.Head = &h
		}
		out = append(out, entry)
	}
	return out
}

// unionKeys returns the keys of both maps, sorted, so every list in a
// comparison comes out in the same order for the same plans.
func unionKeys[V any](a, b map[string]V) []string {
	seen := make(map[string]bool, len(a)+len(b))
	for k := range a {
		seen[k] = true
	}
	for k := range b {
		seen[k] = true
	}
	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
