package plan_test

import (
	"bytes"
	"testing"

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
