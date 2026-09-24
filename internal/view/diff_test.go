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

	// Both sides mask to the same text, so the row reads as unchanged and an
	// update hides it with the rest. Whether shown or hidden, it never leaks.
	if rows := report.Plan.Modules[0].Changes[0].Rows; len(rows) != 0 {
		t.Errorf("Rows = %+v, want the masked row hidden as unchanged (an update shows changed rows only)", rows)
	}
	if got := report.Plan.Modules[0].Changes[0].HiddenUnchanged; got != 2 {
		t.Errorf("HiddenUnchanged = %d, want 2 (name and the masked value)", got)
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

func TestBuildPlan_nestedValues(t *testing.T) {
	t.Parallel()

	// Nested objects flatten to dotted keys; lists and other non-scalars are
	// rendered as JSON so they stay one row each.
	rc := fixtures.Change("aws_lambda_function.take_order", tfjson.Actions{tfjson.ActionUpdate},
		map[string]any{
			"tags":        map[string]any{"app": "brew-and-bean", "tier": "api"},
			"environment": []any{map[string]any{"variables": map[string]any{"TABLE": "orders"}}},
		},
		map[string]any{
			"tags":        map[string]any{"app": "brew-and-bean", "tier": "web"},
			"environment": []any{map[string]any{"variables": map[string]any{"TABLE": "preorders"}}},
		})

	report, err := view.BuildPlan(fixtures.Plan(t, rc), ".")
	if err != nil {
		t.Fatalf("BuildPlan() unexpected error: %v", err)
	}

	rows := report.Plan.Modules[0].Changes[0].Rows
	want := []view.AttrDiff{
		{Name: "environment", Before: `[{"variables":{"TABLE":"orders"}}]`, After: `[{"variables":{"TABLE":"preorders"}}]`, Changed: true},
		{Name: "tags.tier", Before: "api", After: "web", Changed: true},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Errorf("Rows =\n %+v\nwant\n %+v", rows, want)
	}
	if got := report.Plan.Modules[0].Changes[0].HiddenUnchanged; got != 1 {
		t.Errorf("HiddenUnchanged = %d, want 1 (tags.app)", got)
	}
}

func TestBuildState_sensitiveAttributes(t *testing.T) {
	t.Parallel()

	r := fixtures.Resource("aws_ssm_parameter.token", map[string]any{
		"name":  "token",
		"value": "the-secret",
		"tags":  map[string]any{"app": "brew-and-bean", "owner": "secret-owner"},
	})
	r.SensitiveValues = json.RawMessage(`{"value": true, "tags": {"owner": true}}`)

	report, err := view.BuildState(fixtures.State(t, &tfjson.StateModule{Resources: []*tfjson.StateResource{r}}, nil), ".")
	if err != nil {
		t.Fatalf("BuildState() unexpected error: %v", err)
	}

	want := []view.Attr{
		{Name: "name", Value: "token"},
		{Name: "tags.app", Value: "brew-and-bean"},
		{Name: "tags.owner", Value: "(sensitive)", Sensitive: true},
		{Name: "value", Value: "(sensitive)", Sensitive: true},
	}
	got := report.State.Modules[0].Resources[0].Attributes
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Attributes =\n %+v\nwant\n %+v", got, want)
	}
	assertNoLeak(t, report, "the-secret", "secret-owner")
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
