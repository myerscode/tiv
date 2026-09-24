package fixtures

import (
	"fmt"
	"testing"

	tfjson "github.com/hashicorp/terraform-json"
)

// LargeState builds a state with about n resources for scale tests: enough
// that a report or a console frame is dominated by volume rather than by any
// one shape. It is deterministic, so two calls with the same n build the same
// state, and it is not stored in the repository because it is cheap to build
// and large to keep.
//
// The layout is regular on purpose. Resources are spread over modules of
// moduleSize, each module holds a chain of dependencies so the layered layout
// gets some depth, every tenth resource is a data source, every eighth is a
// count instance, and every twelfth is a for_each instance.
func LargeState(tb testing.TB, n int) []byte {
	tb.Helper()
	root := &tfjson.StateModule{}
	modules := map[string]*tfjson.StateModule{"": root}

	for i := range n {
		module := largeModule(i)
		if _, ok := modules[module]; !ok {
			child := &tfjson.StateModule{Address: module}
			modules[module] = child
			root.ChildModules = append(root.ChildModules, child)
		}
		address := largeAddress(i, module)
		r := Resource(address, map[string]any{
			"id":   fmt.Sprintf("id-%06d", i),
			"name": fmt.Sprintf("resource-%d", i),
			"tags": map[string]any{"app": "brew-and-bean", "tier": fmt.Sprintf("t%d", i%4)},
		}, largeDeps(i)...)
		modules[module].Resources = append(modules[module].Resources, r)
	}

	outputs := map[string]*tfjson.StateOutput{}
	for i := range 5 {
		outputs[fmt.Sprintf("output_%d", i)] = &tfjson.StateOutput{Value: fmt.Sprintf("value-%d", i)}
	}
	return State(tb, root, outputs)
}

// LargePlan builds a plan touching about n resources: a quarter created, a
// quarter updated, a few deleted and replaced, the rest left alone. Same
// determinism and layout as LargeState.
func LargePlan(tb testing.TB, n int) []byte {
	tb.Helper()
	changes := make([]*tfjson.ResourceChange, 0, n)
	for i := range n {
		module := largeModule(i)
		address := largeAddress(i, module)
		before := map[string]any{"id": fmt.Sprintf("id-%06d", i), "name": fmt.Sprintf("resource-%d", i), "tier": "old"}
		after := map[string]any{"id": fmt.Sprintf("id-%06d", i), "name": fmt.Sprintf("resource-%d", i), "tier": "new"}
		var rc *tfjson.ResourceChange
		switch i % 8 {
		case 0, 1:
			rc = Change(address, tfjson.Actions{tfjson.ActionCreate}, nil, after)
		case 2, 3:
			rc = Change(address, tfjson.Actions{tfjson.ActionUpdate}, before, after)
		case 4:
			rc = Change(address, tfjson.Actions{tfjson.ActionDelete}, before, nil)
		case 5:
			rc = Change(address, tfjson.Actions{tfjson.ActionDelete, tfjson.ActionCreate}, before, after)
		default:
			rc = Change(address, tfjson.Actions{tfjson.ActionNoop}, before, before)
		}
		changes = append(changes, rc)
	}
	return Plan(tb, changes...)
}

const largeModuleSize = 25

func largeModule(i int) string {
	if i < largeModuleSize {
		return ""
	}
	return fmt.Sprintf("module.m%02d", i/largeModuleSize)
}

func largeAddress(i int, module string) string {
	var address string
	switch {
	case i%10 == 9:
		address = fmt.Sprintf("data.aws_ssm_parameter.p%d", i)
	case i%8 == 7:
		address = fmt.Sprintf("aws_subnet.s%d[%d]", i/8, i%3)
	case i%12 == 11:
		address = fmt.Sprintf("aws_route53_record.r%d[%q]", i/12, []string{"a", "aaaa", "txt"}[i%3])
	default:
		address = fmt.Sprintf("aws_s3_bucket.b%d", i)
	}
	if module != "" {
		address = module + "." + address
	}
	return address
}

// largeDeps chains each resource to the one before it within its module, so
// every module is one long dependency column and the layered layout is deep.
func largeDeps(i int) []string {
	if i%largeModuleSize == 0 {
		return nil
	}
	return []string{largeAddress(i-1, largeModule(i-1))}
}
