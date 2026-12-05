package view_test

import (
	"reflect"
	"strings"
	"testing"

	tfjson "github.com/hashicorp/terraform-json"
	"github.com/myerscode/tiv/internal/fixtures"
	"github.com/myerscode/tiv/internal/view"
)

// TestBuildPlan_deterministic builds the same plan repeatedly and expects the
// same report each time. Edge order in particular comes from walking the plan's
// configuration, which is a tree of maps, so without an explicit order it drifts
// between runs and the served payload cannot be diffed or cached.
func TestBuildPlan_deterministic(t *testing.T) {
	t.Parallel()

	content := fixtures.Sample(t, "Venti", "plan.json")
	first, err := view.BuildPlan(content, "samples/Venti")
	if err != nil {
		t.Fatalf("BuildPlan() unexpected error: %v", err)
	}
	if len(first.Graph.Edges) < 2 {
		t.Fatalf("the sample has %d edges; the test needs at least two to detect reordering", len(first.Graph.Edges))
	}

	// Map iteration order is randomised per range statement, so a handful of
	// builds is enough to expose an unordered walk.
	for i := range 20 {
		again, err := view.BuildPlan(content, "samples/Venti")
		if err != nil {
			t.Fatalf("BuildPlan() unexpected error on build %d: %v", i, err)
		}
		if !reflect.DeepEqual(again.Graph.Edges, first.Graph.Edges) {
			t.Fatalf("build %d ordered the edges differently:\n first %+v\n again %+v", i, first.Graph.Edges, again.Graph.Edges)
		}
		if !reflect.DeepEqual(again.Graph.Nodes, first.Graph.Nodes) {
			t.Fatalf("build %d ordered the nodes differently", i)
		}
	}
}

// configuredPlan is a plan with the configuration section terraform emits, which
// is where plan edges and module wiring come from.
func configuredPlan(t *testing.T, root *tfjson.ConfigModule, changes ...*tfjson.ResourceChange) []byte {
	t.Helper()
	return fixtures.Marshal(t, tfjson.Plan{
		FormatVersion:    "1.2",
		TerraformVersion: "1.9.8",
		ResourceChanges:  changes,
		Config:           &tfjson.Config{RootModule: root},
	})
}

// refs is an attribute expression that references the given addresses, listed
// the way terraform lists them: the attribute, the instance, then the resource.
func refs(references ...string) *tfjson.Expression {
	return &tfjson.Expression{ExpressionData: &tfjson.ExpressionData{References: references}}
}

func configResource(address string, expressions map[string]*tfjson.Expression) *tfjson.ConfigResource {
	resourceType, name, _ := strings.Cut(address, ".")
	return &tfjson.ConfigResource{Address: address, Mode: tfjson.ManagedResourceMode, Type: resourceType, Name: name, Expressions: expressions}
}

