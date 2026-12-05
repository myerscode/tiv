package view_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	tfjson "github.com/hashicorp/terraform-json"
	"github.com/myerscode/tiv/internal/fixtures"
	"github.com/myerscode/tiv/internal/view"
)

// The diff is where secrets would leak if anything were going to. These tests
// build changes with marked-sensitive and not-yet-known values and check that
// the raw value appears nowhere in the whole marshalled report, not just in
// the field that is supposed to mask it.

func TestBuildPlan_sensitive(t *testing.T) {
	t.Parallel()

	rc := fixtures.Change("aws_ssm_parameter.token", tfjson.Actions{tfjson.ActionUpdate},
		map[string]any{"name": "token", "value": "old-secret"},
		map[string]any{"name": "token", "value": "new-secret"})
	rc.Change.BeforeSensitive = map[string]any{"value": true}
	rc.Change.AfterSensitive = map[string]any{"value": true}

	report, err := view.BuildPlan(fixtures.Plan(t, rc), ".")
	if err != nil {
		t.Fatalf("BuildPlan() unexpected error: %v", err)
	}

	// The secret changes, so the row shows as changed, as terraform shows it,
	// with both sides masked. The unchanged name stays hidden.
	if rows := report.Plan.Modules[0].Changes[0].Rows; len(rows) != 1 || rows[0].Name != "value" || !rows[0].Changed || !rows[0].Sensitive ||
		rows[0].Before != "(sensitive)" || rows[0].After != "(sensitive)" {
		t.Errorf("Rows = %+v, want one changed, masked value row", rows)
	}
	if got := report.Plan.Modules[0].Changes[0].HiddenUnchanged; got != 1 {
		t.Errorf("HiddenUnchanged = %d, want 1 (the name)", got)
	}
	assertNoLeak(t, report, "old-secret", "new-secret")

	// On a create every row shows; the masked one shows as masked.
	rc = fixtures.Change("aws_ssm_parameter.token", tfjson.Actions{tfjson.ActionCreate}, nil,
		map[string]any{"name": "token", "value": "new-secret"})
	rc.Change.AfterSensitive = map[string]any{"value": true}
	report, err = view.BuildPlan(fixtures.Plan(t, rc), ".")
	if err != nil {
		t.Fatalf("BuildPlan() unexpected error: %v", err)
	}
	rows := report.Plan.Modules[0].Changes[0].Rows
	want := []view.AttrDiff{
		{Name: "name", After: "token", Changed: true},
		{Name: "value", After: "(sensitive)", Changed: true, Sensitive: true},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Errorf("Rows =\n %+v\nwant\n %+v", rows, want)
	}
	assertNoLeak(t, report, "new-secret")
}

func TestBuildPlan_unknown(t *testing.T) {
	t.Parallel()

	// A value Terraform cannot know until apply is reported as such, counts
	// as a change even when nothing was there before, and stays visible on an
	// update because it is a change.
	rc := fixtures.Change("aws_sqs_queue.orders", tfjson.Actions{tfjson.ActionUpdate},
		map[string]any{"name": "orders", "arn": "arn:aws:sqs:us-east-1:123456789012:orders"},
		map[string]any{"name": "orders"})
	rc.Change.AfterUnknown = map[string]any{"arn": true, "url": true}

	report, err := view.BuildPlan(fixtures.Plan(t, rc), ".")
	if err != nil {
		t.Fatalf("BuildPlan() unexpected error: %v", err)
	}

	rows := report.Plan.Modules[0].Changes[0].Rows
	want := []view.AttrDiff{
		{Name: "arn", Before: "arn:aws:sqs:us-east-1:123456789012:orders", After: "(known after apply)", Changed: true, Unknown: true},
		{Name: "url", After: "(known after apply)", Changed: true, Unknown: true},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Errorf("Rows =\n %+v\nwant\n %+v", rows, want)
	}
	if got := report.Plan.Modules[0].Changes[0].HiddenUnchanged; got != 1 {
		t.Errorf("HiddenUnchanged = %d, want 1 (the name)", got)
	}
}

