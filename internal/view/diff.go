package view

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	tfjson "github.com/hashicorp/terraform-json"
)

// buildDiff computes the attribute rows for a resource change. Updates and
// replaces return only changed attributes plus a count of hidden unchanged
// ones. Creates and deletes return everything.
func buildDiff(change *tfjson.Change, action string) ([]AttrDiff, int) {
	before := flatten(change.Before)
	after := flatten(change.After)
	unknown := flattenTruthy(change.AfterUnknown)
	sensitiveBefore := flattenTruthy(change.BeforeSensitive)
	sensitiveAfter := flattenTruthy(change.AfterSensitive)

	keys := map[string]bool{}
	for k := range before {
		keys[k] = true
	}
	for k := range after {
		keys[k] = true
	}
	for k := range unknown {
		keys[k] = true
	}

	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)

	rows := make([]AttrDiff, 0, len(sorted))
	hidden := 0

	for _, key := range sorted {
		row := AttrDiff{
			Name:    key,
			Before:  before[key],
			After:   after[key],
			Unknown: unknown[key],
		}

		if sensitiveBefore[key] && row.Before != "" {
			row.Before = "(sensitive)"
			row.Sensitive = true
		}
		if sensitiveAfter[key] && row.After != "" {
			row.After = "(sensitive)"
			row.Sensitive = true
		}
		if row.Unknown {
			row.After = "(known after apply)"
		}

		row.Changed = row.Before != row.After || row.Unknown

		// Updates and replaces only show what changes.
		if (action == "update" || action == "replace") && !row.Changed {
			hidden++
			continue
		}
		rows = append(rows, row)
	}

	return rows, hidden
}

// buildAttributes renders a state resource's attribute values, masking
// sensitive ones.
func buildAttributes(r *tfjson.StateResource) []Attr {
	values := flatten(r.AttributeValues)
	sensitive := flattenTruthy(rawToAny(r.SensitiveValues))

	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	attrs := make([]Attr, 0, len(keys))
	for _, key := range keys {
		attr := Attr{Name: key, Value: values[key]}
		if sensitive[key] {
			attr.Value = "(sensitive)"
			attr.Sensitive = true
		}
		attrs = append(attrs, attr)
	}
	return attrs
}

// flatten converts a nested value into dotted-key rows with rendered leaf
// values. Maps recurse. Everything else, lists included, renders as a
// compact JSON literal.
func flatten(value any) map[string]string {
	out := map[string]string{}
	flattenInto("", value, out)
	return out
}

func flattenInto(prefix string, value any, out map[string]string) {
	switch typed := value.(type) {
	case nil:
		return
	case map[string]any:
		if len(typed) == 0 && prefix != "" {
			out[prefix] = "{}"
			return
		}
		for key, nested := range typed {
			flattenInto(joinKey(prefix, key), nested, out)
		}
	default:
		if prefix == "" {
			return
		}
		out[prefix] = renderValue(value)
	}
}

// flattenTruthy flattens a sensitivity/unknown marker structure into the
// set of dotted keys that are marked true. A marker can be true for a whole
// subtree, which marks the subtree root key.
func flattenTruthy(value any) map[string]bool {
	out := map[string]bool{}
	flattenTruthyInto("", value, out)
	return out
}

func flattenTruthyInto(prefix string, value any, out map[string]bool) {
	switch typed := value.(type) {
	case bool:
		if typed && prefix != "" {
			out[prefix] = true
		}
	case map[string]any:
		for key, nested := range typed {
			flattenTruthyInto(joinKey(prefix, key), nested, out)
		}
	case []any:
		// A list marker applies to the whole list key.
		for _, nested := range typed {
			if b, ok := nested.(bool); ok && b && prefix != "" {
				out[prefix] = true
			}
		}
	}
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
	if s, ok := value.(string); ok {
		return s
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%v", value)
	}
	rendered := string(encoded)
	if len(rendered) > 200 {
		rendered = rendered[:200] + "…"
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

// shortAddress trims module prefixes from a resource address for display
// inside its module group.
func shortAddress(address, moduleAddress string) string {
	if moduleAddress == "" {
		return address
	}
	return strings.TrimPrefix(address, moduleAddress+".")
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
