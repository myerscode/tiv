package summary_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-config-inspect/tfconfig"
	tfjson "github.com/hashicorp/terraform-json"
	"github.com/myerscode/tiv/internal/fixtures"
	"github.com/myerscode/tiv/internal/summary"
	"github.com/myerscode/tiv/internal/view"
)

func TestBuildState(t *testing.T) {
	t.Parallel()

	content := fixtures.State(t,
		&tfjson.StateModule{
			Resources: []*tfjson.StateResource{
				fixtures.Resource("aws_route53_zone.shop", nil),
				fixtures.Resource("data.aws_region.current", nil),
			},
			ChildModules: []*tfjson.StateModule{{
				Address: "module.ordering",
				Resources: []*tfjson.StateResource{
					fixtures.Resource("module.ordering.aws_sqs_queue.orders", nil),
					fixtures.Resource("module.ordering.aws_sqs_queue.dead_letters", nil),
				},
			}},
		},
		map[string]*tfjson.StateOutput{
			"zone_name": {Value: "brewandbean.coffee"},
			"api_url":   {Value: "https://api.brewandbean.coffee"},
		},
	)

	info, err := summary.BuildState(content)
	if err != nil {
		t.Fatalf("BuildState() unexpected error: %v", err)
	}

	if info.TerraformVersion != "1.9.8" || info.FormatVersion != "1.0" {
		t.Errorf("versions = %q / %q, want terraform 1.9.8, format 1.0", info.TerraformVersion, info.FormatVersion)
	}
	if info.ResourceCount != 4 || info.ManagedCount != 3 || info.DataCount != 1 {
		t.Errorf("counts = %d total, %d managed, %d data; want 4, 3, 1", info.ResourceCount, info.ManagedCount, info.DataCount)
	}
	if want := map[string]int{"aws_route53_zone": 1, "aws_region": 1, "aws_sqs_queue": 2}; !reflect.DeepEqual(info.ByType, want) {
		t.Errorf("ByType = %v, want %v", info.ByType, want)
	}
	if want := map[string]int{fixtures.AWS: 4}; !reflect.DeepEqual(info.ByProvider, want) {
		t.Errorf("ByProvider = %v, want %v", info.ByProvider, want)
	}
	if want := []string{"module.ordering"}; !reflect.DeepEqual(info.Modules, want) {
		t.Errorf("Modules = %v, want %v", info.Modules, want)
	}
	if want := []string{"api_url", "zone_name"}; !reflect.DeepEqual(info.Outputs, want) {
		t.Errorf("Outputs = %v, want them sorted: %v", info.Outputs, want)
	}
	if got := addressesOf(info.Resources); !reflect.DeepEqual(got, []string{
		"aws_route53_zone.shop",
		"data.aws_region.current",
		"module.ordering.aws_sqs_queue.dead_letters",
		"module.ordering.aws_sqs_queue.orders",
	}) {
		t.Errorf("Resources = %v, want them sorted by address", got)
	}
}

func TestBuildPlan(t *testing.T) {
	t.Parallel()

	before := map[string]any{"name": "old"}
	after := map[string]any{"name": "new"}
	content := fixtures.Plan(t,
		fixtures.Change("aws_s3_bucket.website", tfjson.Actions{tfjson.ActionCreate}, nil, after),
		fixtures.Change("aws_sqs_queue.orders", tfjson.Actions{tfjson.ActionUpdate}, before, after),
		fixtures.Change("aws_sqs_queue.alerts", tfjson.Actions{tfjson.ActionUpdate}, before, after),
		fixtures.Change("aws_budgets_budget.monthly", tfjson.Actions{tfjson.ActionDelete}, before, nil),
		fixtures.Change("aws_sqs_queue.fifo", tfjson.Actions{tfjson.ActionDelete, tfjson.ActionCreate}, before, after),
		fixtures.Change("data.aws_region.current", tfjson.Actions{tfjson.ActionRead}, nil, after),
		fixtures.Change("aws_route53_zone.shop", tfjson.Actions{tfjson.ActionNoop}, before, before),
	)

	info, err := summary.BuildPlan(content)
	if err != nil {
		t.Fatalf("BuildPlan() unexpected error: %v", err)
	}

	if info.TerraformVersion != "1.9.8" || info.FormatVersion != "1.2" {
		t.Errorf("versions = %q / %q, want terraform 1.9.8, format 1.2", info.TerraformVersion, info.FormatVersion)
	}
	got := counts{info.Total, info.Add, info.Change, info.Destroy, info.Replace, info.Read, info.Unchanged}
	if want := (counts{Total: 7, Add: 1, Change: 2, Destroy: 1, Replace: 1, Read: 1, Unchanged: 1}); got != want {
		t.Errorf("counts = %+v, want %+v", got, want)
	}

	// ByAction names every affected resource under its action, sorted.
	want := map[string][]string{
		view.ActionCreate:  {"aws_s3_bucket.website"},
		view.ActionUpdate:  {"aws_sqs_queue.alerts", "aws_sqs_queue.orders"},
		view.ActionDelete:  {"aws_budgets_budget.monthly"},
		view.ActionReplace: {"aws_sqs_queue.fifo"},
		view.ActionRead:    {"data.aws_region.current"},
		view.ActionNoop:    {"aws_route53_zone.shop"},
	}
	if !reflect.DeepEqual(info.ByAction, want) {
		t.Errorf("ByAction =\n %v\nwant\n %v", info.ByAction, want)
	}
}

