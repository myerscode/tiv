package view

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	tfjson "github.com/hashicorp/terraform-json"
)

// The text shown in place of a value that must not or cannot be shown.
const (
	maskedValue  = "(sensitive)"
	unknownValue = "(known after apply)"
)

// buildDiff computes the attribute tree for a resource change. Updates and
// replaces keep only what changes and count the rest, so the tree reads the way
// terraform plan prints: what moves, and how much was left alone. Creates and
// deletes show everything.
func buildDiff(change *tfjson.Change, action string) ([]AttrDiff, int) {
	b := diffBuilder{
		hideUnchanged: action == ActionUpdate || action == ActionReplace,
		forces:        replacePaths(change.ReplacePaths),
	}
	root, _ := b.node("", "", change.Before, change.After, change.AfterUnknown, change.BeforeSensitive, change.AfterSensitive)
	if root.Children == nil {
		root.Children = []AttrDiff{}
	}
	return root.Children, root.HiddenUnchanged
}

// buildAttributes renders a state resource's attribute values as a tree,
// masking sensitive ones.
func buildAttributes(r *tfjson.StateResource) []Attr {
	root, _ := attrNode("", r.AttributeValues, rawToAny(r.SensitiveValues))
	if root.Children == nil {
		root.Children = []Attr{}
	}
	return root.Children
}

// diffBuilder carries what every node of one change's diff needs to know.
type diffBuilder struct {
	hideUnchanged bool
	forces        map[string]bool // paths named by replace_paths
}

// node diffs one value. The markers mirror the value's shape with true at what
// is unknown or sensitive, or are true outright for a whole subtree. ok is
// false when there is nothing to show: the value is absent on both sides.
func (b diffBuilder) node(name, path string, before, after, unknown, beforeSensitive, afterSensitive any) (AttrDiff, bool) {
	d := AttrDiff{Name: name, ForcesReplace: b.forces[path]}

	switch {
	case isTrue(unknown):
		// Decided at apply, whatever shape it has.
		d.Before = renderSide(before, isTrue(beforeSensitive), &d)
		d.After = unknownValue
		d.Unknown, d.Changed = true, true
		return d, true
	case isTrue(beforeSensitive) || isTrue(afterSensitive):
		// Masked whole: even the shape of a secret says too much.
		d.Before = renderSide(before, isTrue(beforeSensitive), &d)
		d.After = renderSide(after, isTrue(afterSensitive), &d)
		d.Changed = d.Before != d.After
		return d, before != nil || after != nil
	}

	members, isContainer := memberKeys(before, after, unknown)
	if !isContainer || len(members) == 0 {
		// A scalar, or an empty object or list, which has no members to walk and
		// so compares as its literal.
		if before == nil && after == nil {
			return d, false
		}
		d.Before, d.After = renderValue(before), renderValue(after)
		d.Changed = d.Before != d.After
		return d, true
	}

	for _, m := range members {
		child, ok := b.node(m.name, m.path(path), m.at(before), m.at(after), m.at(unknown), m.at(beforeSensitive), m.at(afterSensitive))
		if !ok {
			continue
		}
		if child.Changed {
			d.Changed = true
		}
		if b.hideUnchanged && !child.Changed {
			d.HiddenUnchanged++
			continue
		}
		d.Children = append(d.Children, child)
	}
	return d, len(d.Children) > 0 || d.HiddenUnchanged > 0
}

// renderSide renders one side of a leaf, masking it when marked sensitive and
// recording the mask on the node.
func renderSide(value any, sensitive bool, d *AttrDiff) string {
	if value == nil {
		return ""
	}
	if sensitive {
		d.Sensitive = true
		return maskedValue
	}
	return renderValue(value)
}

// attrNode is node's counterpart for a value with no other side.
func attrNode(name string, value, sensitive any) (Attr, bool) {
	a := Attr{Name: name}
	if value == nil {
		return a, false
	}
	if isTrue(sensitive) {
		a.Value, a.Sensitive = maskedValue, true
		return a, true
	}
	members, isContainer := memberKeys(value, nil, nil)
	if !isContainer || len(members) == 0 {
		a.Value = renderValue(value)
		return a, true
	}
	for _, m := range members {
		if child, ok := attrNode(m.name, m.at(value), m.at(sensitive)); ok {
			a.Children = append(a.Children, child)
		}
	}
	return a, len(a.Children) > 0
}

