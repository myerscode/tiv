package state_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	tfjson "github.com/hashicorp/terraform-json"
	"github.com/myerscode/tiv/internal/fixtures"
	"github.com/myerscode/tiv/internal/state"
)

// minimalCanonical is the smallest state terraform show -json produces: a
// project with nothing in it yet.
const minimalCanonical = `{"format_version":"1.0","terraform_version":"1.9.8","values":{"root_module":{}}}`

// minimalRaw is a raw terraform.tfstate with one resource in it, written in
// the version 4 format that Terraform 0.12 and later use.
const minimalRaw = `{
  "version": 4,
  "terraform_version": "1.9.8",
  "serial": 3,
  "lineage": "0f6a2c8e-4b1d-4e7a-9c3f-2d5b8a1e6c4f",
  "outputs": {
    "zone_id": {"value": "Z0123456789ABCDEFGHIJ", "type": "string"}
  },
  "resources": [
    {
      "mode": "managed",
      "type": "aws_route53_zone",
      "name": "shop",
      "provider": "provider[\"registry.terraform.io/hashicorp/aws\"]",
      "instances": [
        {"schema_version": 0, "attributes": {"id": "Z0123456789ABCDEFGHIJ", "name": "brewandbean.coffee"}}
      ]
    }
  ]
}`

func TestNormalize_canonical(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name  string
		input []byte
	}
	tests := []testCase{
		{name: "minimal state", input: []byte(minimalCanonical)},
		{name: "surrounding whitespace is trimmed", input: []byte("\n  " + minimalCanonical + "\n")},
	}
	for _, size := range fixtures.Sizes {
		tests = append(tests, testCase{name: size + " sample", input: fixtures.Sample(t, size, "state.json")})
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := state.Normalize(tt.input)
			if err != nil {
				t.Fatalf("Normalize() unexpected error: %v", err)
			}
			// Input already in the canonical format is passed through, not
			// re-encoded: only the whitespace around it goes.
			if want := bytes.TrimSpace(tt.input); !bytes.Equal(got, want) {
				t.Errorf("Normalize() changed canonical content:\n got %d bytes\nwant %d bytes", len(got), len(want))
			}
		})
	}
}

func TestNormalize_raw(t *testing.T) {
	t.Parallel()

	got, err := state.Normalize([]byte(minimalRaw))
	if err != nil {
		t.Fatalf("Normalize() unexpected error: %v", err)
	}

	// The result must be what terraform show -json would have produced, and
	// HashiCorp's own type is the arbiter of that shape.
	var canonical tfjson.State
	if err := json.Unmarshal(got, &canonical); err != nil {
		t.Fatalf("transformed state is not canonical: %v", err)
	}
	if canonical.TerraformVersion != "1.9.8" {
		t.Errorf("TerraformVersion = %q, want 1.9.8", canonical.TerraformVersion)
	}
	if canonical.Values == nil || canonical.Values.RootModule == nil {
		t.Fatal("transformed state has no root module")
	}

	resources := canonical.Values.RootModule.Resources
	if len(resources) != 1 {
		t.Fatalf("got %d resources, want 1", len(resources))
	}
	r := resources[0]
	if r.Address != "aws_route53_zone.shop" {
		t.Errorf("Address = %q, want aws_route53_zone.shop", r.Address)
	}
	if r.Mode != tfjson.ManagedResourceMode {
		t.Errorf("Mode = %q, want managed", r.Mode)
	}
	if r.ProviderName != "registry.terraform.io/hashicorp/aws" {
		t.Errorf("ProviderName = %q, want the registry address, not the raw provider[...] form", r.ProviderName)
	}
	if got := r.AttributeValues["name"]; got != "brewandbean.coffee" {
		t.Errorf("values.name = %v, want brewandbean.coffee", got)
	}

	output, ok := canonical.Values.Outputs["zone_id"]
	if !ok {
		t.Fatal("output zone_id missing from transformed state")
	}
	if output.Value != "Z0123456789ABCDEFGHIJ" || output.Sensitive {
		t.Errorf("output zone_id = %+v, want the raw value, not sensitive", output)
	}
}

