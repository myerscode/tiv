package view_test

import (
	"reflect"
	"testing"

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
