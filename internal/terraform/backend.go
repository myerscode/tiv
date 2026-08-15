package terraform

import (
	"encoding/json"
	"fmt"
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
		return joinNonEmpty("s3://", str("bucket"), "/", str("key"))

	case "gcs":
		return joinNonEmpty("gs://", str("bucket"), "/", str("prefix"))

	case "azurerm":
		return joinNonEmpty("", str("storage_account_name"), "/", joinNonEmpty("", str("container_name"), "/", str("key")))

	case "remote", "cloud":
		hostname := str("hostname")
		if hostname == "" {
			hostname = "app.terraform.io"
		}
		location := joinNonEmpty("", hostname, "/", str("organization"))
		if workspaces, ok := config["workspaces"].(map[string]any); ok {
			if name, ok := workspaces["name"].(string); ok && name != "" {
				location = joinNonEmpty("", location, "/", name)
			} else if prefix, ok := workspaces["prefix"].(string); ok && prefix != "" {
				location = joinNonEmpty("", location, "/", prefix+"*")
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
		return joinNonEmpty("", str("bucket"), "/", firstNonEmpty(str("key"), str("prefix")))

	case "pg":
		return str("schema_name") // conn_str may carry credentials
	}

	return ""
}

// joinNonEmpty joins prefix+a+sep+b, dropping the separator when either
// side is empty and returning "" when both are.
func joinNonEmpty(prefix, a, sep, b string) string {
	switch {
	case a == "" && b == "":
		return ""
	case a == "":
		return prefix + b
	case b == "":
		return prefix + a
	}
	return prefix + a + sep + b
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// sensitiveConfigKeys are backend config keys whose values must never be
// displayed or serialized.
var sensitiveConfigKeys = []string{
	"secret", "password", "token", "credentials", "conn_str", "private_key", "access_key",
}

// redactConfig returns a copy of config with null values dropped and
// sensitive values replaced.
func redactConfig(config map[string]any) map[string]any {
	redacted := make(map[string]any, len(config))
	for key, value := range config {
		if value == nil {
			continue
		}

		lower := strings.ToLower(key)
		sensitive := false
		for _, marker := range sensitiveConfigKeys {
			if strings.Contains(lower, marker) {
				sensitive = true
				break
			}
		}

		if sensitive {
			redacted[key] = "(redacted)"
		} else {
			redacted[key] = value
		}
	}
	return redacted
}
