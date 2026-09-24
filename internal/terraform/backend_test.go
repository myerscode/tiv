package terraform_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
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

func TestDiscoverBackend_errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		dir      func(t *testing.T) string
		wantHint string
	}{
		{
			name:     "terraform init has not run",
			dir:      func(t *testing.T) string { t.Helper(); return t.TempDir() },
			wantHint: "has terraform init run",
		},
		{
			name:     "record is not JSON",
			dir:      func(t *testing.T) string { t.Helper(); return initialisedDir(t, "not json") },
			wantHint: "no backend recorded",
		},
		{
			name: "record has no backend type",
			dir: func(t *testing.T) string {
				t.Helper()
				return initialisedDir(t, `{"version": 3, "backend": {"config": {}}}`)
			},
			wantHint: "no backend recorded",
		},
		{
			name:     "record has no backend at all",
			dir:      func(t *testing.T) string { t.Helper(); return initialisedDir(t, `{"version": 3}`) },
			wantHint: "no backend recorded",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := terraform.DiscoverBackend(tt.dir(t))
			if err == nil {
				t.Fatalf("DiscoverBackend() = %+v, want an error", got)
			}
			if !strings.Contains(err.Error(), tt.wantHint) {
				t.Errorf("error %q does not say %q", err, tt.wantHint)
			}
		})
	}
}

func TestDiscoverBackend_redaction(t *testing.T) {
	t.Parallel()

	// Every key that could carry a credential is replaced, whatever its case
	// or surrounding words; nulls are dropped; everything else is kept.
	got, err := terraform.DiscoverBackend(initialisedDir(t, `{
		"version": 3,
		"backend": {
			"type": "s3",
			"config": {
				"bucket": "brew-and-bean-state",
				"secret_key": "AKIA-nope",
				"access_key": "AKIA-nope",
				"Password": "nope",
				"api_token": "nope",
				"shared_credentials_file": "~/.aws/credentials",
				"conn_str": "postgres://user:nope@host/db",
				"private_key": "-----BEGIN",
				"workspace_key_prefix": null
			}
		}
	}`))
	if err != nil {
		t.Fatalf("DiscoverBackend() unexpected error: %v", err)
	}

	want := map[string]any{
		"bucket":                  "brew-and-bean-state",
		"secret_key":              "(redacted)",
		"access_key":              "(redacted)",
		"Password":                "(redacted)",
		"api_token":               "(redacted)",
		"shared_credentials_file": "(redacted)",
		"conn_str":                "(redacted)",
		"private_key":             "(redacted)",
	}
	if !reflect.DeepEqual(got.Config, want) {
		t.Errorf("Config =\n %#v\nwant\n %#v", got.Config, want)
	}
	for key, value := range got.Config {
		if s, ok := value.(string); ok && strings.Contains(s, "nope") {
			t.Errorf("Config[%q] = %q leaks a secret", key, s)
		}
	}
}