// Configuration names a resource once, however many instances count or
// for_each give it, so the edges have to fan out to the instances the plan
// actually changes.
func TestBuildPlan_indexedEdges(t *testing.T) {
	t.Parallel()

	create, update, noop := tfjson.Actions{tfjson.ActionCreate}, tfjson.Actions{tfjson.ActionUpdate}, tfjson.Actions{tfjson.ActionNoop}
	values := map[string]any{"id": "x"}

	tests := []struct {
		name    string
		root    *tfjson.ConfigModule
		changes []*tfjson.ResourceChange
		want    []view.GraphEdge
	}{
		{
			name: "count instance referencing a plain resource",
			root: &tfjson.ConfigModule{Resources: []*tfjson.ConfigResource{
				configResource("aws_vpc.main", nil),
				configResource("aws_subnet.private", map[string]*tfjson.Expression{"vpc_id": refs("aws_vpc.main.id", "aws_vpc.main")}),
			}},
			changes: []*tfjson.ResourceChange{
				fixtures.Change("aws_vpc.main", update, values, values),
				fixtures.Change("aws_subnet.private[0]", noop, values, values),
				fixtures.Change("aws_subnet.private[1]", create, nil, values),
			},
			// private[0] is untouched but uses the changed VPC, so it is in the
			// blast radius and keeps its edge.
			want: []view.GraphEdge{
				{From: "aws_subnet.private[0]", To: "aws_vpc.main", Links: []view.EdgeLink{{From: "vpc_id", To: "id"}}},
				{From: "aws_subnet.private[1]", To: "aws_vpc.main", Links: []view.EdgeLink{{From: "vpc_id", To: "id"}}},
			},
		},
		{
			name: "for_each instance referencing an indexed resource reaches its changed instances",
			root: &tfjson.ConfigModule{Resources: []*tfjson.ConfigResource{
				configResource("aws_subnet.private", nil),
				configResource("aws_route53_record.r", map[string]*tfjson.Expression{
					"zone_id": refs("aws_subnet.private[0].id", "aws_subnet.private[0]", "aws_subnet.private"),
				}),
			}},
			changes: []*tfjson.ResourceChange{
				fixtures.Change("aws_subnet.private[0]", create, nil, values),
				fixtures.Change("aws_subnet.private[1]", create, nil, values),
				fixtures.Change("aws_subnet.private[2]", noop, values, values),
				fixtures.Change(`aws_route53_record.r["www"]`, create, nil, values),
			},
			want: []view.GraphEdge{
				{From: `aws_route53_record.r["www"]`, To: "aws_subnet.private[0]", Links: []view.EdgeLink{{From: "zone_id", To: "id"}}},
				{From: `aws_route53_record.r["www"]`, To: "aws_subnet.private[1]"},
			},
		},
		{
			name: "an unchanged target gets no edge",
			root: &tfjson.ConfigModule{Resources: []*tfjson.ConfigResource{
				configResource("aws_vpc.main", nil),
				configResource("aws_subnet.private", map[string]*tfjson.Expression{"vpc_id": refs("aws_vpc.main.id", "aws_vpc.main")}),
			}},
			changes: []*tfjson.ResourceChange{
				fixtures.Change("aws_vpc.main", noop, values, values),
				fixtures.Change("aws_subnet.private[0]", create, nil, values),
			},
			want: []view.GraphEdge{},
		},
		{
			name: "module instances follow a variable up to the caller",
			root: &tfjson.ConfigModule{
				Resources: []*tfjson.ConfigResource{configResource("aws_kms_key.data", nil)},
				ModuleCalls: map[string]*tfjson.ModuleCall{"stores": {
					Expressions: map[string]*tfjson.Expression{"kms_key_arn": refs("aws_kms_key.data.arn", "aws_kms_key.data")},
					Module: &tfjson.ConfigModule{Resources: []*tfjson.ConfigResource{
						configResource("aws_s3_bucket.b", map[string]*tfjson.Expression{"kms_key_id": refs("var.kms_key_arn")}),
					}},
				}},
			},
			changes: []*tfjson.ResourceChange{
				fixtures.Change("aws_kms_key.data", create, nil, values),
				fixtures.Change(`module.stores["downtown"].aws_s3_bucket.b`, create, nil, values),
				fixtures.Change(`module.stores["uptown"].aws_s3_bucket.b`, create, nil, values),
			},
			want: []view.GraphEdge{
				{From: `module.stores["downtown"].aws_s3_bucket.b`, To: "aws_kms_key.data", Links: []view.EdgeLink{{From: "kms_key_arn", To: "arn"}}},
				{From: `module.stores["uptown"].aws_s3_bucket.b`, To: "aws_kms_key.data", Links: []view.EdgeLink{{From: "kms_key_arn", To: "arn"}}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			report, err := view.BuildPlan(configuredPlan(t, tt.root, tt.changes...), ".")
			if err != nil {
				t.Fatalf("BuildPlan() unexpected error: %v", err)
			}
			if !reflect.DeepEqual(report.Graph.Edges, tt.want) {
				t.Errorf("Graph.Edges =\n %+v\nwant\n %+v", report.Graph.Edges, tt.want)
			}
		})
	}
}

// A module called with count or for_each is described once in the
// configuration, so every instance shows the same inputs and outputs.
func TestBuildPlan_indexedModuleWiring(t *testing.T) {
	t.Parallel()

	root := &tfjson.ConfigModule{ModuleCalls: map[string]*tfjson.ModuleCall{"stores": {
		Expressions: map[string]*tfjson.Expression{"name": refs("var.store_name"), "region": refs()},
		Module: &tfjson.ConfigModule{
			Resources: []*tfjson.ConfigResource{configResource("aws_s3_bucket.b", nil)},
			Outputs:   map[string]*tfjson.ConfigOutput{"bucket_arn": {Expression: refs("aws_s3_bucket.b.arn")}},
		},
	}}}
	values := map[string]any{"id": "x"}
	report, err := view.BuildPlan(configuredPlan(t, root,
		fixtures.Change(`module.stores["downtown"].aws_s3_bucket.b`, tfjson.Actions{tfjson.ActionCreate}, nil, values),
		fixtures.Change(`module.stores["uptown"].aws_s3_bucket.b`, tfjson.Actions{tfjson.ActionUpdate}, values, values),
	), ".")
	if err != nil {
		t.Fatalf("BuildPlan() unexpected error: %v", err)
	}

	want := view.ModuleWiring{Inputs: []string{"name", "region"}, Outputs: []string{"bucket_arn"}}
	if len(report.Plan.Modules) != 2 {
		t.Fatalf("got %d modules, want the two instances", len(report.Plan.Modules))
	}
	for _, module := range report.Plan.Modules {
		if !reflect.DeepEqual(module.Wiring, want) {
			t.Errorf("%s wiring = %+v, want %+v", module.Address, module.Wiring, want)
		}
	}
}

// When a source cannot supply attribute labels, the graph says why in
// LinksNote; when it can, the note is empty.
func TestGraph_linksNote(t *testing.T) {
	t.Parallel()

	create := tfjson.Actions{tfjson.ActionCreate}
	values := map[string]any{"id": "x"}

	t.Run("a plan with configuration carries no note", func(t *testing.T) {
		t.Parallel()
		root := &tfjson.ConfigModule{Resources: []*tfjson.ConfigResource{
			configResource("aws_vpc.main", nil),
			configResource("aws_subnet.private", map[string]*tfjson.Expression{"vpc_id": refs("aws_vpc.main.id")}),
		}}
		report, err := view.BuildPlan(configuredPlan(t, root,
			fixtures.Change("aws_vpc.main", create, nil, values),
			fixtures.Change("aws_subnet.private[0]", create, nil, values),
		), ".")
		if err != nil {
			t.Fatalf("BuildPlan() unexpected error: %v", err)
		}
		if report.Graph.LinksNote != "" {
			t.Errorf("note = %q, want none", report.Graph.LinksNote)
		}
	})

	t.Run("a plan with no configuration explains the missing dependencies", func(t *testing.T) {
		t.Parallel()
		// fixtures.Plan builds a plan with resource changes but no Config.
		report, err := view.BuildPlan(fixtures.Plan(t,
			fixtures.Change("aws_vpc.main", create, nil, values),
		), ".")
		if err != nil {
			t.Fatalf("BuildPlan() unexpected error: %v", err)
		}
		if !strings.Contains(report.Graph.LinksNote, "no configuration") {
			t.Errorf("note = %q, want one about the missing configuration", report.Graph.LinksNote)
		}
	})

	t.Run("state explains that attributes are not recorded", func(t *testing.T) {
		t.Parallel()
		report := fixtures.StateReport(t, "Trenta")
		if !strings.Contains(report.Graph.LinksNote, "attributes") {
			t.Errorf("note = %q, want one about unrecorded attributes", report.Graph.LinksNote)
		}
	})
}

func TestBuildState_deterministic(t *testing.T) {
	t.Parallel()

	content := fixtures.Sample(t, "Venti", "state.json")
	first, err := view.BuildState(content, "samples/Venti")
	if err != nil {
		t.Fatalf("BuildState() unexpected error: %v", err)
	}
	for i := range 20 {
		again, err := view.BuildState(content, "samples/Venti")
		if err != nil {
			t.Fatalf("BuildState() unexpected error on build %d: %v", i, err)
		}
		if !reflect.DeepEqual(again.Graph, first.Graph) {
			t.Fatalf("build %d produced a different graph", i)
		}
	}
}
