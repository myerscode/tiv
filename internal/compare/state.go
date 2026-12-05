package compare

import (
	"errors"
	"fmt"
	"strings"

	"github.com/myerscode/tiv/internal/view"
)

// StateComparison is how the head state differs from the base state: the
// infrastructure that changed between two snapshots.
type StateComparison struct {
	Base StateSide `json:"base"`
	Head StateSide `json:"head"`

	// Added are resources only the head state holds.
	Added []StateEntry `json:"added"`
	// Removed are resources only the base state holds.
	Removed []StateEntry `json:"removed"`
	// Changed are resources both states hold, with different attribute values.
	Changed []StateEntry `json:"changed"`
	// Same counts the resources both states hold with identical attributes.
	Same int `json:"same"`

	Outputs []StateOutput `json:"outputs"`

	// Warnings say when the comparison cannot be the whole story.
	Warnings []string `json:"warnings,omitempty"`
}

// StateSide describes one of the two states.
type StateSide struct {
	Source           string `json:"source"`
	TerraformVersion string `json:"terraform_version,omitempty"`
	Managed          int    `json:"managed"`
	Data             int    `json:"data"`
}

// StateEntry is one resource the two states hold differently.
type StateEntry struct {
	Address string `json:"address"`
	// Attributes lists the attributes whose values differ, for a resource both
	// states hold.
	Attributes []StateAttribute `json:"attributes,omitempty"`
}

// StateAttribute is one attribute whose value differs between the states, by
// its path: nested attributes are joined with dots and list elements indexed,
// as in "ingress[0].cidr_blocks". Base and Head are nil when that state has no
// such attribute.
type StateAttribute struct {
	Path string  `json:"path"`
	Base *string `json:"base"`
	Head *string `json:"head"`
}

// StateOutput is one root output whose value differs between the states, nil
// on a side that does not have it.
type StateOutput struct {
	Name string  `json:"name"`
	Base *string `json:"base"`
	Head *string `json:"head"`
}

// stateValue is an attribute value as a state shows it. Sensitive values are
// masked, so two masked values compare equal whatever the secret behind them.
type stateValue struct {
	value     string
	sensitive bool
}

// States compares head against base. Both must be state reports; their sources
// name them in the result.
func States(base, head *view.Report, baseSource, headSource string) (*StateComparison, error) {
	if base == nil || base.State == nil || head == nil || head.State == nil {
		return nil, errors.New("comparing states: both reports must be states")
	}
	c := &StateComparison{
		Base:    stateSide(base, baseSource),
		Head:    stateSide(head, headSource),
		Added:   []StateEntry{},
		Removed: []StateEntry{},
		Changed: []StateEntry{},
		Outputs: []StateOutput{},
	}

	masked := 0
	baseResources, headResources := resources(base.State), resources(head.State)
	for _, address := range unionKeys(baseResources, headResources) {
		b, inBase := baseResources[address]
		h, inHead := headResources[address]
		switch {
		case !inBase:
			c.Added = append(c.Added, StateEntry{Address: address})
		case !inHead:
			c.Removed = append(c.Removed, StateEntry{Address: address})
		default:
			attributes, hidden := compareStateAttributes(b.Attributes, h.Attributes)
			masked += hidden
			if len(attributes) == 0 {
				c.Same++
				continue
			}
			c.Changed = append(c.Changed, StateEntry{Address: address, Attributes: attributes})
		}
	}
	var hiddenOutputs int
	c.Outputs, hiddenOutputs = compareStateOutputs(base.State.Outputs, head.State.Outputs)
	masked += hiddenOutputs

	if masked > 0 {
		c.Warnings = append(c.Warnings, fmt.Sprintf(
			"%d sensitive value(s) are masked in both states, so a difference between them cannot be seen", masked))
	}
	return c, nil
}

// Differs reports whether the states differ at all.
func (c *StateComparison) Differs() bool {
	return len(c.Added)+len(c.Removed)+len(c.Changed)+len(c.Outputs) > 0
}

func stateSide(r *view.Report, source string) StateSide {
	return StateSide{Source: source, TerraformVersion: r.TerraformVersion, Managed: r.State.Managed, Data: r.State.Data}
}

// resources indexes a state's resources by address.
func resources(sv *view.StateView) map[string]view.StateResource {
	byAddress := map[string]view.StateResource{}
	for _, module := range sv.Modules {
		for _, resource := range module.Resources {
			byAddress[resource.Address] = resource
		}
	}
	return byAddress
}

// compareStateAttributes lists the attributes whose values differ, by path.
// masked counts the attributes both states mask, which the caller warns about.
func compareStateAttributes(base, head []view.Attr) (out []StateAttribute, masked int) {
	baseValues, headValues := map[string]stateValue{}, map[string]stateValue{}
	flattenState("", base, baseValues)
	flattenState("", head, headValues)

	for _, path := range unionKeys(baseValues, headValues) {
		b, inBase := baseValues[path]
		h, inHead := headValues[path]
		if inBase && inHead && b == h {
			if b.sensitive {
				masked++
			}
			continue
		}
		attribute := StateAttribute{Path: path}
		if inBase {
			attribute.Base = &b.value
		}
		if inHead {
			attribute.Head = &h.value
		}
		out = append(out, attribute)
	}
	return out, masked
}

// flattenState records each leaf of an attribute tree by its path, joining
// names the way flatten does for plans.
func flattenState(prefix string, attrs []view.Attr, out map[string]stateValue) {
	for _, a := range attrs {
		path := a.Name
		if prefix != "" {
			if strings.HasPrefix(a.Name, "[") {
				path = prefix + a.Name
			} else {
				path = prefix + "." + a.Name
			}
		}
		if len(a.Children) > 0 {
			flattenState(path, a.Children, out)
			continue
		}
		out[path] = stateValue{value: a.Value, sensitive: a.Sensitive}
	}
}

// compareStateOutputs lists the root outputs whose values differ.
func compareStateOutputs(base, head []view.Output) (out []StateOutput, masked int) {
	index := func(outputs []view.Output) map[string]stateValue {
		byName := map[string]stateValue{}
		for _, o := range outputs {
			byName[o.Name] = stateValue{value: o.Value, sensitive: o.Sensitive}
		}
		return byName
	}
	baseOutputs, headOutputs := index(base), index(head)

	out = []StateOutput{}
	for _, name := range unionKeys(baseOutputs, headOutputs) {
		b, inBase := baseOutputs[name]
		h, inHead := headOutputs[name]
		if inBase && inHead && b == h {
			if b.sensitive {
				masked++
			}
			continue
		}
		entry := StateOutput{Name: name}
		if inBase {
			entry.Base = &b.value
		}
		if inHead {
			entry.Head = &h.value
		}
		out = append(out, entry)
	}
	return out, masked
}

// DescribeState is an attribute or output value in one state, or that the
// state has none.
func DescribeState(v *string) string {
	if v == nil {
		return "(absent)"
	}
	return *v
}