// member addresses one member of a container on every side of a diff and in
// its marker structures: a map key, or a list index.
type member struct {
	name  string // the key, or "[i]" for a list element
	key   string
	index int
	list  bool
}

// memberKeys lists the members of a value that is an object or a list on
// either side, in a stable order: object keys sorted, list elements by index.
// Members named only by the unknown marker count too, since a value can be
// unknown without appearing in after. isContainer is false for scalars and
// for sides that disagree about the shape, which then compare as literals.
func memberKeys(before, after, unknown any) ([]member, bool) {
	kind := containerKind(before, after)
	if kind == "" && before == nil && after == nil {
		kind = containerKind(unknown)
	}

	switch kind {
	case "map":
		keys := map[string]bool{}
		for _, value := range []any{before, after, unknown} {
			if typed, ok := value.(map[string]any); ok {
				for key := range typed {
					keys[key] = true
				}
			}
		}
		sorted := make([]string, 0, len(keys))
		for key := range keys {
			sorted = append(sorted, key)
		}
		sort.Strings(sorted)
		members := make([]member, 0, len(sorted))
		for _, key := range sorted {
			members = append(members, member{name: key, key: key})
		}
		return members, true
	case "list":
		length := 0
		for _, value := range []any{before, after, unknown} {
			if typed, ok := value.([]any); ok {
				length = max(length, len(typed))
			}
		}
		members := make([]member, 0, length)
		for i := range length {
			members = append(members, member{name: "[" + strconv.Itoa(i) + "]", index: i, list: true})
		}
		return members, true
	default:
		return nil, false
	}
}

// containerKind is "map" or "list" when every present value is that kind, and
// "" when any is a scalar or the kinds disagree.
func containerKind(values ...any) string {
	kind := ""
	for _, value := range values {
		var k string
		switch value.(type) {
		case map[string]any:
			k = "map"
		case []any:
			k = "list"
		case nil:
			continue
		default:
			return ""
		}
		if kind != "" && kind != k {
			return ""
		}
		kind = k
	}
	return kind
}

// path is the node path this member has under parent, in the notation
// replace_paths uses: dotted keys and bracketed indexes.
func (m member) path(parent string) string {
	if m.list {
		return parent + "[" + strconv.Itoa(m.index) + "]"
	}
	return joinKey(parent, m.key)
}

// at picks this member out of a value or marker. A bool marker covers every
// member, so it passes through.
func (m member) at(value any) any {
	switch typed := value.(type) {
	case bool:
		return typed
	case map[string]any:
		if !m.list {
			return typed[m.key]
		}
	case []any:
		if m.list && m.index < len(typed) {
			return typed[m.index]
		}
	}
	return nil
}

// isTrue reads a marker: true marks the value, and everything under it.
func isTrue(marker any) bool {
	b, ok := marker.(bool)
	return ok && b
}

// replacePaths turns a change's replace_paths, each a list of map keys and
// list indexes, into the paths node names nodes by.
func replacePaths(paths []any) map[string]bool {
	out := map[string]bool{}
	for _, raw := range paths {
		steps, ok := raw.([]any)
		if !ok {
			continue
		}
		path := ""
		for _, step := range steps {
			switch s := step.(type) {
			case string:
				path = joinKey(path, s)
			case float64:
				path += "[" + strconv.Itoa(int(s)) + "]"
			}
		}
		if path != "" {
			out[path] = true
		}
	}
	return out
}

func joinKey(prefix, key string) string {
	if prefix == "" {
		return key
	}
	return prefix + "." + key
}

// renderValue renders a leaf value for display: bare strings unquoted,
// everything else as compact JSON.
func renderValue(value any) string {
	if value == nil {
		return ""
	}
	if s, ok := value.(string); ok {
		return s
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%v", value)
	}
	rendered := string(encoded)
	if runes := []rune(rendered); len(runes) > 200 {
		rendered = string(runes[:200]) + "…"
	}
	return rendered
}

// rawToAny decodes a raw JSON message into a generic value, returning nil
// when empty or invalid.
func rawToAny(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil
	}
	return value
}

// moduleOf returns the module address of a resource address, "" for root.
func moduleOf(address string) string {
	parts := strings.Split(address, ".")
	i := 0
	for i+1 < len(parts) && parts[i] == "module" {
		i += 2
	}
	if i == 0 {
		return ""
	}
	return strings.Join(parts[:i], ".")
}
