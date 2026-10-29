package view

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// ArtifactFormat is the saved-report format version. It changes only when the
// serialized shape changes in a way an older tiv could not read.
const ArtifactFormat = "1"

// artifact is the saved-report envelope: the report plus a format marker that
// identifies the file as a tiv report and guards against reading one produced
// by an incompatible version. The report fields sit alongside the marker so
// the file is self-describing and reopens as the report it holds.
type artifact struct {
	Format string `json:"tiv_format"`
	*Report
	// Console carries the plan data the browser payload leaves out but the
	// terminal console reads, so a reopened report shows everything the
	// original did.
	Console *consoleData `json:"console,omitempty"`
}

// consoleData is the plan data kept out of the browser payload: the resources
// the plan leaves alone, and each module's inputs and outputs keyed by module
// address.
type consoleData struct {
	Untouched []ModuleChanges         `json:"untouched,omitempty"`
	Wiring    map[string]ModuleWiring `json:"wiring,omitempty"`
}

// WriteArtifact writes report to w as a saved tiv report that reopens later
// without the original plan or state. It holds the attribute values the report
// shows, with sensitive values already masked, and the plan data only the
// terminal console reads.
func WriteArtifact(w io.Writer, report *Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	env := artifact{Format: ArtifactFormat, Report: report, Console: consoleOf(report)}
	if err := enc.Encode(env); err != nil {
		return fmt.Errorf("writing report artifact: %w", err)
	}
	return nil
}

// formatKey is the envelope key that marks a saved tiv report.
var formatKey = []byte(`"tiv_format"`)

// IsArtifact reports whether data looks like a saved tiv report rather than a
// raw plan or state export, so input resolution can reopen one directly. A
// plan or state export almost never contains the key at all, so a byte scan
// settles the common case without parsing the document.
func IsArtifact(data []byte) bool {
	if !bytes.Contains(data, formatKey) {
		return false
	}
	var probe struct {
		Format string `json:"tiv_format"`
	}
	return json.Unmarshal(data, &probe) == nil && probe.Format != ""
}

// ReadArtifact decodes a saved tiv report. It rejects a file whose format
// version this build does not recognise, naming the version, rather than
// reading a shape it may not understand.
func ReadArtifact(data []byte) (*Report, error) {
	var env artifact
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, fmt.Errorf("reading report artifact: %w", err)
	}
	if env.Format == "" {
		return nil, fmt.Errorf("not a tiv report: no tiv_format field")
	}
	if env.Format != ArtifactFormat {
		return nil, fmt.Errorf("report artifact format %q is not supported by this tiv (expected %q); regenerate it", env.Format, ArtifactFormat)
	}
	if env.Report == nil || env.Kind == "" {
		return nil, fmt.Errorf("report artifact has no report body")
	}
	if env.Kind != "plan" && env.Kind != "state" {
		return nil, fmt.Errorf("report artifact has unknown kind %q", env.Kind)
	}
	restoreConsole(env.Report, env.Console)
	return env.Report, nil
}

// consoleOf collects the console-only plan data from report, or nil when there
// is none to keep.
func consoleOf(report *Report) *consoleData {
	if report.Plan == nil {
		return nil
	}
	wiring := map[string]ModuleWiring{}
	for _, group := range [][]ModuleChanges{report.Plan.Modules, report.Plan.Untouched} {
		for _, module := range group {
			if len(module.Wiring.Inputs) > 0 || len(module.Wiring.Outputs) > 0 {
				wiring[module.Address] = module.Wiring
			}
		}
	}
	if len(report.Plan.Untouched) == 0 && len(wiring) == 0 {
		return nil
	}
	return &consoleData{Untouched: report.Plan.Untouched, Wiring: wiring}
}

// restoreConsole puts the console-only plan data back onto a decoded report.
func restoreConsole(report *Report, console *consoleData) {
	if report.Plan == nil || console == nil {
		return
	}
	report.Plan.Untouched = console.Untouched
	for _, group := range [][]ModuleChanges{report.Plan.Modules, report.Plan.Untouched} {
		for i := range group {
			if wiring, ok := console.Wiring[group[i].Address]; ok {
				group[i].Wiring = wiring
			}
		}
	}
}
