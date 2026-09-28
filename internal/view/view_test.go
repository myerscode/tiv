package view_test

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	tfjson "github.com/hashicorp/terraform-json"
	"github.com/myerscode/tiv/internal/fixtures"
	"github.com/myerscode/tiv/internal/view"
)

// counts is the comparable projection of a plan's headline numbers.
type counts struct{ Add, Change, Destroy, Replace, Read, Unchanged int }

func countsOf(pv *view.PlanView) counts {
	return counts{pv.Add, pv.Change, pv.Destroy, pv.Replace, pv.Read, pv.Unchanged}
}

func TestBuildPlan(t *testing.T) {
	t.Parallel()

	content := fixtures.Plan(t,
		fixtures.Change("module.ordering.aws_sqs_queue.orders", tfjson.Actions{tfjson.ActionUpdate}, map[string]any{"fifo": "false"}, map[string]any{"fifo": "true"}),
		fixtures.Change("aws_s3_bucket.website", tfjson.Actions{tfjson.ActionCreate}, nil, map[string]any{"bucket": "brew-and-bean-site"}),
		fixtures.Change("module.ordering.aws_lambda_function.take_order", tfjson.Actions{tfjson.ActionDelete}, map[string]any{"runtime": "python3.12"}, nil),
		fixtures.Change("aws_route53_zone.shop", tfjson.Actions{tfjson.ActionNoop}, map[string]any{"name": "brewandbean.coffee"}, map[string]any{"name": "brewandbean.coffee"}),
	)

	report, err := view.BuildPlan(content, "/work/shop")
	if err != nil {
		t.Fatalf("BuildPlan() unexpected error: %v", err)
	}

	if report.Kind != "plan" {
		t.Errorf("Kind = %q, want plan", report.Kind)
	}
	if report.ProjectPath != "/work/shop" {
		t.Errorf("ProjectPath = %q, want /work/shop", report.ProjectPath)
	}
	if report.TerraformVersion != "1.9.8" {
		t.Errorf("TerraformVersion = %q, want 1.9.8", report.TerraformVersion)
	}
	if report.Plan == nil || report.State != nil {
		t.Fatal("a plan report must carry a plan view and no state view")
	}

	pv := report.Plan
	if got, want := countsOf(pv), (counts{Add: 1, Change: 1, Destroy: 1, Unchanged: 1}); got != want {
		t.Errorf("counts = %+v, want %+v", got, want)
	}

	// Changes group by module with root first, then modules by address, and
	// changes by address within a module.
	if len(pv.Modules) != 2 {
		t.Fatalf("got %d modules, want 2 (root and module.ordering)", len(pv.Modules))
	}
	root, ordering := pv.Modules[0], pv.Modules[1]
	if root.Address != "" || root.Label != view.RootLabel {
		t.Errorf("first module = %q/%q, want root", root.Address, root.Label)
	}
	if ordering.Address != "module.ordering" || ordering.Label != "module.ordering" {
		t.Errorf("second module = %q/%q, want module.ordering", ordering.Address, ordering.Label)
	}
	if got := addressesOf(root.Changes); !reflect.DeepEqual(got, []string{"aws_s3_bucket.website"}) {
		t.Errorf("root changes = %v; the no-op must not be listed", got)
	}
	if got := addressesOf(ordering.Changes); !reflect.DeepEqual(got, []string{
		"module.ordering.aws_lambda_function.take_order",
		"module.ordering.aws_sqs_queue.orders",
	}) {
		t.Errorf("module.ordering changes = %v, want them sorted by address", got)
	}
}

func TestBuildPlan_actions(t *testing.T) {
	t.Parallel()

	before := map[string]any{"name": "old"}
	after := map[string]any{"name": "new"}

	tests := []struct {
		name       string
		actions    tfjson.Actions
		before     map[string]any
		after      map[string]any
		wantAction string
		wantLabel  string
		wantCounts counts
	}{
		{
			name:       "create",
			actions:    tfjson.Actions{tfjson.ActionCreate},
			after:      after,
			wantAction: view.ActionCreate,
			wantLabel:  "create",
			wantCounts: counts{Add: 1},
		},
		{
			name:       "update",
			actions:    tfjson.Actions{tfjson.ActionUpdate},
			before:     before,
			after:      after,
			wantAction: view.ActionUpdate,
			wantLabel:  "update",
			wantCounts: counts{Change: 1},
		},
		{
			name:       "delete",
			actions:    tfjson.Actions{tfjson.ActionDelete},
			before:     before,
			wantAction: view.ActionDelete,
			wantLabel:  "delete",
			wantCounts: counts{Destroy: 1},
		},
		{
			name:       "read",
			actions:    tfjson.Actions{tfjson.ActionRead},
			after:      after,
			wantAction: view.ActionRead,
			wantLabel:  "read",
			wantCounts: counts{Read: 1},
		},
		{
			name:       "replace by deleting first",
			actions:    tfjson.Actions{tfjson.ActionDelete, tfjson.ActionCreate},
			before:     before,
			after:      after,
			wantAction: view.ActionReplace,
			wantLabel:  "replace (delete then create)",
			wantCounts: counts{Replace: 1},
		},
		{
			name:       "replace by creating first",
			actions:    tfjson.Actions{tfjson.ActionCreate, tfjson.ActionDelete},
			before:     before,
			after:      after,
			wantAction: view.ActionReplace,
			wantLabel:  "replace (create then delete)",
			wantCounts: counts{Replace: 1},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			report, err := view.BuildPlan(fixtures.Plan(t, fixtures.Change("aws_sqs_queue.orders", tt.actions, tt.before, tt.after)), ".")
			if err != nil {
				t.Fatalf("BuildPlan() unexpected error: %v", err)
			}
			pv := report.Plan

			if got := countsOf(pv); got != tt.wantCounts {
				t.Errorf("counts = %+v, want %+v", got, tt.wantCounts)
			}
			if len(pv.Modules) != 1 || len(pv.Modules[0].Changes) != 1 {
				t.Fatalf("got %d modules, want exactly one change in one module", len(pv.Modules))
			}
			got := pv.Modules[0].Changes[0]
			if got.Action != tt.wantAction {
				t.Errorf("Action = %q, want %q", got.Action, tt.wantAction)
			}
			if got.ActionLabel != tt.wantLabel {
				t.Errorf("ActionLabel = %q, want %q", got.ActionLabel, tt.wantLabel)
			}
		})
	}
}

