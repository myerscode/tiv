// Package fixtures gives tests one way to reach the shared sample projects and
// to build reports from them, so no test carries a path relative to its own
// working directory or re-implements the production path into a report.
//
// It is test support only. Every function takes a testing.TB and fails the
// test on error, which makes the package unusable from production code, and
// nothing in the binary imports it.
package fixtures

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/myerscode/tiv/internal/view"
)

// Sizes names the sample projects under samples/, smallest first.
var Sizes = []string{"Short", "Tall", "Grande", "Venti", "Trenta"}

// SamplePath is the path of one file in a sample project, for code under test
// that reads files itself.
func SamplePath(tb testing.TB, size, name string) string {
	tb.Helper()
	return filepath.Join(root(tb), "samples", size, name)
}

// Sample reads one file from a sample project, such as
// Sample(t, "Venti", "plan.json").
func Sample(tb testing.TB, size, name string) []byte {
	tb.Helper()
	content, err := os.ReadFile(SamplePath(tb, size, name))
	if err != nil {
		tb.Fatalf("reading sample: %v", err)
	}
	return content
}

// PlanReport builds a sample's plan report the way the plan command does.
func PlanReport(tb testing.TB, size string) *view.Report {
	tb.Helper()
	report, err := view.BuildPlan(Sample(tb, size, "plan.json"), "samples/"+size)
	if err != nil {
		tb.Fatalf("building %s plan report: %v", size, err)
	}
	return report
}

// StateReport builds a sample's state report the way the state command does.
func StateReport(tb testing.TB, size string) *view.Report {
	tb.Helper()
	report, err := view.BuildState(Sample(tb, size, "state.json"), "samples/"+size)
	if err != nil {
		tb.Fatalf("building %s state report: %v", size, err)
	}
	return report
}

// root locates the repository from this file's own path, so callers work from
// whichever package directory go test runs them in. It relies on the source
// tree being present, which go test guarantees.
func root(tb testing.TB) string {
	tb.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		tb.Fatal("locating the repository root")
	}
	return filepath.Join(filepath.Dir(file), "..", "..")
}
