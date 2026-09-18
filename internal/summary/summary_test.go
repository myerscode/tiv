package summary_test

import (
	"reflect"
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
		})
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
