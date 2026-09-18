package graph_test

import (
	"bytes"
	"cmp"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/myerscode/tiv/internal/graph"
)

// wantGraph is the project both DOT fixtures describe: the Short coffee shop,
// with helper nodes for the provider, a variable, and an output that only the
// legacy format writes out.
var wantGraph = &graph.Graph{
	Nodes: []graph.Node{
		{ID: "aws_route53_record.www", Type: "aws_route53_record", Name: "www", Mode: "managed"},
		{ID: "aws_route53_zone.shop", Type: "aws_route53_zone", Name: "shop", Mode: "managed"},
		{ID: "aws_s3_bucket.website", Type: "aws_s3_bucket", Name: "website", Mode: "managed"},
		{ID: "aws_s3_bucket_policy.website", Type: "aws_s3_bucket_policy", Name: "website", Mode: "managed"},
		{ID: "aws_s3_bucket_website_configuration.website", Type: "aws_s3_bucket_website_configuration", Name: "website", Mode: "managed"},
		{ID: "data.aws_caller_identity.current", Type: "aws_caller_identity", Name: "current", Mode: "data"},
	},
	Edges: []graph.Edge{
		{From: "aws_route53_record.www", To: "aws_route53_zone.shop"},
		{From: "aws_route53_record.www", To: "aws_s3_bucket_website_configuration.website"},
		{From: "aws_s3_bucket_policy.website", To: "aws_s3_bucket.website"},
		{From: "aws_s3_bucket_policy.website", To: "data.aws_caller_identity.current"},
		{From: "aws_s3_bucket_website_configuration.website", To: "aws_s3_bucket.website"},
	},
}

func TestParse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		file string
	}{
		{name: "terraform 1.7 and later", file: "testdata/modern.dot"},
		{name: "terraform before 1.7", file: "testdata/legacy.dot"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := graph.Parse(readFixture(t, tt.file))
			if err != nil {
				t.Fatalf("Parse() unexpected error: %v", err)
			}
			assertGraph(t, got, wantGraph)
		})
	}
}

func TestRead(t *testing.T) {
	t.Parallel()

	got, err := graph.Read(bytes.NewReader(readFixture(t, "testdata/modern.dot")))
	if err != nil {
		t.Fatalf("Read() unexpected error: %v", err)
	}
	assertGraph(t, got, wantGraph)
}

func TestReadFile(t *testing.T) {
	t.Parallel()

	got, err := graph.ReadFile("testdata/modern.dot")
	if err != nil {
		t.Fatalf("ReadFile() unexpected error: %v", err)
	}
	assertGraph(t, got, wantGraph)
}

func readFixture(t *testing.T, path string) []byte {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	return content
}

// assertGraph compares two graphs as sets: the order terraform lists nodes
// and edges in is not part of the contract, only what they are.
func assertGraph(t *testing.T, got, want *graph.Graph) {
	t.Helper()

	gotNodes, wantNodes := slices.Clone(got.Nodes), slices.Clone(want.Nodes)
	byID := func(a, b graph.Node) int { return cmp.Compare(a.ID, b.ID) }
	slices.SortFunc(gotNodes, byID)
	slices.SortFunc(wantNodes, byID)
	if !reflect.DeepEqual(gotNodes, wantNodes) {
		t.Errorf("nodes differ\n got %+v\nwant %+v", gotNodes, wantNodes)
	}

	gotEdges, wantEdges := slices.Clone(got.Edges), slices.Clone(want.Edges)
	byEnds := func(a, b graph.Edge) int {
		return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To))
	}
	slices.SortFunc(gotEdges, byEnds)
	slices.SortFunc(wantEdges, byEnds)
	if !reflect.DeepEqual(gotEdges, wantEdges) {
		t.Errorf("edges differ\n got %+v\nwant %+v", gotEdges, wantEdges)
	}
}
