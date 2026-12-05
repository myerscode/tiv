package terraform

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Backend describes the state backend a Terraform working directory was
// initialized with.
type Backend struct {
	// Type is the backend type, e.g. "local", "s3", "remote", "gcs".
	Type string `json:"type"`
	// Location is a human-readable pointer to where the state lives,
	// e.g. "s3://bucket/key" or a local path. Empty when unknown.
	Location string `json:"location,omitempty"`
	// Config holds the backend configuration with sensitive values
	// redacted.
	Config map[string]any `json:"config,omitempty"`
}

// DiscoverBackend reads the backend recorded by `terraform init` in
// .terraform/terraform.tfstate.
func DiscoverBackend(dir string) (*Backend, error) {
	content, err := os.ReadFile(filepath.Join(dir, ".terraform", "terraform.tfstate"))
	if err != nil {
		return nil, fmt.Errorf("no initialized backend found (has terraform init run?): %w", err)
	}

	var probe struct {
		Backend struct {
			Type   string         `json:"type"`
			Config map[string]any `json:"config"`
		} `json:"backend"`
	}
	if err := json.Unmarshal(content, &probe); err != nil || probe.Backend.Type == "" {
		return nil, fmt.Errorf("no backend recorded in .terraform/terraform.tfstate")
	}

	config := redactConfig(probe.Backend.Config)

	return &Backend{
		Type:     probe.Backend.Type,
		Location: backendLocation(probe.Backend.Type, config),
		Config:   config,
	}, nil
}

// backendLocation builds a human-readable location for common backend
// types (https://developer.hashicorp.com/terraform/language/backend).
func backendLocation(backendType string, config map[string]any) string {
	str := func(key string) string {
		if value, ok := config[key].(string); ok {
			return value
		}
		return ""
	}

	switch backendType {
	case "local":
		if path := str("path"); path != "" {
			return path
		}
		return "terraform.tfstate"

	case "s3":
		return joinNonEmpty("s3://", str("bucket"), str("key"))

	case "gcs":
		return joinNonEmpty("gs://", str("bucket"), str("prefix"))

	case "azurerm":
		return joinNonEmpty("", str("storage_account_name"), joinNonEmpty("", str("container_name"), str("key")))

	case "remote", "cloud":
		hostname := str("hostname")
		if hostname == "" {
			hostname = "app.terraform.io"
		}
		location := joinNonEmpty("", hostname, str("organization"))
		if workspaces, ok := config["workspaces"].(map[string]any); ok {
			if name, ok := workspaces["name"].(string); ok && name != "" {
				location = joinNonEmpty("", location, name)
			} else if prefix, ok := workspaces["prefix"].(string); ok && prefix != "" {
				location = joinNonEmpty("", location, prefix+"*")
			}
		}
		return location

	case "consul":
		return str("path")

	case "http":
		return str("address")

	case "kubernetes":
		if suffix := str("secret_suffix"); suffix != "" {
			return "secret tfstate-" + suffix
		}

	case "cos", "oss":
		return joinNonEmpty("", str("bucket"), firstNonEmpty(str("key"), str("prefix")))

	case "pg":
		return str("schema_name") // conn_str may carry credentials
	}

	return ""
}

// joinNonEmpty joins prefix+a+"/"+b, dropping the slash when either side
// is empty and returning "" when both are.
func joinNonEmpty(prefix, a, b string) string {
	switch {
	case a == "" && b == "":
		return ""
	case a == "":
		return prefix + b
	case b == "":
		return prefix + a
	}
	return prefix + a + "/" + b
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// displayableConfigKeys are the backend settings that name where state lives
// and how it is reached, and never hold a secret. Every other key is redacted:
// a list of what to hide misses the next credential a backend adds (GCS's
// encryption_key, say), while this list can only ever hide too much.
var displayableConfigKeys = map[string]bool{
	// local
	"path": true, "workspace_dir": true,
	// s3, gcs, cos, oss
	"bucket": true, "key": true, "region": true, "prefix": true, "encrypt": true,
	"workspace_key_prefix": true, "dynamodb_table": true, "use_lockfile": true,
	"profile": true, "role_arn": true, "kms_key_id": true,
	// azurerm
	"storage_account_name": true, "container_name": true, "resource_group_name": true,
	"subscription_id": true, "tenant_id": true, "environment": true,
	// remote, cloud
	"hostname": true, "organization": true, "workspaces": true,
	// consul, http, kubernetes, pg
	"address": true, "lock_address": true, "unlock_address": true, "scheme": true,
	"namespace": true, "secret_suffix": true, "schema_name": true,
}

// redactConfig returns a copy of config with null values dropped and every
// value that is not known to be safe replaced. A URL keeps its address but
// loses any user and password embedded in it.
func redactConfig(config map[string]any) map[string]any {
	redacted := make(map[string]any, len(config))
	for key, value := range config {
		switch {
		case value == nil:
			continue
		case !displayableConfigKeys[strings.ToLower(key)]:
			redacted[key] = "(redacted)"
		default:
			if text, ok := value.(string); ok {
				value = withoutUserinfo(text)
			}
			redacted[key] = value
		}
	}
	return redacted
}

// withoutUserinfo drops the user and password from a URL such as an http
// backend address, leaving anything that is not a URL with credentials alone.
func withoutUserinfo(text string) string {
	u, err := url.Parse(text)
	if err != nil || u.User == nil {
		return text
	}
	u.User = nil
	return u.String()
}