func TestBuildPlan_noOp(t *testing.T) {
	t.Parallel()

	same := map[string]any{"name": "brewandbean.coffee"}
	report, err := view.BuildPlan(fixtures.Plan(t, fixtures.Change("aws_route53_zone.shop", tfjson.Actions{tfjson.ActionNoop}, same, same)), ".")
	if err != nil {
		t.Fatalf("BuildPlan() unexpected error: %v", err)
	}
	pv := report.Plan

	// A plan is about what changes: a no-op is counted and kept aside, never
	// listed among the changes or drawn in the graph.
	if pv.Unchanged != 1 {
		t.Errorf("Unchanged = %d, want 1", pv.Unchanged)
	}
	if len(pv.Modules) != 0 {
		t.Errorf("Modules = %d, want none", len(pv.Modules))
	}
	if len(pv.Untouched) != 1 || len(pv.Untouched[0].Changes) != 1 {
		t.Fatalf("Untouched = %+v, want the one no-op", pv.Untouched)
	}
	untouched := pv.Untouched[0].Changes[0]
	if untouched.Action != view.ActionNoop || untouched.ActionLabel != "no changes" {
		t.Errorf("untouched action = %q/%q, want no-op/no changes", untouched.Action, untouched.ActionLabel)
	}
	if len(report.Graph.Nodes) != 0 {
		t.Errorf("graph has %d nodes, want none for a plan that changes nothing", len(report.Graph.Nodes))
	}
}

func TestBuildPlan_diffRows(t *testing.T) {
	t.Parallel()

	before := map[string]any{"name": "orders", "fifo": "false", "retention": "345600"}
	after := map[string]any{"name": "orders", "fifo": "true", "retention": "345600"}

	tests := []struct {
		name       string
		actions    tfjson.Actions
		before     map[string]any
		after      map[string]any
		wantRows   []view.AttrDiff
		wantHidden int
	}{
		{
			name:    "update shows only what changes",
			actions: tfjson.Actions{tfjson.ActionUpdate},
			before:  before,
			after:   after,
			wantRows: []view.AttrDiff{
				{Name: "fifo", Before: "false", After: "true", Changed: true},
			},
			wantHidden: 2,
		},
		{
			name:    "replace shows only what changes",
			actions: tfjson.Actions{tfjson.ActionDelete, tfjson.ActionCreate},
			before:  before,
			after:   after,
			wantRows: []view.AttrDiff{
				{Name: "fifo", Before: "false", After: "true", Changed: true},
			},
			wantHidden: 2,
		},
		{
			name:    "create shows every attribute",
			actions: tfjson.Actions{tfjson.ActionCreate},
			after:   after,
			wantRows: []view.AttrDiff{
				{Name: "fifo", After: "true", Changed: true},
				{Name: "name", After: "orders", Changed: true},
				{Name: "retention", After: "345600", Changed: true},
			},
		},
		{
			name:    "delete shows every attribute",
			actions: tfjson.Actions{tfjson.ActionDelete},
			before:  before,
			wantRows: []view.AttrDiff{
				{Name: "fifo", Before: "false", Changed: true},
				{Name: "name", Before: "orders", Changed: true},
				{Name: "retention", Before: "345600", Changed: true},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			report, err := view.BuildPlan(fixtures.Plan(t, fixtures.Change("aws_sqs_queue.orders", tt.actions, tt.before, tt.after)), ".")
			if err != nil {
				t.Fatalf("BuildPlan() unexpected error: %v", err)
			}
			got := report.Plan.Modules[0].Changes[0]
			if !reflect.DeepEqual(got.Rows, tt.wantRows) {
				t.Errorf("Rows =\n %+v\nwant\n %+v", got.Rows, tt.wantRows)
			}
			if got.HiddenUnchanged != tt.wantHidden {
				t.Errorf("HiddenUnchanged = %d, want %d", got.HiddenUnchanged, tt.wantHidden)
			}
		})
	}
}

