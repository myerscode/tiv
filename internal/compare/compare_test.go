package compare_test

import (
	"encoding/json"
	"maps"
	"reflect"
	"testing"

	tfjson "github.com/hashicorp/terraform-json"
	"github.com/myerscode/tiv/internal/compare"
	"github.com/myerscode/tiv/internal/fixtures"
	"github.com/myerscode/tiv/internal/view"
)

var (
	create = tfjson.Actions{tfjson.ActionCreate}
	update = tfjson.Actions{tfjson.ActionUpdate}
	remove = tfjson.Actions{tfjson.ActionDelete}
)

// report builds a plan report from changes. flags, when given, are merged into
// the plan JSON, for fields such as complete and errored.
func report(t *testing.T, flags map[string]any, changes ...*tfjson.ResourceChange) *view.Report {
	t.Helper()
	raw := fixtures.Plan(t, changes...)
	if flags != nil {
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		maps.Copy(doc, flags)
		raw = fixtures.Marshal(t, doc)
	}
	r, err := view.BuildPlan(raw, "/work")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func bucket(name string, actions tfjson.Actions, before, after map[string]any) *tfjson.ResourceChange {
	return fixtures.Change("aws_s3_bucket."+name, actions, before, after)
}

func plans(t *testing.T, base, head *view.Report) *compare.Comparison {
	t.Helper()
	c, err := compare.Plans(base, head, "base.json", "head.json")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func addresses(entries []compare.Entry) []string {
	out := []string{}
	for _, e := range entries {
		out = append(out, e.Address)
	}
	return out
}

func TestPlans_identicalPlansDoNotDiffer(t *testing.T) {
	t.Parallel()

	changes := []*tfjson.ResourceChange{
		bucket("a", create, nil, map[string]any{"bucket": "a"}),
		bucket("b", update, map[string]any{"acl": "private"}, map[string]any{"acl": "public-read"}),
	}
	c := plans(t, report(t, nil, changes...), report(t, nil, changes...))
	if c.Differs() {
		t.Errorf("identical plans differ: %+v", c)
	}
	if c.Same != 2 {
		t.Errorf("Same = %d, want 2", c.Same)
	}
}

func TestPlans_sortsChangesIntoAddedRemovedAndChanged(t *testing.T) {
	t.Parallel()

	base := report(t, nil,
		bucket("kept", create, nil, map[string]any{"bucket": "kept"}),
		bucket("dropped", create, nil, map[string]any{"bucket": "dropped"}),
		bucket("retuned", create, nil, map[string]any{"bucket": "retuned", "acl": "private"}),
		bucket("escalated", update, map[string]any{"acl": "private"}, map[string]any{"acl": "public-read"}),
	)
	head := report(t, nil,
		bucket("kept", create, nil, map[string]any{"bucket": "kept"}),
		bucket("new", create, nil, map[string]any{"bucket": "new"}),
		bucket("retuned", create, nil, map[string]any{"bucket": "retuned", "acl": "public-read"}),
		bucket("escalated", remove, map[string]any{"acl": "private"}, nil),
	)
	c := plans(t, base, head)

	if got := addresses(c.Added); !reflect.DeepEqual(got, []string{"aws_s3_bucket.new"}) {
		t.Errorf("Added = %v", got)
	}
	if got := addresses(c.Removed); !reflect.DeepEqual(got, []string{"aws_s3_bucket.dropped"}) {
		t.Errorf("Removed = %v", got)
	}
	if got := addresses(c.Changed); !reflect.DeepEqual(got, []string{"aws_s3_bucket.escalated", "aws_s3_bucket.retuned"}) {
		t.Errorf("Changed = %v, want sorted escalated, retuned", got)
	}
	if c.Same != 1 {
		t.Errorf("Same = %d, want 1", c.Same)
	}

	escalated, retuned := c.Changed[0], c.Changed[1]
	if escalated.Base.Action != view.ActionUpdate || escalated.Head.Action != view.ActionDelete {
		t.Errorf("escalated action = %s → %s", escalated.Base.Action, escalated.Head.Action)
	}
	if len(escalated.Attributes) != 0 {
		t.Errorf("a destroyed resource lists attributes: %+v", escalated.Attributes)
	}
	want := []compare.Attribute{{
		Path: "acl",
		Base: &compare.Value{After: "private"},
		Head: &compare.Value{After: "public-read"},
	}}
	if !reflect.DeepEqual(retuned.Attributes, want) {
		t.Errorf("retuned attributes = %s, want acl private → public-read", describeAll(retuned.Attributes))
	}
}

func TestPlans_attributeOnlyOnePlanChanges(t *testing.T) {
	t.Parallel()

	// An update's diff hides what it leaves alone, so an attribute the base
	// plan changes and the head does not is absent from the head's diff.
	before := map[string]any{"acl": "private", "versioning": []any{map[string]any{"enabled": false}}}
	base := report(t, nil, bucket("b", update, before, map[string]any{"acl": "public-read", "versioning": []any{map[string]any{"enabled": true}}}))
	head := report(t, nil, bucket("b", update, before, map[string]any{"acl": "public-read", "versioning": []any{map[string]any{"enabled": false}}}))
	c := plans(t, base, head)

	if len(c.Changed) != 1 {
		t.Fatalf("Changed = %+v, want one entry", c.Changed)
	}
	attrs := c.Changed[0].Attributes
	if len(attrs) != 1 || attrs[0].Path != "versioning[0].enabled" {
		t.Fatalf("attributes = %+v, want versioning[0].enabled", attrs)
	}
	if attrs[0].Base == nil || attrs[0].Head != nil {
		t.Errorf("versioning[0].enabled = base %v head %v, want changed by the base only", attrs[0].Base, attrs[0].Head)
	}
	if got := compare.Describe(attrs[0].Head); got != "unchanged" {
		t.Errorf("Describe(nil) = %q, want unchanged", got)
	}
}

func TestPlans_outputs(t *testing.T) {
	t.Parallel()

	withOutput := func(after string) *view.Report {
		raw := fixtures.Marshal(t, &tfjson.Plan{
			FormatVersion: "1.2",
			OutputChanges: map[string]*tfjson.Change{
				"url": {Actions: create, After: after},
			},
		})
		r, err := view.BuildPlan(raw, "/work")
		if err != nil {
			t.Fatal(err)
		}
		return r
	}

	if c := plans(t, withOutput("https://a"), withOutput("https://a")); len(c.Outputs) != 0 {
		t.Errorf("identical outputs differ: %+v", c.Outputs)
	}
	c := plans(t, withOutput("https://a"), withOutput("https://b"))
	if len(c.Outputs) != 1 || c.Outputs[0].Name != "url" || c.Outputs[0].Head == nil || c.Outputs[0].Head.After != "https://b" {
		t.Errorf("Outputs = %+v, want url planned differently", c.Outputs)
	}
}

func TestPlans_warnsWhenAPlanCannotSettleTheComparison(t *testing.T) {
	t.Parallel()

	change := bucket("a", create, nil, map[string]any{"bucket": "a"})
	tests := []struct {
		name  string
		flags map[string]any
		want  int
	}{
		{name: "complete", flags: nil, want: 0},
		{name: "partial", flags: map[string]any{"complete": false}, want: 2},
		{name: "errored", flags: map[string]any{"errored": true}, want: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := plans(t, report(t, tt.flags, change), report(t, tt.flags, change))
			if len(c.Warnings) != tt.want {
				t.Errorf("Warnings = %v, want %d (one per side)", c.Warnings, tt.want)
			}
		})
	}
}

func TestPlans_refusesAStateReport(t *testing.T) {
	t.Parallel()

	state := fixtures.StateReport(t, "Short")
	if _, err := compare.Plans(state, fixtures.PlanReport(t, "Short"), "a", "b"); err == nil {
		t.Error("comparing a state report with a plan succeeded")
	}
}

func TestPlans_samplesAgainstThemselves(t *testing.T) {
	t.Parallel()

	for _, size := range fixtures.Sizes {
		t.Run(size, func(t *testing.T) {
			t.Parallel()
			r := fixtures.PlanReport(t, size)
			c := plans(t, r, r)
			planned := 0
			for _, m := range r.Plan.Modules {
				planned += len(m.Changes)
			}
			if c.Differs() || c.Same != planned {
				t.Errorf("a plan compared with itself: differs %v, same %d of %d", c.Differs(), c.Same, planned)
			}
		})
	}
}

// describeAll prints attributes with their values rather than pointers.
func describeAll(attrs []compare.Attribute) string {
	out := ""
	for _, a := range attrs {
		out += a.Path + ": " + compare.Describe(a.Base) + " → " + compare.Describe(a.Head) + "; "
	}
	return out
}
