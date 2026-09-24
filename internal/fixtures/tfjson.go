package fixtures

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	tfjson "github.com/hashicorp/terraform-json"
)

// AWS is the provider source address the fixtures use, the one the samples use.
const AWS = "registry.terraform.io/hashicorp/aws"

// Plan marshals a plan the way terraform show -json would emit it, so a test
// can describe its case as typed Go and still hand the code under test the
// bytes it would see in production.
func Plan(tb testing.TB, changes ...*tfjson.ResourceChange) []byte {
	tb.Helper()
	return Marshal(tb, tfjson.Plan{
		FormatVersion:    "1.2",
		TerraformVersion: "1.9.8",
		ResourceChanges:  changes,
	})
}

// Change is one planned change. Module address, mode, type and name are all
// derived from the resource address the way terraform derives them, so a
// fixture carries everything terraform would emit. A nil before or after is
// left absent, as it is for a create or a delete.
func Change(address string, actions tfjson.Actions, before, after map[string]any) *tfjson.ResourceChange {
	mode, resourceType, name := parseAddress(address)
	rc := &tfjson.ResourceChange{
		Address:       address,
		ModuleAddress: ModuleOf(address),
		Mode:          mode,
		Type:          resourceType,
		Name:          name,
		Index:         indexOf(address),
		ProviderName:  AWS,
		Change:        &tfjson.Change{Actions: actions},
	}
	if before != nil {
		rc.Change.Before = before
	}
	if after != nil {
		rc.Change.After = after
	}
	return rc
}

// State marshals a state the way terraform show -json would emit it.
func State(tb testing.TB, root *tfjson.StateModule, outputs map[string]*tfjson.StateOutput) []byte {
	tb.Helper()
	return Marshal(tb, tfjson.State{
		FormatVersion:    "1.0",
		TerraformVersion: "1.9.8",
		Values:           &tfjson.StateValues{RootModule: root, Outputs: outputs},
	})
}

// Resource is one resource in state. Mode, type and name are derived from the
// address, so "data.aws_region.current" is a data source without saying so.
func Resource(address string, values map[string]any, dependsOn ...string) *tfjson.StateResource {
	mode, resourceType, name := parseAddress(address)
	return &tfjson.StateResource{
		Address:         address,
		Mode:            mode,
		Type:            resourceType,
		Name:            name,
		Index:           indexOf(address),
		ProviderName:    AWS,
		AttributeValues: values,
		DependsOn:       dependsOn,
	}
}

// ModuleOf is the module address of a resource address one module deep, which
// is as deep as the fixtures go.
func ModuleOf(address string) string {
	parts := strings.SplitN(address, ".", 3)
	if len(parts) == 3 && parts[0] == "module" {
		return parts[0] + "." + parts[1]
	}
	return ""
}

// parseAddress splits a resource address into its mode, type and name, past
// any module prefix and before any instance key.
func parseAddress(address string) (tfjson.ResourceMode, string, string) {
	rest := strings.TrimPrefix(address, ModuleOf(address)+".")
	mode := tfjson.ManagedResourceMode
	if after, ok := strings.CutPrefix(rest, "data."); ok {
		mode, rest = tfjson.DataResourceMode, after
	}
	resourceType, name, _ := strings.Cut(rest, ".")
	name, _, _ = strings.Cut(name, "[")
	return mode, resourceType, name
}

// indexOf returns the instance key in an address, as terraform would report it:
// a quoted for_each key as a string, a count index as a number, nil for neither.
func indexOf(address string) any {
	start := strings.LastIndex(address, "[")
	if start == -1 || !strings.HasSuffix(address, "]") {
		return nil
	}
	key := address[start+1 : len(address)-1]
	if unquoted, err := strconv.Unquote(key); err == nil {
		return unquoted
	}
	if n, err := strconv.Atoi(key); err == nil {
		return float64(n) // JSON numbers decode as float64
	}
	return key
}

// Marshal encodes a value for a test, failing the test rather than returning
// an error the caller would only ever fatal on.
func Marshal(tb testing.TB, v any) []byte {
	tb.Helper()
	content, err := json.Marshal(v)
	if err != nil {
		tb.Fatalf("marshalling fixture: %v", err)
	}
	return content
}