func TestBuildPlan_samples(t *testing.T) {
	t.Parallel()

	for _, size := range fixtures.Sizes {
		t.Run(size, func(t *testing.T) {
			t.Parallel()
			report, err := view.BuildPlan(fixtures.Sample(t, size, "plan.json"), "samples/"+size)
			if err != nil {
				t.Fatalf("BuildPlan() unexpected error: %v", err)
			}
			pv := report.Plan

			// The headline counts and the listed changes are two views of the
			// same facts and must agree.
			changes := 0
			for _, module := range pv.Modules {
				changes += len(module.Changes)
			}
			if acted := pv.Add + pv.Change + pv.Destroy + pv.Replace + pv.Read; acted != changes {
				t.Errorf("counts total %d but %d changes are listed", acted, changes)
			}
			untouched := 0
			for _, module := range pv.Untouched {
				untouched += len(module.Changes)
			}
			if pv.Unchanged != untouched {
				t.Errorf("Unchanged = %d but %d untouched resources are kept", pv.Unchanged, untouched)
			}
			if len(report.Graph.Nodes) == 0 {
				t.Error("graph is empty for a plan with changes")
			}

			// Every sample is a complete plan that replaces something and says
			// why, and its outputs are accounted for one way or the other.
			if !pv.Complete || pv.Errored {
				t.Errorf("Complete = %v, Errored = %v; want a complete plan without errors", pv.Complete, pv.Errored)
			}
			if !slices.ContainsFunc(changesOf(pv.Modules), func(c view.ResourceChange) bool {
				return c.Action == view.ActionReplace && c.Reason == "cannot be updated in place"
			}) {
				t.Error("no replace explains itself as \"cannot be updated in place\"")
			}
			if len(pv.Outputs)+pv.UnchangedOutputs == 0 {
				t.Error("plan records no outputs at all")
			}
		})
	}
}

// A plan explains itself: why terraform chose an action, where a resource
// came from, and what the plan reacts to.
func TestBuildPlan_explains(t *testing.T) {
	t.Parallel()

	values := map[string]any{"id": "x"}
	replace := tfjson.Actions{tfjson.ActionDelete, tfjson.ActionCreate}
	tests := []struct {
		name  string
		setup func(rc *tfjson.ResourceChange)
		want  func(c view.ResourceChange) string // "" when satisfied
	}{
		{
			name:  "a known reason reads as terraform words it",
			setup: func(rc *tfjson.ResourceChange) { rc.ActionReason = tfjson.ActionReasonReplaceBecauseCannotUpdate },
			want: func(c view.ResourceChange) string {
				if c.Reason != "cannot be updated in place" {
					return "Reason = " + c.Reason
				}
				return ""
			},
		},
		{
			name:  "a reason this version does not know is still shown",
			setup: func(rc *tfjson.ResourceChange) { rc.ActionReason = "replace_because_of_reasons" },
			want: func(c view.ResourceChange) string {
				if c.Reason != "replace because of reasons" {
					return "Reason = " + c.Reason
				}
				return ""
			},
		},
		{
			name:  "no reason, no words",
			setup: func(*tfjson.ResourceChange) {},
			want: func(c view.ResourceChange) string {
				if c.Reason != "" {
					return "Reason = " + c.Reason
				}
				return ""
			},
		},
		{
			name:  "a moved resource remembers its old address",
			setup: func(rc *tfjson.ResourceChange) { rc.PreviousAddress = "aws_sqs_queue.old" },
			want: func(c view.ResourceChange) string {
				if c.MovedFrom != "aws_sqs_queue.old" {
					return "MovedFrom = " + c.MovedFrom
				}
				return ""
			},
		},
		{
			name:  "an import carries the ID it brings the resource in under",
			setup: func(rc *tfjson.ResourceChange) { rc.Change.Importing = &tfjson.Importing{ID: "q-123"} },
			want: func(c view.ResourceChange) string {
				if c.ImportID != "q-123" {
					return "ImportID = " + c.ImportID
				}
				return ""
			},
		},
		{
			name:  "an import whose ID is not known yet says so",
			setup: func(rc *tfjson.ResourceChange) { rc.Change.Importing = &tfjson.Importing{Unknown: true} },
			want: func(c view.ResourceChange) string {
				if c.ImportID != "(known after apply)" {
					return "ImportID = " + c.ImportID
				}
				return ""
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rc := fixtures.Change("aws_sqs_queue.q", replace, values, values)
			tt.setup(rc)
			report, err := view.BuildPlan(fixtures.Plan(t, rc), ".")
			if err != nil {
				t.Fatalf("BuildPlan() unexpected error: %v", err)
			}
			if problem := tt.want(report.Plan.Modules[0].Changes[0]); problem != "" {
				t.Error(problem)
			}
		})
	}
}