func TestBuildHCL(t *testing.T) {
	t.Parallel()

	module := &tfconfig.Module{
		Path:         "/work/shop",
		RequiredCore: []string{">= 1.5"},
		RequiredProviders: map[string]*tfconfig.ProviderRequirement{
			"aws": {Source: "hashicorp/aws", VersionConstraints: []string{"~> 5.0"}},
		},
		ManagedResources: map[string]*tfconfig.Resource{
			"aws_s3_bucket.website": {Type: "aws_s3_bucket", Name: "website", Provider: tfconfig.ProviderRef{Name: "aws"}},
			"aws_s3_bucket.assets":  {Type: "aws_s3_bucket", Name: "assets", Provider: tfconfig.ProviderRef{Name: "aws"}},
			"aws_route53_zone.shop": {Type: "aws_route53_zone", Name: "shop", Provider: tfconfig.ProviderRef{Name: "aws"}},
		},
		DataResources: map[string]*tfconfig.Resource{
			"data.aws_region.current": {Type: "aws_region", Name: "current", Provider: tfconfig.ProviderRef{Name: "aws"}},
		},
		ModuleCalls: map[string]*tfconfig.ModuleCall{
			"storefront": {Name: "storefront", Source: "./modules/storefront"},
			"ordering":   {Name: "ordering", Source: "brew/ordering/aws", Version: "1.2.0"},
		},
		Variables: map[string]*tfconfig.Variable{
			"region":      {Name: "region", Type: "string", Default: "us-east-1"},
			"bucket_name": {Name: "bucket_name", Type: "string", Description: "Assets bucket.", Required: true},
			"api_token":   {Name: "api_token", Type: "string", Required: true, Sensitive: true},
		},
		Outputs: map[string]*tfconfig.Output{
			"website_url": {Name: "website_url"},
			"api_url":     {Name: "api_url"},
		},
	}

	info := summary.BuildHCL(module)

	if info.Path != "/work/shop" {
		t.Errorf("Path = %q, want /work/shop", info.Path)
	}
	if info.ManagedCount != 3 || info.DataCount != 1 {
		t.Errorf("counts = %d managed, %d data; want 3 and 1", info.ManagedCount, info.DataCount)
	}
	if want := map[string]int{"aws_s3_bucket": 2, "aws_route53_zone": 1, "aws_region": 1}; !reflect.DeepEqual(info.ByType, want) {
		t.Errorf("ByType = %v, want %v", info.ByType, want)
	}
	if want := []string{">= 1.5"}; !reflect.DeepEqual(info.RequiredCore, want) {
		t.Errorf("RequiredCore = %v, want %v", info.RequiredCore, want)
	}
	if want := map[string]summary.ProviderRequirement{
		"aws": {Source: "hashicorp/aws", VersionConstraints: []string{"~> 5.0"}},
	}; !reflect.DeepEqual(info.RequiredProviders, want) {
		t.Errorf("RequiredProviders = %+v, want %+v", info.RequiredProviders, want)
	}

	// Everything with a name comes back sorted by it, so the summary reads
	// the same no matter how the maps iterated.
	if want := []summary.ModuleCallInfo{
		{Name: "ordering", Source: "brew/ordering/aws", Version: "1.2.0"},
		{Name: "storefront", Source: "./modules/storefront"},
	}; !reflect.DeepEqual(info.ModuleCalls, want) {
		t.Errorf("ModuleCalls =\n %+v\nwant\n %+v", info.ModuleCalls, want)
	}
	if want := []summary.VariableInfo{
		{Name: "api_token", Type: "string", Required: true, Sensitive: true},
		{Name: "bucket_name", Type: "string", Description: "Assets bucket.", Required: true},
		{Name: "region", Type: "string"},
	}; !reflect.DeepEqual(info.Variables, want) {
		t.Errorf("Variables =\n %+v\nwant\n %+v", info.Variables, want)
	}
	if want := []string{"api_url", "website_url"}; !reflect.DeepEqual(info.Outputs, want) {
		t.Errorf("Outputs = %v, want %v", info.Outputs, want)
	}
	if got := addressesOf(info.Resources); !reflect.DeepEqual(got, []string{
		"aws_route53_zone.shop",
		"aws_s3_bucket.assets",
		"aws_s3_bucket.website",
		"data.aws_region.current",
	}) {
		t.Errorf("Resources = %v, want them sorted by address with data. prefixed", got)
	}
}