// TestNormalize_rawMatchesCanonical checks the transform against the real
// thing: each sample ships both its raw terraform.tfstate and the state.json
// that terraform show -json produced from it, so the two must describe the
// same resources.
func TestNormalize_rawMatchesCanonical(t *testing.T) {
	t.Parallel()

	for _, size := range fixtures.Sizes {
		t.Run(size, func(t *testing.T) {
			t.Parallel()
			transformed, err := state.Normalize(fixtures.Sample(t, size, "terraform.tfstate"))
			if err != nil {
				t.Fatalf("Normalize(raw) unexpected error: %v", err)
			}

			got := describe(t, transformed)
			want := describe(t, fixtures.Sample(t, size, "state.json"))
			if !reflect.DeepEqual(got, want) {
				t.Errorf("raw transform disagrees with terraform show -json\n got %d resources\nwant %d resources", len(got), len(want))
				for addr, w := range want {
					if g, ok := got[addr]; !ok {
						t.Errorf("  missing %s", addr)
					} else if !reflect.DeepEqual(g, w) {
						t.Errorf("  %s: got %+v, want %+v", addr, g, w)
					}
				}
			}
		})
	}
}

// resourceFacts is what the two representations must agree on for a resource.
type resourceFacts struct {
	Mode      tfjson.ResourceMode
	Provider  string
	DependsOn []string
	Sensitive bool
}

// describe flattens a canonical state into facts keyed by address, walking
// child modules because terraform show -json nests them while the raw
// transform flattens them under root with full addresses.
func describe(t *testing.T, canonical []byte) map[string]resourceFacts {
	t.Helper()

	var st tfjson.State
	if err := json.Unmarshal(canonical, &st); err != nil {
		t.Fatalf("not canonical state: %v", err)
	}
	facts := map[string]resourceFacts{}
	var walk func(*tfjson.StateModule)
	walk = func(m *tfjson.StateModule) {
		if m == nil {
			return
		}
		for _, r := range m.Resources {
			deps := slices.Clone(r.DependsOn)
			slices.Sort(deps)
			facts[r.Address] = resourceFacts{
				Mode:      r.Mode,
				Provider:  r.ProviderName,
				DependsOn: deps,
				Sensitive: marksSensitive(t, r.SensitiveValues),
			}
		}
		for _, child := range m.ChildModules {
			walk(child)
		}
	}
	walk(st.Values.RootModule)
	return facts
}

// marksSensitive reports whether a sensitive_values tree flags anything.
// terraform show -json emits an empty object for every resource, so presence
// of the key says nothing; only a true somewhere in the tree does.
func marksSensitive(t *testing.T, raw json.RawMessage) bool {
	t.Helper()
	if len(raw) == 0 {
		return false
	}
	var tree any
	if err := json.Unmarshal(raw, &tree); err != nil {
		t.Fatalf("sensitive_values is not JSON: %v", err)
	}
	return containsTrue(tree)
}

func containsTrue(v any) bool {
	switch typed := v.(type) {
	case bool:
		return typed
	case map[string]any:
		for _, child := range typed {
			if containsTrue(child) {
				return true
			}
		}
		return false
	case []any:
		return slices.ContainsFunc(typed, containsTrue)
	default:
		return false
	}
}