func TestBuildPlan_drift(t *testing.T) {
	t.Parallel()

	// The zone drifted and the plan reverts it; the bucket drifted and the plan
	// leaves it alone; the queue did not drift.
	recorded := map[string]any{"name": "shop", "comment": "managed"}
	found := map[string]any{"name": "shop", "comment": "edited by hand"}
	plan := tfjson.Plan{
		FormatVersion: "1.2",
		ResourceDrift: []*tfjson.ResourceChange{
			fixtures.Change("aws_route53_zone.shop", tfjson.Actions{tfjson.ActionUpdate}, recorded, found),
			fixtures.Change("module.web.aws_s3_bucket.assets", tfjson.Actions{tfjson.ActionUpdate}, recorded, found),
		},
		ResourceChanges: []*tfjson.ResourceChange{
			fixtures.Change("aws_route53_zone.shop", tfjson.Actions{tfjson.ActionUpdate}, found, recorded),
			fixtures.Change("module.web.aws_s3_bucket.assets", tfjson.Actions{tfjson.ActionNoop}, found, found),
			fixtures.Change("aws_sqs_queue.q", tfjson.Actions{tfjson.ActionUpdate}, recorded, found),
		},
	}
	report, err := view.BuildPlan(fixtures.Marshal(t, plan), ".")
	if err != nil {
		t.Fatalf("BuildPlan() unexpected error: %v", err)
	}
	pv := report.Plan

	if pv.Drifted != 2 {
		t.Errorf("Drifted = %d, want 2", pv.Drifted)
	}
	// Drift is grouped by module like the changes, and each entry diffs what
	// state recorded against what exists, showing only what moved.
	if len(pv.Drift) != 2 || pv.Drift[0].Address != "" || pv.Drift[1].Address != "module.web" {
		t.Fatalf("Drift modules = %v, want root then module.web", pv.Drift)
	}
	zone := pv.Drift[0].Changes[0]
	wantRows := []view.AttrDiff{{Name: "comment", Before: "managed", After: "edited by hand", Changed: true}}
	if zone.Action != view.ActionDrift || zone.ActionLabel != "changed outside Terraform" || !reflect.DeepEqual(zone.Rows, wantRows) || zone.HiddenUnchanged != 1 {
		t.Errorf("drift entry = %+v, want an update-style diff of the drift", zone)
	}

	// Only the planned changes to drifted resources are flagged, and the count
	// of planned changes is untouched by drift.
	flagged := map[string]bool{}
	for _, c := range changesOf(pv.Modules) {
		flagged[c.Address] = c.Drifted
	}
	if !flagged["aws_route53_zone.shop"] || flagged["aws_sqs_queue.q"] {
		t.Errorf("Drifted flags = %v, want the zone only", flagged)
	}
	if pv.Change != 2 || pv.Unchanged != 1 {
		t.Errorf("counts = %d changed, %d unchanged; drift must not alter them", pv.Change, pv.Unchanged)
	}
}

func TestBuildPlan_outputs(t *testing.T) {
	t.Parallel()

	plan := tfjson.Plan{
		FormatVersion: "1.2",
		OutputChanges: map[string]*tfjson.Change{
			"url":      {Actions: tfjson.Actions{tfjson.ActionUpdate}, Before: "http://old", After: "http://new"},
			"count":    {Actions: tfjson.Actions{tfjson.ActionCreate}, After: 3},
			"legacy":   {Actions: tfjson.Actions{tfjson.ActionDelete}, Before: "gone"},
			"arn":      {Actions: tfjson.Actions{tfjson.ActionCreate}, AfterUnknown: true},
			"secret":   {Actions: tfjson.Actions{tfjson.ActionUpdate}, Before: "old-secret", After: "new-secret", BeforeSensitive: true, AfterSensitive: true},
			"ports":    {Actions: tfjson.Actions{tfjson.ActionUpdate}, Before: []any{80}, After: []any{80, 443}},
			"same":     {Actions: tfjson.Actions{tfjson.ActionNoop}, Before: "kept", After: "kept"},
			"same_too": {Actions: tfjson.Actions{tfjson.ActionNoop}, Before: "kept", After: "kept"},
		},
	}
	report, err := view.BuildPlan(fixtures.Marshal(t, plan), ".")
	if err != nil {
		t.Fatalf("BuildPlan() unexpected error: %v", err)
	}

	want := []view.OutputChange{
		{Name: "arn", Action: view.ActionCreate, ActionLabel: "create", After: "(known after apply)", Unknown: true},
		{Name: "count", Action: view.ActionCreate, ActionLabel: "create", After: "3"},
		{Name: "legacy", Action: view.ActionDelete, ActionLabel: "delete", Before: "gone"},
		{Name: "ports", Action: view.ActionUpdate, ActionLabel: "update", Before: "[80]", After: "[80,443]"},
		{Name: "secret", Action: view.ActionUpdate, ActionLabel: "update", Before: "(sensitive)", After: "(sensitive)", Sensitive: true},
		{Name: "url", Action: view.ActionUpdate, ActionLabel: "update", Before: "http://old", After: "http://new"},
	}
	if !reflect.DeepEqual(report.Plan.Outputs, want) {
		t.Errorf("Outputs =\n %+v\nwant\n %+v", report.Plan.Outputs, want)
	}
	if report.Plan.UnchangedOutputs != 2 {
		t.Errorf("UnchangedOutputs = %d, want 2", report.Plan.UnchangedOutputs)
	}
	assertNoLeak(t, report, "old-secret", "new-secret")
}