// TestBuildState_agreesWithView and TestBuildPlan_agreesWithView hold the two
// packages that count a report independently to the same answer on real data.
func TestBuildState_agreesWithView(t *testing.T) {
	t.Parallel()

	for _, size := range fixtures.Sizes {
		t.Run(size, func(t *testing.T) {
			t.Parallel()
			content := fixtures.Sample(t, size, "state.json")
			info, err := summary.BuildState(content)
			if err != nil {
				t.Fatalf("BuildState() unexpected error: %v", err)
			}
			sv := fixtures.StateReport(t, size).State

			if info.ManagedCount != sv.Managed || info.DataCount != sv.Data {
				t.Errorf("summary counts %d/%d managed/data, view counts %d/%d", info.ManagedCount, info.DataCount, sv.Managed, sv.Data)
			}
			if !reflect.DeepEqual(info.ByProvider, sv.Providers) {
				t.Errorf("summary providers %v, view providers %v", info.ByProvider, sv.Providers)
			}
			if len(info.Modules) != sv.ChildModules() {
				t.Errorf("summary lists %d modules, view lists %d", len(info.Modules), sv.ChildModules())
			}
			if len(info.Outputs) != len(sv.Outputs) {
				t.Errorf("summary lists %d outputs, view lists %d", len(info.Outputs), len(sv.Outputs))
			}
		})
	}
}

func TestBuildPlan_agreesWithView(t *testing.T) {
	t.Parallel()

	for _, size := range fixtures.Sizes {
		t.Run(size, func(t *testing.T) {
			t.Parallel()
			info, err := summary.BuildPlan(fixtures.Sample(t, size, "plan.json"))
			if err != nil {
				t.Fatalf("BuildPlan() unexpected error: %v", err)
			}
			pv := fixtures.PlanReport(t, size).Plan

			got := counts{Add: info.Add, Change: info.Change, Destroy: info.Destroy, Replace: info.Replace, Read: info.Read, Unchanged: info.Unchanged}
			want := counts{Add: pv.Add, Change: pv.Change, Destroy: pv.Destroy, Replace: pv.Replace, Read: pv.Read, Unchanged: pv.Unchanged}
			if got != want {
				t.Errorf("summary counts %+v, view counts %+v", got, want)
			}

			// The two also agree on what surrounds the counts.
			if len(info.Drifted) != pv.Drifted || len(info.Moved) != len(pv.Moves) {
				t.Errorf("summary has %d drifted and %d moved, view has %d and %d", len(info.Drifted), len(info.Moved), pv.Drifted, len(pv.Moves))
			}
			changedOutputs := 0
			for action, names := range info.OutputsByAction {
				if action != view.ActionNoop {
					changedOutputs += len(names)
				}
			}
			if changedOutputs != len(pv.Outputs) || len(info.OutputsByAction[view.ActionNoop]) != pv.UnchangedOutputs {
				t.Errorf("summary outputs %v, view has %d changed and %d unchanged", info.OutputsByAction, len(pv.Outputs), pv.UnchangedOutputs)
			}
			if info.Complete != pv.Complete || info.Errored != pv.Errored {
				t.Errorf("summary complete/errored = %v/%v, view %v/%v", info.Complete, info.Errored, pv.Complete, pv.Errored)
			}
		})
	}
}

