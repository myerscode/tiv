package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	tfjson "github.com/hashicorp/terraform-json"
	"github.com/myerscode/tiv/internal/fixtures"
	"github.com/myerscode/tiv/internal/server"
	"github.com/myerscode/tiv/internal/view"
)

// getAPI calls an API route on the routed handler directly, so no port is
// bound and no browser is opened.
func getAPI(t *testing.T, report *view.Report, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	// The server answers only to the loopback host it binds; a request has to
	// arrive under that name to reach the report at all.
	req.Host = "127.0.0.1:4747"
	return serve(t, report, req)
}

// serve drives the routed handler with a request directly, so no port is
// bound and no browser is opened.
func serve(t *testing.T, report *view.Report, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	e, err := server.NewEcho(report)
	if err != nil {
		t.Fatalf("NewEcho() unexpected error: %v", err)
	}
	query := req.URL.Query()
	query.Set("token", server.TestToken)
	req.URL.RawQuery = query.Encode()
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestNewEcho_reportAPI(t *testing.T) {
	t.Parallel()

	for _, size := range fixtures.Sizes {
		for _, kind := range []string{"plan", "state"} {
			t.Run(kind+" "+size, func(t *testing.T) {
				t.Parallel()
				want := reportOf(t, kind, size)
				rec := getAPI(t, want, "/api/report")

				if rec.Code != http.StatusOK {
					t.Fatalf("GET /api/report = %d, want 200", rec.Code)
				}
				if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
					t.Errorf("Content-Type = %q, want application/json", got)
				}

				// The payload is the report itself: a client decoding it gets
				// back what the server holds.
				var got view.Report
				if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
					t.Fatalf("payload is not a report: %v", err)
				}
				if got.Kind != want.Kind {
					t.Errorf("Kind = %q, want %q", got.Kind, want.Kind)
				}
				if got.TerraformVersion != want.TerraformVersion {
					t.Errorf("TerraformVersion = %q, want %q", got.TerraformVersion, want.TerraformVersion)
				}
				if got.Graph == nil {
					t.Fatal("payload has no graph")
				}
				if len(got.Graph.Nodes) != len(want.Graph.Nodes) || len(got.Graph.Edges) != len(want.Graph.Edges) {
					t.Errorf("graph has %d nodes and %d edges, want %d and %d",
						len(got.Graph.Nodes), len(got.Graph.Edges), len(want.Graph.Nodes), len(want.Graph.Edges))
				}

				switch kind {
				case "plan":
					assertPlanShape(t, got.Plan, want.Plan)
					if got.State != nil {
						t.Error("plan payload also carries a state view")
					}
				case "state":
					assertStateShape(t, got.State, want.State)
					if got.Plan != nil {
						t.Error("state payload also carries a plan view")
					}
				}
			})
		}
	}
}

func assertPlanShape(t *testing.T, got, want *view.PlanView) {
	t.Helper()
	if got == nil {
		t.Fatal("plan payload has no plan view")
	}
	if got.Add != want.Add || got.Change != want.Change || got.Destroy != want.Destroy ||
		got.Replace != want.Replace || got.Read != want.Read || got.Unchanged != want.Unchanged {
		t.Errorf("plan counts differ from the report served: got %+v", *got)
	}
	if len(got.Modules) != len(want.Modules) {
		t.Fatalf("plan has %d modules, want %d", len(got.Modules), len(want.Modules))
	}
	for i, module := range want.Modules {
		if got.Modules[i].Address != module.Address || len(got.Modules[i].Changes) != len(module.Changes) {
			t.Errorf("module %d = %q with %d changes, want %q with %d",
				i, got.Modules[i].Address, len(got.Modules[i].Changes), module.Address, len(module.Changes))
			continue
		}
		// The attribute diff is a tree; every level of it has to come back.
		for j, change := range module.Changes {
			if !reflect.DeepEqual(got.Modules[i].Changes[j].Rows, change.Rows) {
				t.Errorf("diff of %s did not survive the payload:\n got %+v\nwant %+v", change.Address, got.Modules[i].Changes[j].Rows, change.Rows)
			}
		}
	}
}