// A plan that is partial or errored must say so; an older plan without the
// flag was always complete.
func TestBuildPlan_completeAndErrored(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		fields       map[string]any // merged over a plain plan
		wantComplete bool
		wantErrored  bool
	}{
		{name: "flags absent", fields: nil, wantComplete: true, wantErrored: false},
		{name: "complete plan", fields: map[string]any{"complete": true, "errored": false}, wantComplete: true},
		{name: "targeted plan", fields: map[string]any{"complete": false}, wantComplete: false},
		{name: "errored plan", fields: map[string]any{"errored": true}, wantComplete: true, wantErrored: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var raw map[string]any
			if err := json.Unmarshal(fixtures.Plan(t), &raw); err != nil {
				t.Fatalf("decoding fixture: %v", err)
			}
			maps.Copy(raw, tt.fields)
			report, err := view.BuildPlan(fixtures.Marshal(t, raw), ".")
			if err != nil {
				t.Fatalf("BuildPlan() unexpected error: %v", err)
			}
			if report.Plan.Complete != tt.wantComplete || report.Plan.Errored != tt.wantErrored {
				t.Errorf("Complete = %v, Errored = %v; want %v, %v", report.Plan.Complete, report.Plan.Errored, tt.wantComplete, tt.wantErrored)
			}
		})
	}
}

// Trenta is the sample with drift and a moved resource.
func TestBuildPlan_trentaExplains(t *testing.T) {
	t.Parallel()

	report, err := view.BuildPlan(fixtures.Sample(t, "Trenta", "plan.json"), "samples/Trenta")
	if err != nil {
		t.Fatalf("BuildPlan() unexpected error: %v", err)
	}
	pv := report.Plan

	if pv.Drifted != 1 || len(pv.Drift) != 1 || len(pv.Drift[0].Changes) != 1 {
		t.Fatalf("Drifted = %d with %d drift modules; want one drifted resource", pv.Drifted, len(pv.Drift))
	}
	drift := pv.Drift[0].Changes[0]
	if drift.Address != "aws_route53_zone.shop" || drift.Action != view.ActionDrift || len(drift.Rows) == 0 {
		t.Errorf("drift = %s %s with %d rows; want aws_route53_zone.shop as drift with its diff", drift.Address, drift.Action, len(drift.Rows))
	}
	planned := slices.IndexFunc(changesOf(pv.Modules), func(c view.ResourceChange) bool { return c.Address == "aws_route53_zone.shop" })
	if planned == -1 || !changesOf(pv.Modules)[planned].Drifted {
		t.Error("the planned change to the drifted zone is not flagged Drifted")
	}

	moved := slices.IndexFunc(changesOf(pv.Untouched), func(c view.ResourceChange) bool { return c.MovedFrom != "" })
	if moved == -1 {
		t.Fatal("no untouched resource records where it moved from")
	}
	if c := changesOf(pv.Untouched)[moved]; c.Address != "module.ordering.aws_dynamodb_table.loyalty_cards" || c.MovedFrom != "aws_dynamodb_table.loyalty_cards" {
		t.Errorf("moved = %s from %s, want the loyalty table moved into module.ordering", c.Address, c.MovedFrom)
	}
	wantMoves := []view.Move{{From: "aws_dynamodb_table.loyalty_cards", To: "module.ordering.aws_dynamodb_table.loyalty_cards"}}
	if !reflect.DeepEqual(pv.Moves, wantMoves) {
		t.Errorf("Moves = %+v, want %+v", pv.Moves, wantMoves)
	}

	wantOutputs := []view.OutputChange{{Name: "store_count", Action: view.ActionCreate, ActionLabel: "create", After: "3"}}
	if !reflect.DeepEqual(pv.Outputs, wantOutputs) || pv.UnchangedOutputs != 6 {
		t.Errorf("Outputs = %+v (%d unchanged), want %+v (6 unchanged)", pv.Outputs, pv.UnchangedOutputs, wantOutputs)
	}
	assertNoLeak(t, report, "brew-shhh-4242")
}

// changesOf flattens grouped changes, in module order.
func changesOf(modules []view.ModuleChanges) []view.ResourceChange {
	var all []view.ResourceChange
	for _, module := range modules {
		all = append(all, module.Changes...)
	}
	return all
}

// addressesOf lists the addresses of a module's changes, in the order given.
func addressesOf(changes []view.ResourceChange) []string {
	addresses := make([]string, 0, len(changes))
	for _, c := range changes {
		addresses = append(addresses, c.Address)
	}
	return addresses
}

