package plan_test

import (
	"bytes"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/myerscode/tiv/internal/fixtures"
	"github.com/myerscode/tiv/internal/plan"
)

// minimalPlan is the smallest input terraform show -json could produce for a
// plan that changes nothing.
const minimalPlan = `{"format_version":"1.2","terraform_version":"1.9.8","resource_changes":[]}`

func TestNormalize(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name  string
		input []byte
	}
	tests := []testCase{
		{name: "minimal plan", input: []byte(minimalPlan)},
		{name: "surrounding whitespace is trimmed", input: []byte("\n\t " + minimalPlan + " \n\n")},
	}
	for _, size := range fixtures.Sizes {
		tests = append(tests, testCase{name: size + " sample", input: fixtures.Sample(t, size, "plan.json")})
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := plan.Normalize(tt.input)
			if err != nil {
				t.Fatalf("Normalize() unexpected error: %v", err)
			}
			// The canonical format is what terraform emitted: nothing is
			// rewritten, only the whitespace around it goes.
			if want := bytes.TrimSpace(tt.input); !bytes.Equal(got, want) {
				t.Errorf("Normalize() changed the content:\n got %d bytes\nwant %d bytes", len(got), len(want))
			}
		})
	}
}

func TestRead(t *testing.T) {
	t.Parallel()

	want := fixtures.Sample(t, "Short", "plan.json")
	got, err := plan.Read(bytes.NewReader(want))
	if err != nil {
		t.Fatalf("Read() unexpected error: %v", err)
	}
	if !bytes.Equal(got, bytes.TrimSpace(want)) {
		t.Error("Read() returned different content from what the reader held")
	}
}

func TestReadFile(t *testing.T) {
	t.Parallel()

	want := fixtures.Sample(t, "Short", "plan.json")
	got, err := plan.ReadFile(fixtures.SamplePath(t, "Short", "plan.json"))
	if err != nil {
		t.Fatalf("ReadFile() unexpected error: %v", err)
	}
	if !bytes.Equal(got, bytes.TrimSpace(want)) {
		t.Error("ReadFile() returned different content from the file")
	}
}

func TestNormalize_errors(t *testing.T) {
	t.Parallel()

	// Every rejection tells the user what went wrong and, where a terraform
	// command would fix it, names that command.
	tests := []struct {
		name      string
		input     string
		wantHints []string
	}{
		{
			name:      "empty",
			input:     "",
			wantHints: []string{"empty"},
		},
		{
			name:      "whitespace only",
			input:     " \n\t\n",
			wantHints: []string{"empty"},
		},
		{
			name:      "not JSON",
			input:     "terraform plan output, not json",
			wantHints: []string{"not Terraform plan JSON", "terraform show -json plan.out"},
		},
		{
			name:      "JSON without a format version",
			input:     `{"resource_changes": []}`,
			wantHints: []string{"not Terraform plan JSON", "terraform show -json plan.out"},
		},
		{
			name:      "state JSON handed to plan",
			input:     `{"format_version":"1.0","values":{"root_module":{}}}`,
			wantHints: []string{"looks like Terraform state JSON", "tiv plan", "tiv state"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := plan.Normalize([]byte(tt.input))
			if err == nil {
				t.Fatalf("Normalize() = %s, want an error", got)
			}
			for _, hint := range tt.wantHints {
				if !strings.Contains(err.Error(), hint) {
					t.Errorf("error %q does not say %q", err, hint)
				}
			}
		})
	}
}

func TestRead_error(t *testing.T) {
	t.Parallel()

	got, err := plan.Read(iotest.ErrReader(errBroken))
	if err == nil {
		t.Fatalf("Read() = %s, want an error", got)
	}
	if !errors.Is(err, errBroken) {
		t.Errorf("error %q does not wrap the reader's failure", err)
	}
	if !strings.Contains(err.Error(), "reading plan input") {
		t.Errorf("error %q does not say what it was doing", err)
	}
}

func TestReadFile_missing(t *testing.T) {
	t.Parallel()

	got, err := plan.ReadFile(filepath.Join(t.TempDir(), "plan.json"))
	if err == nil {
		t.Fatalf("ReadFile() = %s, want an error", got)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("error %q does not wrap the missing-file cause", err)
	}
	if !strings.Contains(err.Error(), "reading plan file") {
		t.Errorf("error %q does not say what it was doing", err)
	}
}

var errBroken = errors.New("broken pipe")