func assertStateShape(t *testing.T, got, want *view.StateView) {
	t.Helper()
	if got == nil {
		t.Fatal("state payload has no state view")
	}
	if got.Managed != want.Managed || got.Data != want.Data {
		t.Errorf("state counts = %d/%d, want %d/%d", got.Managed, got.Data, want.Managed, want.Data)
	}
	if len(got.Providers) != len(want.Providers) {
		t.Errorf("state lists %d providers, want %d", len(got.Providers), len(want.Providers))
	}
	if len(got.Outputs) != len(want.Outputs) {
		t.Errorf("state has %d outputs, want %d", len(got.Outputs), len(want.Outputs))
	}
	if len(got.Modules) != len(want.Modules) {
		t.Fatalf("state has %d modules, want %d", len(got.Modules), len(want.Modules))
	}
	for i, module := range want.Modules {
		if got.Modules[i].Address != module.Address || len(got.Modules[i].Resources) != len(module.Resources) {
			t.Errorf("module %d = %q with %d resources, want %q with %d",
				i, got.Modules[i].Address, len(got.Modules[i].Resources), module.Address, len(module.Resources))
			continue
		}
		for j, resource := range module.Resources {
			if !reflect.DeepEqual(got.Modules[i].Resources[j].Attributes, resource.Attributes) {
				t.Errorf("attributes of %s did not survive the payload", resource.Address)
			}
		}
	}
}

func TestNewEcho_reportAPIOmitsConsoleData(t *testing.T) {
	t.Parallel()

	// The plan carries data only the terminal console reads: the resources it
	// leaves alone and each module's wiring. Neither belongs in the payload,
	// where they would more than double its size for nothing.
	rec := getAPI(t, fixtures.PlanReport(t, "Venti"), "/api/report")

	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("payload is not JSON: %v", err)
	}
	plan, ok := payload["plan"].(map[string]any)
	if !ok {
		t.Fatal("payload has no plan object")
	}
	for _, key := range []string{"untouched", "Untouched"} {
		if _, leaked := plan[key]; leaked {
			t.Errorf("payload carries %q, which only the console reads", key)
		}
	}
	modules, _ := plan["modules"].([]any)
	if len(modules) == 0 {
		t.Fatal("payload lists no modules")
	}
	for _, m := range modules {
		module, _ := m.(map[string]any)
		for _, key := range []string{"wiring", "Wiring", "inputs", "outputs"} {
			if _, leaked := module[key]; leaked {
				t.Errorf("module %v carries %q, which only the console reads", module["address"], key)
			}
		}
	}
	// The count still says how much was left out, so a client can show it.
	if unchanged, _ := plan["unchanged"].(float64); unchanged != 22 {
		t.Errorf("unchanged = %v, want 22", plan["unchanged"])
	}
}

func TestNewEcho_reportAPIUnknownRoute(t *testing.T) {
	t.Parallel()

	rec := getAPI(t, fixtures.StateReport(t, "Short"), "/api/nope")
	if rec.Code != http.StatusNotFound {
		t.Errorf("GET /api/nope = %d, want 404", rec.Code)
	}
}

// reportOf builds a sample report of either kind.
func reportOf(t *testing.T, kind, size string) *view.Report {
	t.Helper()
	if kind == "plan" {
		return fixtures.PlanReport(t, size)
	}
	return fixtures.StateReport(t, size)
}

func TestNewEcho_reportAPIEmptyReports(t *testing.T) {
	t.Parallel()

	emptyPlan, err := view.BuildPlan(fixtures.Plan(t), "/work/shop")
	if err != nil {
		t.Fatalf("building empty plan: %v", err)
	}
	emptyState, err := view.BuildState(fixtures.State(t, &tfjson.StateModule{}, nil), "/work/shop")
	if err != nil {
		t.Fatalf("building empty state: %v", err)
	}

	tests := []struct {
		name   string
		report *view.Report
		lists  []string // JSON paths that must be [] rather than null
	}{
		{name: "plan with no changes", report: emptyPlan, lists: []string{"plan.modules", "graph.nodes", "graph.edges"}},
		{name: "state with no resources", report: emptyState, lists: []string{"state.modules", "graph.nodes", "graph.edges"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := getAPI(t, tt.report, "/api/report")
			if rec.Code != http.StatusOK {
				t.Fatalf("GET /api/report = %d, want 200", rec.Code)
			}

			var got view.Report
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("payload is not a report: %v", err)
			}
			if got.Kind != tt.report.Kind {
				t.Errorf("Kind = %q, want %q", got.Kind, tt.report.Kind)
			}

			// A client iterating the lists must get empty lists, not nulls.
			var raw map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
				t.Fatalf("payload is not JSON: %v", err)
			}
			for _, path := range tt.lists {
				value := lookup(raw, path)
				if _, isList := value.([]any); !isList {
					t.Errorf("%s = %v, want an empty list", path, value)
				}
			}
		})
	}
}

// lookup walks a dotted path through decoded JSON.
func lookup(v any, path string) any {
	for key := range strings.SplitSeq(path, ".") {
		object, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = object[key]
	}
	return v
}