func TestBuildState(t *testing.T) {
	t.Parallel()

	content := fixtures.State(t,
		&tfjson.StateModule{
			Address: "",
			Resources: []*tfjson.StateResource{
				fixtures.Resource("aws_route53_zone.shop", map[string]any{"name": "brewandbean.coffee"}),
				fixtures.Resource("data.aws_region.current", map[string]any{"name": "us-east-1"}),
			},
			ChildModules: []*tfjson.StateModule{
				{
					Address: "module.ordering",
					Resources: []*tfjson.StateResource{
						fixtures.Resource("module.ordering.aws_sqs_queue.orders", map[string]any{"fifo": false}),
						fixtures.Resource("module.ordering.aws_dynamodb_table.preorders", map[string]any{"name": "preorders"}),
					},
				},
			},
		},
		map[string]*tfjson.StateOutput{
			"zone_name":  {Value: "brewandbean.coffee"},
			"api_secret": {Value: "hunter2", Sensitive: true},
		},
	)

	report, err := view.BuildState(content, "/work/shop")
	if err != nil {
		t.Fatalf("BuildState() unexpected error: %v", err)
	}

	if report.Kind != "state" {
		t.Errorf("Kind = %q, want state", report.Kind)
	}
	if report.TerraformVersion != "1.9.8" {
		t.Errorf("TerraformVersion = %q, want 1.9.8", report.TerraformVersion)
	}
	if report.State == nil || report.Plan != nil {
		t.Fatal("a state report must carry a state view and no plan view")
	}

	sv := report.State
	if sv.Managed != 3 || sv.Data != 1 {
		t.Errorf("counts = %d managed, %d data; want 3 and 1", sv.Managed, sv.Data)
	}
	if got := sv.Providers[fixtures.AWS]; got != 4 {
		t.Errorf("Providers[aws] = %d, want 4", got)
	}

	// Modules: root first, then by address; resources by address within each.
	if len(sv.Modules) != 2 {
		t.Fatalf("got %d modules, want 2", len(sv.Modules))
	}
	if sv.Modules[0].Label != view.RootLabel || sv.Modules[1].Address != "module.ordering" {
		t.Errorf("module order = %q, %q; want root then module.ordering", sv.Modules[0].Label, sv.Modules[1].Address)
	}
	if got := resourceAddresses(sv.Modules[1].Resources); !reflect.DeepEqual(got, []string{
		"module.ordering.aws_dynamodb_table.preorders",
		"module.ordering.aws_sqs_queue.orders",
	}) {
		t.Errorf("module.ordering resources = %v, want them sorted by address", got)
	}

	// Outputs come sorted by name, and a sensitive one never shows its value.
	want := []view.Output{
		{Name: "api_secret", Value: "(sensitive)", Sensitive: true},
		{Name: "zone_name", Value: "brewandbean.coffee"},
	}
	if !reflect.DeepEqual(sv.Outputs, want) {
		t.Errorf("Outputs =\n %+v\nwant\n %+v", sv.Outputs, want)
	}
}

func TestBuildState_dependencies(t *testing.T) {
	t.Parallel()

	content := fixtures.State(t, &tfjson.StateModule{
		Resources: []*tfjson.StateResource{
			fixtures.Resource("aws_s3_bucket.website", nil),
			fixtures.Resource("aws_s3_bucket_policy.website", nil, "aws_s3_bucket.website"),
			fixtures.Resource("aws_s3_bucket_website_configuration.website", nil, "aws_s3_bucket.website"),
		},
	}, nil)

	report, err := view.BuildState(content, ".")
	if err != nil {
		t.Fatalf("BuildState() unexpected error: %v", err)
	}

	byAddress := map[string]view.StateResource{}
	for _, module := range report.State.Modules {
		for _, r := range module.Resources {
			byAddress[r.Address] = r
		}
	}

	// A dependency is recorded on both ends: the dependent knows what it
	// depends on, and the dependency knows what uses it.
	bucket := byAddress["aws_s3_bucket.website"]
	if len(bucket.DependsOn) != 0 {
		t.Errorf("bucket DependsOn = %v, want none", bucket.DependsOn)
	}
	if want := []string{"aws_s3_bucket_policy.website", "aws_s3_bucket_website_configuration.website"}; !reflect.DeepEqual(bucket.UsedBy, want) {
		t.Errorf("bucket UsedBy = %v, want %v", bucket.UsedBy, want)
	}
	policy := byAddress["aws_s3_bucket_policy.website"]
	if want := []string{"aws_s3_bucket.website"}; !reflect.DeepEqual(policy.DependsOn, want) {
		t.Errorf("policy DependsOn = %v, want %v", policy.DependsOn, want)
	}
	if len(policy.UsedBy) != 0 {
		t.Errorf("policy UsedBy = %v, want none", policy.UsedBy)
	}

	// The graph is the same relationship, edge from dependent to dependency.
	wantEdges := []view.GraphEdge{
		{From: "aws_s3_bucket_policy.website", To: "aws_s3_bucket.website"},
		{From: "aws_s3_bucket_website_configuration.website", To: "aws_s3_bucket.website"},
	}
	if !reflect.DeepEqual(report.Graph.Edges, wantEdges) {
		t.Errorf("Graph.Edges = %+v, want %+v", report.Graph.Edges, wantEdges)
	}
}