// A summary carries what a script deciding on a plan needs beyond the counts:
// what drifted, what moved, what happens to the outputs, and whether the plan
// is the whole story.
func TestBuildPlan_explains(t *testing.T) {
	t.Parallel()

	values := map[string]any{"id": "x"}
	moved := fixtures.Change("module.shop.aws_sqs_queue.q", tfjson.Actions{tfjson.ActionNoop}, values, values)
	moved.PreviousAddress = "aws_sqs_queue.q"
	partial := false
	plan := tfjson.Plan{
		FormatVersion: "1.2",
		Complete:      &partial,
		ResourceChanges: []*tfjson.ResourceChange{
			moved,
			fixtures.Change("aws_route53_zone.shop", tfjson.Actions{tfjson.ActionUpdate}, values, values),
		},
		ResourceDrift: []*tfjson.ResourceChange{
			fixtures.Change("aws_s3_bucket.assets", tfjson.Actions{tfjson.ActionUpdate}, values, values),
			fixtures.Change("aws_route53_zone.shop", tfjson.Actions{tfjson.ActionUpdate}, values, values),
		},
		OutputChanges: map[string]*tfjson.Change{
			"url":   {Actions: tfjson.Actions{tfjson.ActionCreate}, After: "http://x"},
			"count": {Actions: tfjson.Actions{tfjson.ActionUpdate}, Before: 1, After: 2},
			"same":  {Actions: tfjson.Actions{tfjson.ActionNoop}, Before: "y", After: "y"},
		},
	}

	info, err := summary.BuildPlan(fixtures.Marshal(t, plan))
	if err != nil {
		t.Fatalf("BuildPlan() unexpected error: %v", err)
	}

	if want := []string{"aws_route53_zone.shop", "aws_s3_bucket.assets"}; !reflect.DeepEqual(info.Drifted, want) {
		t.Errorf("Drifted = %v, want %v sorted", info.Drifted, want)
	}
	if want := []summary.MoveInfo{{From: "aws_sqs_queue.q", To: "module.shop.aws_sqs_queue.q"}}; !reflect.DeepEqual(info.Moved, want) {
		t.Errorf("Moved = %v, want %v", info.Moved, want)
	}
	wantOutputs := map[string][]string{
		view.ActionCreate: {"url"},
		view.ActionUpdate: {"count"},
		view.ActionNoop:   {"same"},
	}
	if !reflect.DeepEqual(info.OutputsByAction, wantOutputs) {
		t.Errorf("OutputsByAction = %v, want %v", info.OutputsByAction, wantOutputs)
	}
	if info.Complete || info.Errored {
		t.Errorf("Complete = %v, Errored = %v; want a partial plan without errors", info.Complete, info.Errored)
	}

	// errored is newer than the library's struct, so it is read from the JSON
	// itself; a plan without either flag is complete and fine.
	var raw map[string]any
	if err := json.Unmarshal(fixtures.Plan(t), &raw); err != nil {
		t.Fatalf("decoding fixture: %v", err)
	}
	plain, err := summary.BuildPlan(fixtures.Marshal(t, raw))
	if err != nil {
		t.Fatalf("BuildPlan() unexpected error: %v", err)
	}
	if !plain.Complete || plain.Errored {
		t.Errorf("plain plan Complete = %v, Errored = %v; want complete and not errored", plain.Complete, plain.Errored)
	}
	raw["errored"] = true
	errored, err := summary.BuildPlan(fixtures.Marshal(t, raw))
	if err != nil {
		t.Fatalf("BuildPlan() unexpected error: %v", err)
	}
	if !errored.Errored {
		t.Error("Errored = false for a plan that says errored: true")
	}
}

// counts is the comparable projection of a plan's headline numbers.
type counts struct{ Total, Add, Change, Destroy, Replace, Read, Unchanged int }

// addressesOf lists resource addresses in the order given.
func addressesOf(resources []summary.ResourceInfo) []string {
	addresses := make([]string, 0, len(resources))
	for _, r := range resources {
		addresses = append(addresses, r.Address)
	}
	return addresses
}