// The diff is a tree: objects and lists carry their members, scalars carry
// their two sides, and an update keeps only what changes at every level.
func TestBuildPlan_diffTree(t *testing.T) {
	t.Parallel()

	update, create := tfjson.Actions{tfjson.ActionUpdate}, tfjson.Actions{tfjson.ActionCreate}
	replace := tfjson.Actions{tfjson.ActionDelete, tfjson.ActionCreate}
	noop := tfjson.Actions{tfjson.ActionNoop}

	tests := []struct {
		name         string
		actions      tfjson.Actions
		before       map[string]any
		after        map[string]any
		unknown      any
		beforeSecret any
		afterSecret  any
		replacePaths []any
		wantRows     []view.AttrDiff
		wantHidden   int
		secrets      []string
	}{
		{
			name:    "nested objects and lists become members, unchanged siblings are counted",
			actions: update,
			before: map[string]any{
				"tags":        map[string]any{"app": "brew-and-bean", "tier": "api"},
				"environment": []any{map[string]any{"variables": map[string]any{"TABLE": "orders", "REGION": "us-east-1"}}},
			},
			after: map[string]any{
				"tags":        map[string]any{"app": "brew-and-bean", "tier": "web"},
				"environment": []any{map[string]any{"variables": map[string]any{"TABLE": "preorders", "REGION": "us-east-1"}}},
			},
			wantRows: []view.AttrDiff{
				{Name: "environment", Changed: true, Children: []view.AttrDiff{
					{Name: "[0]", Changed: true, Children: []view.AttrDiff{
						{Name: "variables", Changed: true, HiddenUnchanged: 1, Children: []view.AttrDiff{
							{Name: "TABLE", Before: "orders", After: "preorders", Changed: true},
						}},
					}},
				}},
				{Name: "tags", Changed: true, HiddenUnchanged: 1, Children: []view.AttrDiff{
					{Name: "tier", Before: "api", After: "web", Changed: true},
				}},
			},
		},
		{
			name:    "list elements pair up by index",
			actions: update,
			before:  map[string]any{"ports": []any{80, 443}},
			after:   map[string]any{"ports": []any{80, 8443}},
			wantRows: []view.AttrDiff{
				{Name: "ports", Changed: true, HiddenUnchanged: 1, Children: []view.AttrDiff{
					{Name: "[1]", Before: "443", After: "8443", Changed: true},
				}},
			},
		},
		{
			name:    "a removed block shows every member leaving",
			actions: update,
			before:  map[string]any{"name": "t", "logging": map[string]any{"bucket": "logs"}},
			after:   map[string]any{"name": "t", "logging": nil},
			wantRows: []view.AttrDiff{
				{Name: "logging", Changed: true, Children: []view.AttrDiff{
					{Name: "bucket", Before: "logs", Changed: true},
				}},
			},
			wantHidden: 1,
		},
		{
			name:       "empty containers compare as literals",
			actions:    update,
			before:     map[string]any{"name": "a", "tags": map[string]any{}},
			after:      map[string]any{"name": "b", "tags": map[string]any{}},
			wantRows:   []view.AttrDiff{{Name: "name", Before: "a", After: "b", Changed: true}},
			wantHidden: 1,
		},
		{
			name:     "a value that changes shape compares as literals",
			actions:  update,
			before:   map[string]any{"x": "str"},
			after:    map[string]any{"x": map[string]any{"a": 1}},
			wantRows: []view.AttrDiff{{Name: "x", Before: "str", After: `{"a":1}`, Changed: true}},
		},
		{
			name:    "a sensitive object is masked whole",
			actions: create,
			after: map[string]any{
				"name": "token",
				"tags": map[string]any{"owner": "secret-owner"},
			},
			afterSecret: map[string]any{"tags": true},
			wantRows: []view.AttrDiff{
				{Name: "name", After: "token", Changed: true},
				{Name: "tags", After: "(sensitive)", Changed: true, Sensitive: true},
			},
			secrets: []string{"secret-owner"},
		},
		{
			name:    "an unknown object is a leaf",
			actions: update,
			before:  map[string]any{"name": "t", "tags_all": map[string]any{"a": "b"}},
			after:   map[string]any{"name": "t"},
			unknown: map[string]any{"tags_all": true},
			wantRows: []view.AttrDiff{
				{Name: "tags_all", Before: `{"a":"b"}`, After: "(known after apply)", Changed: true, Unknown: true},
			},
			wantHidden: 1,
		},
		{
			name:    "unknown list elements are marked one by one",
			actions: create,
			after:   map[string]any{"subnets": []any{"subnet-a", nil}},
			unknown: map[string]any{"subnets": []any{false, true}},
			wantRows: []view.AttrDiff{
				{Name: "subnets", Changed: true, Children: []view.AttrDiff{
					{Name: "[0]", After: "subnet-a", Changed: true},
					{Name: "[1]", After: "(known after apply)", Changed: true, Unknown: true},
				}},
			},
		},
		{
			name:    "replace paths mark the attributes forcing the replacement",
			actions: replace,
			before: map[string]any{
				"name": "q", "fifo_queue": false,
				"ingress": []any{map[string]any{"cidr": "10.0.0.0/8", "port": 443}},
			},
			after: map[string]any{
				"name": "q", "fifo_queue": true,
				"ingress": []any{map[string]any{"cidr": "10.0.0.0/16", "port": 443}},
			},
			replacePaths: []any{[]any{"fifo_queue"}, []any{"ingress", 0, "cidr"}},
			wantRows: []view.AttrDiff{
				{Name: "fifo_queue", Before: "false", After: "true", Changed: true, ForcesReplace: true},
				{Name: "ingress", Changed: true, Children: []view.AttrDiff{
					{Name: "[0]", Changed: true, HiddenUnchanged: 1, Children: []view.AttrDiff{
						{Name: "cidr", Before: "10.0.0.0/8", After: "10.0.0.0/16", Changed: true, ForcesReplace: true},
					}},
				}},
			},
			wantHidden: 1,
		},
		{
			name:    "a no-op keeps every member, none changed",
			actions: noop,
			before:  map[string]any{"name": "t", "tags": map[string]any{"a": "b"}},
			after:   map[string]any{"name": "t", "tags": map[string]any{"a": "b"}},
			wantRows: []view.AttrDiff{
				{Name: "name", Before: "t", After: "t"},
				{Name: "tags", Children: []view.AttrDiff{{Name: "a", Before: "b", After: "b"}}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rc := fixtures.Change("aws_thing.t", tt.actions, tt.before, tt.after)
			rc.Change.AfterUnknown = tt.unknown
			rc.Change.BeforeSensitive = tt.beforeSecret
			rc.Change.AfterSensitive = tt.afterSecret
			rc.Change.ReplacePaths = tt.replacePaths

			report, err := view.BuildPlan(fixtures.Plan(t, rc), ".")
			if err != nil {
				t.Fatalf("BuildPlan() unexpected error: %v", err)
			}
			var change view.ResourceChange
			if len(report.Plan.Modules) > 0 {
				change = report.Plan.Modules[0].Changes[0]
			} else {
				change = report.Plan.Untouched[0].Changes[0]
			}
			if !reflect.DeepEqual(change.Rows, tt.wantRows) {
				t.Errorf("Rows =\n %+v\nwant\n %+v", change.Rows, tt.wantRows)
			}
			if change.HiddenUnchanged != tt.wantHidden {
				t.Errorf("HiddenUnchanged = %d, want %d", change.HiddenUnchanged, tt.wantHidden)
			}
			assertNoLeak(t, report, tt.secrets...)
		})
	}
}

func TestBuildState_sensitiveAttributes(t *testing.T) {
	t.Parallel()

	values := map[string]any{
		"name":  "token",
		"value": "the-secret",
		"tags":  map[string]any{"app": "brew-and-bean", "owner": "secret-owner"},
	}

	tests := []struct {
		name    string
		marks   string
		want    []view.Attr
		secrets []string
	}{
		{
			name:  "a marked member is masked, its siblings shown",
			marks: `{"value": true, "tags": {"owner": true}}`,
			want: []view.Attr{
				{Name: "name", Value: "token"},
				{Name: "tags", Children: []view.Attr{
					{Name: "app", Value: "brew-and-bean"},
					{Name: "owner", Value: "(sensitive)", Sensitive: true},
				}},
				{Name: "value", Value: "(sensitive)", Sensitive: true},
			},
			secrets: []string{"the-secret", "secret-owner"},
		},
		{
			name:  "a marked object is masked whole",
			marks: `{"value": true, "tags": true}`,
			want: []view.Attr{
				{Name: "name", Value: "token"},
				{Name: "tags", Value: "(sensitive)", Sensitive: true},
				{Name: "value", Value: "(sensitive)", Sensitive: true},
			},
			secrets: []string{"the-secret", "secret-owner", "brew-and-bean"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := fixtures.Resource("aws_ssm_parameter.token", values)
			r.SensitiveValues = json.RawMessage(tt.marks)

			report, err := view.BuildState(fixtures.State(t, &tfjson.StateModule{Resources: []*tfjson.StateResource{r}}, nil), ".")
			if err != nil {
				t.Fatalf("BuildState() unexpected error: %v", err)
			}
			got := report.State.Modules[0].Resources[0].Attributes
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Attributes =\n %+v\nwant\n %+v", got, tt.want)
			}
			assertNoLeak(t, report, tt.secrets...)
		})
	}
}

