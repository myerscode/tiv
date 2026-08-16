// Package plan owns the canonical Terraform plan format: the JSON plan
// representation produced by `terraform show -json <planfile>`. It consumes
// plan input from files or streams and normalizes it into that format.
package plan

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

// DefaultFileName is the plan file looked for in the current working
// directory when no explicit source is provided.
const DefaultFileName = "plan.json"

// Read consumes Terraform plan JSON from r and normalizes it.
func Read(r io.Reader) ([]byte, error) {
	content, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("reading plan input: %w", err)
	}
	return Normalize(content)
}

// ReadFile consumes Terraform plan JSON from a file and normalizes it.
func ReadFile(path string) ([]byte, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading plan file: %w", err)
	}
	return Normalize(content)
}

// Normalize validates that content is the JSON representation of a Terraform
// plan, as produced by `terraform show -json <planfile>`, and returns it in
// the canonical format.
func Normalize(content []byte) ([]byte, error) {
	content = bytes.TrimSpace(content)
	if len(content) == 0 {
		return nil, fmt.Errorf("plan input is empty")
	}

	var probe struct {
		FormatVersion   string          `json:"format_version"`
		Values          json.RawMessage `json:"values"`
		ResourceChanges json.RawMessage `json:"resource_changes"`
	}
	if err := json.Unmarshal(content, &probe); err != nil || probe.FormatVersion == "" {
		return nil, fmt.Errorf(
			"input is not Terraform plan JSON; generate it with:\n" +
				"  terraform plan -out=plan.out\n" +
				"  terraform show -json plan.out > plan.json\n" +
				"or pipe it directly:\n" +
				"  terraform show -json plan.out | tiv plan")
	}

	if probe.ResourceChanges == nil && probe.Values != nil {
		return nil, fmt.Errorf(
			"input looks like Terraform state JSON, not a plan; " +
				"pass a plan file to terraform show, e.g.:\n" +
				"  terraform show -json plan.out | tiv plan\n" +
				"or visualize the state instead:\n" +
				"  terraform show -json | tiv state")
	}

	return content, nil
}
