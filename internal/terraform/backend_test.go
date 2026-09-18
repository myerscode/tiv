package terraform_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/myerscode/tiv/internal/terraform"
)

func TestDiscoverBackend(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		recorded     string
		wantType     string
		wantLocation string
		wantConfig   map[string]any
	}{
		{
			name: "local backend with an explicit path",
			recorded: `{
				"version": 3,
				"backend": {
					"type": "local",
					"config": {"path": "state/terraform.tfstate", "workspace_dir": null}
				}
			}`,
			wantType:     "local",
			wantLocation: "state/terraform.tfstate",
			wantConfig:   map[string]any{"path": "state/terraform.tfstate"},
		},
		{
			name: "s3 backend points at the bucket and key",
			recorded: `{
				"version": 3,
				"backend": {
					"type": "s3",
					"config": {"bucket": "brew-and-bean-state", "key": "shop/terraform.tfstate", "region": "us-east-1"}
				}
			}`,
			wantType:     "s3",
			wantLocation: "s3://brew-and-bean-state/shop/terraform.tfstate",
			wantConfig: map[string]any{
				"bucket": "brew-and-bean-state",
				"key":    "shop/terraform.tfstate",
				"region": "us-east-1",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := initialisedDir(t, tt.recorded)

			got, err := terraform.DiscoverBackend(dir)
			if err != nil {
				t.Fatalf("DiscoverBackend() unexpected error: %v", err)
			}
			if got.Type != tt.wantType {
				t.Errorf("Type = %q, want %q", got.Type, tt.wantType)
			}
			if got.Location != tt.wantLocation {
				t.Errorf("Location = %q, want %q", got.Location, tt.wantLocation)
			}
			if !reflect.DeepEqual(got.Config, tt.wantConfig) {
				t.Errorf("Config = %#v, want %#v", got.Config, tt.wantConfig)
			}
		})
	}
}

// initialisedDir returns a working directory that looks like terraform init
// has run in it, with the given backend record.
func initialisedDir(t *testing.T, recorded string) string {
	t.Helper()

	dir := t.TempDir()
	dotDir := filepath.Join(dir, ".terraform")
	if err := os.MkdirAll(dotDir, 0o750); err != nil {
		t.Fatalf("creating .terraform: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dotDir, "terraform.tfstate"), []byte(recorded), 0o600); err != nil {
		t.Fatalf("writing backend record: %v", err)
	}
	return dir
}