func TestBuildState_sensitiveOutput(t *testing.T) {
	t.Parallel()

	report, err := view.BuildState(fixtures.State(t, &tfjson.StateModule{}, map[string]*tfjson.StateOutput{
		"webhook": {Value: "https://hooks.example/secret-path", Sensitive: true},
		"url":     {Value: "https://brewandbean.coffee"},
	}), ".")
	if err != nil {
		t.Fatalf("BuildState() unexpected error: %v", err)
	}

	want := []view.Output{
		{Name: "url", Value: "https://brewandbean.coffee"},
		{Name: "webhook", Value: "(sensitive)", Sensitive: true},
	}
	if !reflect.DeepEqual(report.State.Outputs, want) {
		t.Errorf("Outputs =\n %+v\nwant\n %+v", report.State.Outputs, want)
	}
	assertNoLeak(t, report, "secret-path")
}

// assertNoLeak marshals the whole report, as the server and the console-only
// paths would, and checks none of the raw values survive anywhere in it.
func assertNoLeak(t *testing.T, report *view.Report, secrets ...string) {
	t.Helper()
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshalling report: %v", err)
	}
	for _, secret := range secrets {
		if strings.Contains(string(encoded), secret) {
			t.Errorf("report leaks %q", secret)
		}
	}
}