func TestBuildState_errors(t *testing.T) {
	t.Parallel()

	for _, input := range []string{"", "not json", `{"format_version": 12}`} {
		t.Run(input, func(t *testing.T) {
			t.Parallel()
			info, err := summary.BuildState([]byte(input))
			if err == nil {
				t.Fatalf("BuildState() = %+v, want an error", info)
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
			info, err := summary.BuildState(tt.input)
			if err != nil {
				t.Fatalf("BuildState() unexpected error: %v", err)
			}
			if info.ResourceCount != 0 || info.ManagedCount != 0 || info.DataCount != 0 {
				t.Errorf("counts = %d/%d/%d, want zero", info.ResourceCount, info.ManagedCount, info.DataCount)
			}
			// Empty collections marshal as {} and [], never null, so the JSON
			// output keeps its shape for whoever consumes it.
			encoded, err := json.Marshal(info)
			if err != nil {
				t.Fatalf("marshalling: %v", err)
			}
			for _, want := range []string{`"by_type":{}`, `"by_provider":{}`, `"modules":[]`, `"outputs":[]`, `"resources":[]`} {
				if !strings.Contains(string(encoded), want) {
					t.Errorf("JSON is missing %s:\n%s", want, encoded)
				}
			}
		})
	}
}

func TestBuildPlan_errors(t *testing.T) {
	t.Parallel()

	for _, input := range []string{"", "not json", `{"format_version": 12}`} {
		t.Run(input, func(t *testing.T) {
			t.Parallel()
			info, err := summary.BuildPlan([]byte(input))
			if err == nil {
				t.Fatalf("BuildPlan() = %+v, want an error", info)
			}
			if !strings.Contains(err.Error(), "parsing plan representation") {
				t.Errorf("error %q does not say what it was doing", err)
			}
		})
	}
}

func TestBuildPlan_empty(t *testing.T) {
	t.Parallel()

	info, err := summary.BuildPlan(fixtures.Plan(t))
	if err != nil {
		t.Fatalf("BuildPlan() unexpected error: %v", err)
	}
	if info.Total != 0 || info.Add != 0 || info.Unchanged != 0 {
		t.Errorf("counts = %+v, want zero", *info)
	}
	if info.ByAction == nil || len(info.ByAction) != 0 {
		t.Errorf("ByAction = %v, want an empty map", info.ByAction)
	}
	// The lists a script reads are present and empty rather than null.
	if info.Drifted == nil || info.Moved == nil || info.OutputsByAction == nil {
		t.Errorf("Drifted = %v, Moved = %v, OutputsByAction = %v; want empty, not missing", info.Drifted, info.Moved, info.OutputsByAction)
	}
	if !info.Complete || info.Errored {
		t.Errorf("Complete = %v, Errored = %v; an empty plan is complete and fine", info.Complete, info.Errored)
	}
}

func TestBuildPlan_nilChange(t *testing.T) {
	t.Parallel()

	broken := fixtures.Change("aws_s3_bucket.website", tfjson.Actions{tfjson.ActionCreate}, nil, map[string]any{"bucket": "x"})
	broken.Change = nil
	info, err := summary.BuildPlan(fixtures.Plan(t, broken))
	if err != nil {
		t.Fatalf("BuildPlan() unexpected error: %v", err)
	}
	if info.Total != 0 {
		t.Errorf("Total = %d, want 0: a resource with no change object is not a change", info.Total)
	}
}

func TestBuildHCL_empty(t *testing.T) {
	t.Parallel()

	info := summary.BuildHCL(&tfconfig.Module{Path: "/work/empty"})

	if info.ManagedCount != 0 || info.DataCount != 0 {
		t.Errorf("counts = %d/%d, want zero", info.ManagedCount, info.DataCount)
	}
	encoded, err := json.Marshal(info)
	if err != nil {
		t.Fatalf("marshalling: %v", err)
	}
	for _, want := range []string{`"by_type":{}`, `"required_providers":{}`, `"module_calls":[]`, `"variables":[]`, `"outputs":[]`, `"resources":[]`} {
		if !strings.Contains(string(encoded), want) {
			t.Errorf("JSON is missing %s:\n%s", want, encoded)
		}
	}
}

func TestBuildHCL_variables(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		variable *tfconfig.Variable
		want     summary.VariableInfo
	}{
		{
			name:     "no default means required",
			variable: &tfconfig.Variable{Name: "bucket", Type: "string", Required: true},
			want:     summary.VariableInfo{Name: "bucket", Type: "string", Required: true},
		},
		{
			name:     "a default means optional",
			variable: &tfconfig.Variable{Name: "region", Type: "string", Default: "us-east-1"},
			want:     summary.VariableInfo{Name: "region", Type: "string"},
		},
		{
			name:     "a null default is still a default",
			variable: &tfconfig.Variable{Name: "kms_key", Type: "string", Default: nil},
			want:     summary.VariableInfo{Name: "kms_key", Type: "string"},
		},
		{
			name:     "sensitive is carried",
			variable: &tfconfig.Variable{Name: "token", Sensitive: true, Required: true},
			want:     summary.VariableInfo{Name: "token", Sensitive: true, Required: true},
		},
		{
			name:     "description is carried",
			variable: &tfconfig.Variable{Name: "env", Description: "Deployment environment."},
			want:     summary.VariableInfo{Name: "env", Description: "Deployment environment."},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			info := summary.BuildHCL(&tfconfig.Module{
				Variables: map[string]*tfconfig.Variable{tt.variable.Name: tt.variable},
			})
			if len(info.Variables) != 1 || info.Variables[0] != tt.want {
				t.Errorf("Variables = %+v, want [%+v]", info.Variables, tt.want)
			}
		})
	}
}

