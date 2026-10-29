package view_test

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/myerscode/tiv/internal/fixtures"
	"github.com/myerscode/tiv/internal/view"
)

func TestArtifact_roundTrip(t *testing.T) {
	t.Parallel()

	for _, size := range fixtures.Sizes {
		for _, kind := range []string{"plan", "state"} {
			t.Run(kind+" "+size, func(t *testing.T) {
				t.Parallel()
				want := buildReport(t, kind, size)

				var buf bytes.Buffer
				if err := view.WriteArtifact(&buf, want); err != nil {
					t.Fatalf("WriteArtifact() error: %v", err)
				}
				if !view.IsArtifact(buf.Bytes()) {
					t.Fatal("written artifact is not recognised as one")
				}

				got, err := view.ReadArtifact(buf.Bytes())
				if err != nil {
					t.Fatalf("ReadArtifact() error: %v", err)
				}
				if got.Kind != want.Kind {
					t.Errorf("Kind = %q, want %q", got.Kind, want.Kind)
				}
				if got.ProjectPath != want.ProjectPath {
					t.Errorf("ProjectPath = %q, want %q", got.ProjectPath, want.ProjectPath)
				}
				if got.Graph == nil || len(got.Graph.Nodes) != len(want.Graph.Nodes) || len(got.Graph.Edges) != len(want.Graph.Edges) {
					t.Errorf("graph did not survive the round trip")
				}
				switch kind {
				case "plan":
					if got.Plan == nil || got.State != nil {
						t.Errorf("reopened report is not a plan")
					}
				case "state":
					if got.State == nil || got.Plan != nil {
						t.Errorf("reopened report is not a state")
					}
				}
			})
		}
	}
}

func TestArtifact_reopensEverythingTheConsoleReads(t *testing.T) {
	t.Parallel()

	// The console reads data the browser payload omits: the resources a plan
	// leaves alone and each module's wiring. A reopened report has to be the
	// whole report, so it is compared field for field, not only the parts the
	// browser shows.
	for _, size := range fixtures.Sizes {
		for _, kind := range []string{"plan", "state"} {
			t.Run(kind+" "+size, func(t *testing.T) {
				t.Parallel()
				want := buildReport(t, kind, size)

				var buf bytes.Buffer
				if err := view.WriteArtifact(&buf, want); err != nil {
					t.Fatalf("WriteArtifact() error: %v", err)
				}
				got, err := view.ReadArtifact(buf.Bytes())
				if err != nil {
					t.Fatalf("ReadArtifact() error: %v", err)
				}
				// Times decode with a different location value; compare the
				// instant, then the rest of the report exactly.
				if !got.GeneratedAt.Equal(want.GeneratedAt) {
					t.Errorf("GeneratedAt = %v, want %v", got.GeneratedAt, want.GeneratedAt)
				}
				got.GeneratedAt = want.GeneratedAt
				// Drift is omitempty, so an empty list comes back nil. Every
				// reader ranges over it, so the two are the same report.
				if got.Plan != nil && got.Plan.Drift == nil && len(want.Plan.Drift) == 0 {
					got.Plan.Drift = want.Plan.Drift
				}
				if !reflect.DeepEqual(got, want) {
					t.Error("reopened report differs from the original")
				}
			})
		}
	}
}

func TestArtifact_writeIsDeterministic(t *testing.T) {
	t.Parallel()

	report := fixtures.PlanReport(t, "Grande")
	var a, b bytes.Buffer
	if err := view.WriteArtifact(&a, report); err != nil {
		t.Fatalf("WriteArtifact() error: %v", err)
	}
	if err := view.WriteArtifact(&b, report); err != nil {
		t.Fatalf("WriteArtifact() error: %v", err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Error("writing the same report twice produced different bytes")
	}
}

func TestIsArtifact(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		data string
		want bool
	}{
		{name: "saved report", data: `{"tiv_format":"1","kind":"state"}`, want: true},
		{name: "plan json", data: `{"format_version":"1.2","resource_changes":[]}`, want: false},
		{name: "state json", data: `{"format_version":"1.0","values":{}}`, want: false},
		{name: "raw tfstate", data: `{"version":4,"lineage":"abc"}`, want: false},
		{name: "not json", data: `nonsense`, want: false},
		{name: "empty object", data: `{}`, want: false},
		{name: "key only inside a value", data: `{"format_version":"1.0","values":{"note":"\"tiv_format\""}}`, want: false},
		{name: "key nested, not top level", data: `{"values":{"tiv_format":"1"}}`, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := view.IsArtifact([]byte(tt.data)); got != tt.want {
				t.Errorf("IsArtifact(%s) = %v, want %v", tt.data, got, tt.want)
			}
		})
	}
}

func TestReadArtifact_rejectsBadInput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		data string
		want string
	}{
		{name: "not an artifact", data: `{"format_version":"1.0"}`, want: "no tiv_format"},
		{name: "future format", data: `{"tiv_format":"999","kind":"plan"}`, want: "not supported"},
		{name: "no body", data: `{"tiv_format":"1"}`, want: "no report body"},
		{name: "unknown kind", data: `{"tiv_format":"1","kind":"summary"}`, want: "unknown kind"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := view.ReadArtifact([]byte(tt.data))
			if err == nil {
				t.Fatalf("ReadArtifact(%s) = nil error, want one", tt.data)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not mention %q", err, tt.want)
			}
		})
	}
}

func buildReport(t *testing.T, kind, size string) *view.Report {
	t.Helper()
	if kind == "plan" {
		return fixtures.PlanReport(t, size)
	}
	return fixtures.StateReport(t, size)
}
