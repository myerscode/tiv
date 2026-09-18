package terraform_test

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	tfjson "github.com/hashicorp/terraform-json"
	"github.com/myerscode/tiv/internal/state"
	"github.com/myerscode/tiv/internal/terraform"
)

const basicModule = "testdata/hcl/basic"

func TestInspectHCL(t *testing.T) {
	t.Parallel()

	module, err := terraform.InspectHCL(basicModule)
	if err != nil {
		t.Fatalf("InspectHCL() unexpected error: %v", err)
	}

	managed, ok := module.ManagedResources["aws_s3_bucket.assets"]
	if !ok {
		t.Fatalf("managed resources = %v, want aws_s3_bucket.assets", slices.Sorted(maps.Keys(module.ManagedResources)))
	}
	if managed.Type != "aws_s3_bucket" || managed.Name != "assets" {
		t.Errorf("managed resource = %s.%s, want aws_s3_bucket.assets", managed.Type, managed.Name)
	}

	if _, ok := module.DataResources["data.aws_caller_identity.current"]; !ok {
		t.Errorf("data resources = %v, want data.aws_caller_identity.current", slices.Sorted(maps.Keys(module.DataResources)))
	}
	if _, ok := module.Variables["bucket_name"]; !ok {
		t.Errorf("variables = %v, want bucket_name", slices.Sorted(maps.Keys(module.Variables)))
	}
	if _, ok := module.Outputs["bucket_arn"]; !ok {
		t.Errorf("outputs = %v, want bucket_arn", slices.Sorted(maps.Keys(module.Outputs)))
	}
	if req, ok := module.RequiredProviders["aws"]; !ok || req.Source != "hashicorp/aws" {
		t.Errorf("required provider aws = %+v, want source hashicorp/aws", req)
	}
}

func TestScanHCL(t *testing.T) {
	t.Parallel()

	out, err := terraform.ScanHCL(basicModule)
	if err != nil {
		t.Fatalf("ScanHCL() unexpected error: %v", err)
	}

	// The contract is "canonical state representation", and the two arbiters of
	// that are tiv's own state gate and HashiCorp's state type.
	if _, err := state.Normalize(out); err != nil {
		t.Fatalf("state.Normalize rejected ScanHCL output: %v", err)
	}
	var scanned tfjson.State
	if err := json.Unmarshal(out, &scanned); err != nil {
		t.Fatalf("ScanHCL output is not a tfjson.State: %v", err)
	}
	if scanned.Values == nil || scanned.Values.RootModule == nil {
		t.Fatal("ScanHCL output has no root module")
	}

	byAddress := map[string]*tfjson.StateResource{}
	for _, r := range scanned.Values.RootModule.Resources {
		byAddress[r.Address] = r
	}

	tests := []struct {
		address      string
		wantMode     tfjson.ResourceMode
		wantProvider string
		wantLine     string
	}{
		{
			address:      "aws_s3_bucket.assets",
			wantMode:     tfjson.ManagedResourceMode,
			wantProvider: "registry.terraform.io/hashicorp/aws",
			wantLine:     "main.tf:17",
		},
		{
			address:      "data.aws_caller_identity.current",
			wantMode:     tfjson.DataResourceMode,
			wantProvider: "registry.terraform.io/hashicorp/aws",
			wantLine:     "main.tf:15",
		},
	}

	for _, tt := range tests {
		t.Run(tt.address, func(t *testing.T) {
			t.Parallel()
			r, ok := byAddress[tt.address]
			if !ok {
				t.Fatalf("resource %q missing; got %v", tt.address, slices.Sorted(maps.Keys(byAddress)))
			}
			if r.Mode != tt.wantMode {
				t.Errorf("Mode = %q, want %q", r.Mode, tt.wantMode)
			}
			if r.ProviderName != tt.wantProvider {
				t.Errorf("ProviderName = %q, want %q", r.ProviderName, tt.wantProvider)
			}

			// Nothing has been applied, so the values say where the resource
			// is declared rather than what it holds.
			if got := r.AttributeValues["source"]; got != "HCL" {
				t.Errorf("values.source = %v, want HCL", got)
			}
			pos, _ := r.AttributeValues["pos"].(string)
			if !strings.HasSuffix(pos, tt.wantLine) {
				t.Errorf("values.pos = %q, want suffix %q", pos, tt.wantLine)
			}
		})
	}

	if len(byAddress) != len(tests) {
		t.Errorf("ScanHCL returned %d resources, want %d: %v", len(byAddress), len(tests), slices.Sorted(maps.Keys(byAddress)))
	}
}
