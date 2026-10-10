package view

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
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
}

// WriteArtifact writes report to w as a saved tiv report: the same
// display-safe JSON the browser receives, wrapped with a format version so it
// can be reopened later without the original plan or state. It carries no
// attribute values the served report would not show.
func WriteArtifact(w io.Writer, report *Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(artifact{Format: ArtifactFormat, Report: report}); err != nil {
		return fmt.Errorf("writing report artifact: %w", err)
	}
	return nil
}

// IsArtifact reports whether data looks like a saved tiv report rather than a
// raw plan or state export, so input resolution can reopen one directly.
func IsArtifact(data []byte) bool {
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
	return env.Report, nil
}

// ReadArtifactFile reads and decodes a saved tiv report from path.
func ReadArtifactFile(path string) (*Report, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	return ReadArtifact(data)
}