func TestBuildState_samples(t *testing.T) {
	t.Parallel()

	for _, size := range fixtures.Sizes {
		t.Run(size, func(t *testing.T) {
			t.Parallel()
			report, err := view.BuildState(fixtures.Sample(t, size, "state.json"), "samples/"+size)
			if err != nil {
				t.Fatalf("BuildState() unexpected error: %v", err)
			}
			sv := report.State

			// The headline counts and the listed resources must agree.
			listed := 0
			for _, module := range sv.Modules {
				listed += len(module.Resources)
			}
			if sv.Managed+sv.Data != listed {
				t.Errorf("counts total %d but %d resources are listed", sv.Managed+sv.Data, listed)
			}
			counted := 0
			for _, n := range sv.Providers {
				counted += n
			}
			if counted != listed {
				t.Errorf("providers account for %d resources, %d are listed", counted, listed)
			}
			if sv.Modules[0].Label != view.RootLabel {
				t.Errorf("first module = %q, want root", sv.Modules[0].Label)
			}
		})
	}
}

// Trenta nests module.network inside module.platform. In the lists the nested
// module is named relative to its parent with the parent recorded beside it;
// in the graph its container is parented so it draws inside the enclosing one,
// and the enclosing container exists even when nothing in it changes.
func TestBuild_nestedModules(t *testing.T) {
	t.Parallel()

	const nested, parent = "module.platform.module.network", "module.platform"
	type moduleInfo struct{ Address, Label, Parent string }

	tests := []struct {
		name  string
		build func(t *testing.T) (*view.Report, []moduleInfo)
	}{
		{
			name: "state lists both modules",
			build: func(t *testing.T) (*view.Report, []moduleInfo) {
				report, err := view.BuildState(fixtures.Sample(t, "Trenta", "state.json"), ".")
				if err != nil {
					t.Fatalf("BuildState() unexpected error: %v", err)
				}
				var modules []moduleInfo
				for _, m := range report.State.Modules {
					modules = append(modules, moduleInfo{m.Address, m.Label, m.Parent})
				}
				return report, modules
			},
		},
		{
			name: "plan changes only the nested module",
			build: func(t *testing.T) (*view.Report, []moduleInfo) {
				report, err := view.BuildPlan(fixtures.Sample(t, "Trenta", "plan.json"), ".")
				if err != nil {
					t.Fatalf("BuildPlan() unexpected error: %v", err)
				}
				var modules []moduleInfo
				for _, m := range report.Plan.Modules {
					modules = append(modules, moduleInfo{m.Address, m.Label, m.Parent})
				}
				return report, modules
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			report, modules := tt.build(t)

			for _, m := range modules {
				switch m.Address {
				case nested:
					if m.Label != "module.network" || m.Parent != parent {
						t.Errorf("nested module label/parent = %q/%q, want module.network/%s", m.Label, m.Parent, parent)
					}
				case parent:
					if m.Label != parent || m.Parent != "" {
						t.Errorf("top-level module label/parent = %q/%q, want %s and no parent", m.Label, m.Parent, parent)
					}
				}
			}

			containers := map[string]string{}
			for _, n := range report.Graph.Nodes {
				if n.Kind == "module" {
					containers[n.ID] = n.Parent
				}
			}
			if got, ok := containers["module:"+nested]; !ok || got != "module:"+parent {
				t.Errorf("nested container parent = %q (present %v), want module:%s", got, ok, parent)
			}
			if got, ok := containers["module:"+parent]; !ok || got != "" {
				t.Errorf("enclosing container parent = %q (present %v), want present with no parent", got, ok)
			}
		})
	}
}

func TestStateView_ChildModules(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		modules []string
		want    int
	}{
		{name: "root only", modules: []string{""}, want: 0},
		{name: "root and two children", modules: []string{"", "module.ordering", "module.storefront"}, want: 2},
		{name: "no modules at all", modules: nil, want: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			sv := &view.StateView{}
			for _, address := range tt.modules {
				sv.Modules = append(sv.Modules, view.ModuleResources{Address: address})
			}
			if got := sv.ChildModules(); got != tt.want {
				t.Errorf("ChildModules() = %d, want %d", got, tt.want)
			}
		})
	}
}

// resourceAddresses lists the addresses of a module's resources, in the order given.
func resourceAddresses(resources []view.StateResource) []string {
	addresses := make([]string, 0, len(resources))
	for _, r := range resources {
		addresses = append(addresses, r.Address)
	}
	return addresses
}

func TestBuildPlan_errors(t *testing.T) {
	t.Parallel()

	for _, input := range []string{"", "not json", `{"format_version": 12}`} {
		t.Run(input, func(t *testing.T) {
			t.Parallel()
			report, err := view.BuildPlan([]byte(input), ".")
			if err == nil {
				t.Fatalf("BuildPlan() = %+v, want an error", report)
			}
			if !strings.Contains(err.Error(), "parsing plan representation") {
				t.Errorf("error %q does not say what it was doing", err)
			}
		})
	}
}