// Sections is what both renderers print: every source present becomes labelled
// lines in a fixed order, every source missing becomes its note, and a plan
// that is not the whole story warns before its numbers.
func TestSections(t *testing.T) {
	t.Parallel()

	stateInfo, err := summary.BuildState(fixtures.Sample(t, "Trenta", "state.json"))
	if err != nil {
		t.Fatalf("BuildState() unexpected error: %v", err)
	}
	stateInfo.Source, stateInfo.Path = "local file", "state.json"
	planInfo, err := summary.BuildPlan(fixtures.Sample(t, "Trenta", "plan.json"))
	if err != nil {
		t.Fatalf("BuildPlan() unexpected error: %v", err)
	}
	planInfo.Source, planInfo.Complete = "file", false

	s := &summary.Summary{State: stateInfo, Plan: planInfo, HCLNote: "no configuration"}
	sections := s.Sections()

	labels := func(sec summary.Section) []string {
		out := make([]string, 0, len(sec.Lines))
		for _, line := range sec.Lines {
			out = append(out, line.Label)
		}
		return out
	}
	want := []struct {
		title  string
		note   string
		labels []string
	}{
		{title: "State", labels: []string{"Source", "Terraform", "Resources", "Providers", "Modules", "Outputs"}},
		{title: "Plan", labels: []string{"Warning", "Source", "Changes", "Drifted", "Moved", "Affected", "Outputs"}},
		{title: "Configuration (HCL)", note: "no configuration"},
	}
	if len(sections) != len(want) {
		t.Fatalf("got %d sections, want %d", len(sections), len(want))
	}
	for i, w := range want {
		got := sections[i]
		if got.Title != w.title || got.Note != w.note || !slices.Equal(labels(got), w.labels) {
			t.Errorf("section %d = %q note %q labels %v; want %q, %q, %v", i, got.Title, got.Note, labels(got), w.title, w.note, w.labels)
		}
	}

	plan := sections[1]
	if !plan.Lines[0].Warn || !strings.Contains(plan.Lines[0].Value, "partial plan") {
		t.Errorf("a partial plan's first line should be its warning, got %+v", plan.Lines[0])
	}
	values := map[string]string{}
	for _, line := range plan.Lines {
		values[line.Label] = line.Value
	}
	for label, want := range map[string]string{
		"Changes": "3 to add, 6 to change, 1 to destroy, 1 to replace (29 unchanged)",
		"Drifted": "1 changed outside Terraform — aws_route53_zone.shop",
		"Moved":   "1 — aws_dynamodb_table.loyalty_cards → module.ordering.aws_dynamodb_table.loyalty_cards",
		"Outputs": "1 to add — store_count (6 unchanged)",
	} {
		if values[label] != want {
			t.Errorf("%s = %q, want %q", label, values[label], want)
		}
	}
	if got := sections[0].Lines[0].Value; got != "local file (state.json)" {
		t.Errorf("state Source = %q, want the source with its path", got)
	}
}