func TestProbe(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input []byte
		want  state.Meta
	}{
		{
			name:  "raw state reports its provenance",
			input: []byte(minimalRaw),
			want:  state.Meta{Raw: true, Serial: 3, Lineage: "0f6a2c8e-4b1d-4e7a-9c3f-2d5b8a1e6c4f", TerraformVersion: "1.9.8"},
		},
		{
			name:  "canonical state has no serial or lineage",
			input: []byte(minimalCanonical),
			want:  state.Meta{Raw: false, TerraformVersion: "1.9.8"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := state.Probe(tt.input); got != tt.want {
				t.Errorf("Probe() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestRead(t *testing.T) {
	t.Parallel()

	want := fixtures.Sample(t, "Short", "state.json")
	got, err := state.Read(bytes.NewReader(want))
	if err != nil {
		t.Fatalf("Read() unexpected error: %v", err)
	}
	if !bytes.Equal(got, bytes.TrimSpace(want)) {
		t.Error("Read() returned different content from what the reader held")
	}
}

func TestReadFile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		file string
	}{
		{name: "canonical state.json", file: "state.json"},
		{name: "raw terraform.tfstate", file: "terraform.tfstate"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := state.ReadFile(fixtures.SamplePath(t, "Short", tt.file))
			if err != nil {
				t.Fatalf("ReadFile() unexpected error: %v", err)
			}
			// Whatever the file held, what comes back is canonical.
			var canonical tfjson.State
			if err := json.Unmarshal(got, &canonical); err != nil {
				t.Fatalf("ReadFile() result is not canonical state: %v", err)
			}
			if canonical.Values == nil || len(canonical.Values.RootModule.Resources) == 0 {
				t.Error("ReadFile() result has no resources")
			}
		})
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
			name:      "not JSON",
			input:     "terraform show output, not json",
			wantHints: []string{"not Terraform state JSON", "terraform show -json"},
		},
		{
			name:      "JSON that is neither format",
			input:     `{"hello": "world"}`,
			wantHints: []string{"not Terraform state JSON", "terraform show -json"},
		},
		{
			name:      "plan JSON handed to state",
			input:     `{"format_version":"1.2","resource_changes":[]}`,
			wantHints: []string{"looks like Terraform plan JSON", "tiv plan"},
		},
		{
			name:      "canonical state with no values",
			input:     `{"format_version":"1.0","terraform_version":"1.9.8"}`,
			wantHints: []string{"no values", "empty"},
		},
		{
			name:      "raw state from before Terraform 0.12",
			input:     `{"version": 3, "lineage": "abc", "resources": []}`,
			wantHints: []string{"older than 0.12"},
		},
		{
			name:      "raw state from a newer Terraform than tiv knows",
			input:     `{"version": 5, "lineage": "abc", "resources": []}`,
			wantHints: []string{"version 5", "update tiv"},
		},
		{
			name:      "raw state with a version that is not a number",
			input:     `{"version": "four", "lineage": "abc", "resources": []}`,
			wantHints: []string{"not Terraform state JSON"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := state.Normalize([]byte(tt.input))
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

func TestNormalize_rawWithoutVersion(t *testing.T) {
	t.Parallel()

	// A lineage alone identifies raw state; with no version to check, the
	// transform goes ahead rather than refusing.
	got, err := state.Normalize([]byte(`{"lineage": "abc", "terraform_version": "1.9.8", "resources": []}`))
	if err != nil {
		t.Fatalf("Normalize() unexpected error: %v", err)
	}
	var canonical tfjson.State
	if err := json.Unmarshal(got, &canonical); err != nil {
		t.Fatalf("result is not canonical state: %v", err)
	}
	if canonical.Values == nil || canonical.Values.RootModule == nil {
		t.Fatal("result has no root module")
	}
	if canonical.Values.RootModule.Resources == nil {
		t.Error("an empty raw state should yield an empty resource list, not a missing one")
	}
}

func TestProbe_neverFails(t *testing.T) {
	t.Parallel()

	for _, input := range []string{"", "not json", "[]", "42", `{"version": "four"}`} {
		t.Run(input, func(t *testing.T) {
			t.Parallel()
			if got := state.Probe([]byte(input)); got != (state.Meta{}) {
				t.Errorf("Probe(%q) = %+v, want a zero Meta", input, got)
			}
		})
	}
}

func TestRead_error(t *testing.T) {
	t.Parallel()

	got, err := state.Read(iotest.ErrReader(errBroken))
	if err == nil {
		t.Fatalf("Read() = %s, want an error", got)
	}
	if !errors.Is(err, errBroken) {
		t.Errorf("error %q does not wrap the reader's failure", err)
	}
	if !strings.Contains(err.Error(), "reading state input") {
		t.Errorf("error %q does not say what it was doing", err)
	}
}

func TestReadFile_missing(t *testing.T) {
	t.Parallel()

	got, err := state.ReadFile(filepath.Join(t.TempDir(), "terraform.tfstate"))
	if err == nil {
		t.Fatalf("ReadFile() = %s, want an error", got)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("error %q does not wrap the missing-file cause", err)
	}
	if !strings.Contains(err.Error(), "reading state file") {
		t.Errorf("error %q does not say what it was doing", err)
	}
}

var errBroken = errors.New("broken pipe")

// TestNormalize_rawAddresses checks that every kind of instance address the raw
// format can hold comes out spelled the way Terraform spells it, since those
// addresses have to match depends_on entries and plan addresses exactly.
func TestNormalize_rawAddresses(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile("testdata/raw-indexed.tfstate")
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	got, err := state.Normalize(raw)
	if err != nil {
		t.Fatalf("Normalize() unexpected error: %v", err)
	}

	var canonical tfjson.State
	if err := json.Unmarshal(got, &canonical); err != nil {
		t.Fatalf("result is not canonical state: %v", err)
	}
	byAddress := map[string]*tfjson.StateResource{}
	for _, r := range canonical.Values.RootModule.Resources {
		byAddress[r.Address] = r
	}

	tests := []struct {
		name      string
		address   string
		wantIndex any
		wantMode  tfjson.ResourceMode
	}{
		{name: "plain resource", address: "aws_route53_zone.shop", wantMode: tfjson.ManagedResourceMode},
		{name: "for_each string key is quoted", address: `aws_route53_record.www["a"]`, wantIndex: "a", wantMode: tfjson.ManagedResourceMode},
		{name: "second for_each key", address: `aws_route53_record.www["aaaa"]`, wantIndex: "aaaa", wantMode: tfjson.ManagedResourceMode},
		{name: "count index is bare", address: "aws_subnet.private[0]", wantIndex: float64(0), wantMode: tfjson.ManagedResourceMode},
		{name: "second count index", address: "aws_subnet.private[1]", wantIndex: float64(1), wantMode: tfjson.ManagedResourceMode},
		{name: "for_each key inside a module", address: `module.storefront.aws_s3_object.asset["index.html"]`, wantIndex: "index.html", wantMode: tfjson.ManagedResourceMode},
		{name: "data source", address: "data.aws_availability_zones.available", wantMode: tfjson.DataResourceMode},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r, ok := byAddress[tt.address]
			if !ok {
				t.Fatalf("no resource at %q; got %v", tt.address, slices.Sorted(maps.Keys(byAddress)))
			}
			if r.Mode != tt.wantMode {
				t.Errorf("Mode = %q, want %q", r.Mode, tt.wantMode)
			}
			if !reflect.DeepEqual(r.Index, tt.wantIndex) {
				t.Errorf("Index = %#v, want %#v", r.Index, tt.wantIndex)
			}
		})
	}

	if len(byAddress) != len(tests) {
		t.Errorf("got %d resources, want %d: %v", len(byAddress), len(tests), slices.Sorted(maps.Keys(byAddress)))
	}

	// The dependency on the indexed record must resolve: that is the whole
	// reason the spelling has to match.
	asset := byAddress[`module.storefront.aws_s3_object.asset["index.html"]`]
	if asset != nil && !slices.Contains(asset.DependsOn, "aws_route53_record.www") {
		t.Errorf("asset DependsOn = %v, want it to name aws_route53_record.www", asset.DependsOn)
	}
}