func TestBuildPlan_empty(t *testing.T) {
	t.Parallel()

	// A plan with no resource changes at all is a valid, empty report: zero
	// counts, no modules, an empty graph, and lists rather than nulls so a
	// client can iterate them.
	report, err := view.BuildPlan(fixtures.Plan(t), ".")
	if err != nil {
		t.Fatalf("BuildPlan() unexpected error: %v", err)
	}
	if got := countsOf(report.Plan); got != (counts{}) {
		t.Errorf("counts = %+v, want all zero", got)
	}
	if len(report.Plan.Modules) != 0 || len(report.Plan.Untouched) != 0 {
		t.Errorf("modules = %d, untouched = %d; want none", len(report.Plan.Modules), len(report.Plan.Untouched))
	}
	if report.Graph == nil || report.Graph.Nodes == nil || report.Graph.Edges == nil {
		t.Error("graph lists should be empty, not missing")
	}
	if len(report.Graph.Nodes) != 0 || len(report.Graph.Edges) != 0 {
		t.Errorf("graph = %d nodes, %d edges; want empty", len(report.Graph.Nodes), len(report.Graph.Edges))
	}
}

func TestBuildPlan_nilChange(t *testing.T) {
	t.Parallel()

	// terraform can list a resource with no change object; it is skipped, not
	// a crash, and does not count.
	broken := fixtures.Change("aws_s3_bucket.website", tfjson.Actions{tfjson.ActionCreate}, nil, map[string]any{"bucket": "x"})
	broken.Change = nil
	fine := fixtures.Change("aws_route53_zone.shop", tfjson.Actions{tfjson.ActionCreate}, nil, map[string]any{"name": "shop"})

	report, err := view.BuildPlan(fixtures.Plan(t, broken, fine), ".")
	if err != nil {
		t.Fatalf("BuildPlan() unexpected error: %v", err)
	}
	if got := countsOf(report.Plan); got != (counts{Add: 1}) {
		t.Errorf("counts = %+v, want one add", got)
	}
	if got := addressesOf(report.Plan.Modules[0].Changes); !reflect.DeepEqual(got, []string{"aws_route53_zone.shop"}) {
		t.Errorf("changes = %v, want only the one with a change object", got)
	}
}

func TestBuildState_errors(t *testing.T) {
	t.Parallel()

	for _, input := range []string{"", "not json", `{"format_version": 12}`} {
		t.Run(input, func(t *testing.T) {
			t.Parallel()
			report, err := view.BuildState([]byte(input), ".")
			if err == nil {
				t.Fatalf("BuildState() = %+v, want an error", report)
			}
			if !strings.Contains(err.Error(), "parsing state representation") {
				t.Errorf("error %q does not say what it was doing", err)
			}
		})
	}
}

func TestBuildState_empty(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input []byte
	}{
		{name: "no values at all", input: []byte(`{"format_version":"1.0","terraform_version":"1.9.8"}`)},
		{name: "root module with nothing in it", input: fixtures.State(t, &tfjson.StateModule{}, nil)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			report, err := view.BuildState(tt.input, ".")
			if err != nil {
				t.Fatalf("BuildState() unexpected error: %v", err)
			}
			sv := report.State
			if sv.Managed != 0 || sv.Data != 0 {
				t.Errorf("counts = %d/%d, want zero", sv.Managed, sv.Data)
			}
			if len(sv.Modules) != 0 {
				t.Errorf("modules = %d, want none", len(sv.Modules))
			}
			if sv.Providers == nil || sv.Modules == nil {
				t.Error("providers and modules should be empty, not missing")
			}
			if report.Graph == nil || report.Graph.Nodes == nil || report.Graph.Edges == nil {
				t.Error("graph lists should be empty, not missing")
			}
		})
	}
}

// The generated large reports are the volume check for both builders: five
// hundred resources spread over modules with a dependency chain in each.
func TestBuildState_large(t *testing.T) {
	t.Parallel()

	report, err := view.BuildState(fixtures.LargeState(t, 500), "/work/chain")
	if err != nil {
		t.Fatalf("BuildState() unexpected error: %v", err)
	}
	sv := report.State
	if sv.Managed+sv.Data != 500 {
		t.Errorf("counts total %d, want 500", sv.Managed+sv.Data)
	}
	if sv.Data == 0 {
		t.Error("no data sources; the generator should mix some in")
	}
	if len(sv.Modules) < 10 {
		t.Errorf("%d modules, want the resources spread over many", len(sv.Modules))
	}
	if len(report.Graph.Edges) < 250 {
		t.Errorf("%d edges, want a dependency chain through most resources", len(report.Graph.Edges))
	}
}

func TestBuildPlan_large(t *testing.T) {
	t.Parallel()

	report, err := view.BuildPlan(fixtures.LargePlan(t, 500), "/work/chain")
	if err != nil {
		t.Fatalf("BuildPlan() unexpected error: %v", err)
	}
	pv := report.Plan
	if total := pv.Add + pv.Change + pv.Destroy + pv.Replace + pv.Read + pv.Unchanged; total != 500 {
		t.Errorf("counts total %d, want 500", total)
	}
	for name, count := range map[string]int{"add": pv.Add, "change": pv.Change, "destroy": pv.Destroy, "replace": pv.Replace, "unchanged": pv.Unchanged} {
		if count == 0 {
			t.Errorf("no %s changes; the generator should produce every action", name)
		}
	}
}
