package graph_test

import (
	"bytes"
	"cmp"
	"os"
	"reflect"
	"slices"
	"strings"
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

func TestParse_errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		input     string
		wantHints []string
	}{
		{name: "empty", input: "", wantHints: []string{"empty"}},
		{name: "whitespace only", input: "\n\n  \n", wantHints: []string{"empty"}},
		{name: "not DOT", input: "terraform graph output, not dot", wantHints: []string{"not DOT graph output", "terraform graph"}},
		{name: "JSON instead of DOT", input: `{"format_version":"1.0"}`, wantHints: []string{"not DOT graph output", "terraform graph"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := graph.Parse([]byte(tt.input))
			if err == nil {
				t.Fatalf("Parse() = %+v, want an error", got)
			}
			for _, hint := range tt.wantHints {
				if !strings.Contains(err.Error(), hint) {
					t.Errorf("error %q does not say %q", err, hint)
				}
			}
		})
	}
}

func TestParse_headerOnly(t *testing.T) {
	t.Parallel()

	// A digraph with nothing in it is a valid, empty graph, not an error.
	got, err := graph.Parse([]byte("digraph G {\n  rankdir = \"RL\";\n}\n"))
	if err != nil {
		t.Fatalf("Parse() unexpected error: %v", err)
	}
	if len(got.Nodes) != 0 || len(got.Edges) != 0 {
		t.Errorf("Parse() = %d nodes, %d edges; want an empty graph", len(got.Nodes), len(got.Edges))
	}
	if got.Nodes == nil || got.Edges == nil {
		t.Error("an empty graph should have empty lists, not missing ones")
	}
}

func TestParse_helperNodesDropped(t *testing.T) {
	t.Parallel()

	// The fixture surrounds three resources with every kind of helper node
	// terraform graph emits: variables, locals, outputs, providers, module
	// boundaries, the count boundary and root. Only the resources survive,
	// only edges between resources survive, and decorations are stripped.
	got, err := graph.Parse(readFixture(t, "testdata/helpers.dot"))
	if err != nil {
		t.Fatalf("Parse() unexpected error: %v", err)
	}

	assertGraph(t, got, &graph.Graph{
		Nodes: []graph.Node{
			{ID: "aws_s3_bucket.website", Type: "aws_s3_bucket", Name: "website", Mode: "managed"},
			{ID: "aws_s3_bucket_policy.website", Type: "aws_s3_bucket_policy", Name: "website", Mode: "managed"},
			{ID: "data.aws_caller_identity.current", Type: "aws_caller_identity", Name: "current", Mode: "data"},
		},
		Edges: []graph.Edge{
			{From: "aws_s3_bucket_policy.website", To: "aws_s3_bucket.website"},
			{From: "aws_s3_bucket_policy.website", To: "data.aws_caller_identity.current"},
		},
	})

	for _, node := range got.Nodes {
		for _, helper := range []string{"var.", "local.", "output.", "provider", "meta.", "module.cdn", "root", "[root]", "(expand)", "(close)"} {
			if strings.Contains(node.ID, helper) {
				t.Errorf("node %q should have been dropped or cleaned", node.ID)
			}
		}
	}
}

func TestParse_dedupe(t *testing.T) {
	t.Parallel()

	// The same node under two decorations, and the same edge twice, are one
	// node and one edge.
	got, err := graph.Parse([]byte(`digraph {
		"[root] aws_s3_bucket.website (expand)"
		"[root] aws_s3_bucket.website"
		"aws_s3_bucket.website (close)"
		"[root] aws_s3_bucket_policy.website (expand)" -> "[root] aws_s3_bucket.website (expand)"
		"aws_s3_bucket_policy.website" -> "aws_s3_bucket.website"
	}`))
	if err != nil {
		t.Fatalf("Parse() unexpected error: %v", err)
	}
	if len(got.Nodes) != 2 {
		t.Errorf("got %d nodes, want 2: %+v", len(got.Nodes), got.Nodes)
	}
	if len(got.Edges) != 1 {
		t.Errorf("got %d edges, want 1: %+v", len(got.Edges), got.Edges)
	}
}
