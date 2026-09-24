// Package state owns the canonical Terraform state format: the JSON state
// representation produced by `terraform show -json`. It consumes state input
// from files or streams and normalizes it into that format, transforming raw
// terraform.tfstate files along the way.
package state

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// DefaultFileName is the state file looked for in the current working
// directory when no explicit source is provided.
const DefaultFileName = "state.json"

// RawFileName is the default name of a raw local Terraform state file, also
// looked for in the current working directory.
const RawFileName = "terraform.tfstate"

// Read consumes Terraform state JSON from r and normalizes it.
func Read(r io.Reader) ([]byte, error) {
	content, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("reading state input: %w", err)
	}
	return Normalize(content)
}

// ReadFile consumes Terraform state JSON from a file and normalizes it.
func ReadFile(path string) ([]byte, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading state file: %w", err)
	}
	return Normalize(content)
}

// Normalize validates state input and returns it in the canonical format:
// the JSON state representation produced by `terraform show -json`. Raw
// terraform.tfstate content is transformed into that representation.
func Normalize(content []byte) ([]byte, error) {
	content = bytes.TrimSpace(content)
	if len(content) == 0 {
		return nil, fmt.Errorf("state input is empty")
	}

	var probe struct {
		// State representation markers.
		FormatVersion   string          `json:"format_version"`
		Values          json.RawMessage `json:"values"`
		ResourceChanges json.RawMessage `json:"resource_changes"`

		// Raw terraform.tfstate markers.
		Version json.RawMessage `json:"version"`
		Lineage string          `json:"lineage"`
	}
	if err := json.Unmarshal(content, &probe); err != nil {
		return nil, errNotState()
	}

	// Already in the canonical representation format.
	if probe.FormatVersion != "" {
		if probe.ResourceChanges != nil {
			return nil, fmt.Errorf(
				"input looks like Terraform plan JSON, not state; did you mean to run:\n" +
					"  terraform show -json plan.out | tiv plan")
		}
		if probe.Values == nil {
			return nil, fmt.Errorf("state JSON contains no values; the state appears to be empty")
		}
		return content, nil
	}

	// Raw terraform.tfstate content gets transformed.
	if probe.Lineage != "" || probe.Version != nil {
		if err := checkRawVersion(probe.Version); err != nil {
			return nil, err
		}
		return transformRaw(content)
	}

	return nil, errNotState()
}

// rawStateVersion is the raw state format tiv understands: version 4,
// written by Terraform 0.12 and later. Older formats keep resources in a
// different structure and would otherwise produce an empty report.
const rawStateVersion = 4

// checkRawVersion rejects raw state content whose format version is not the
// current one.
func checkRawVersion(raw json.RawMessage) error {
	if raw == nil {
		return nil
	}
	var version int
	if err := json.Unmarshal(raw, &version); err != nil {
		return errNotState()
	}

	switch {
	case version < rawStateVersion:
		return fmt.Errorf("state was written by Terraform older than 0.12; tiv only supports Terraform 0.12 and later")
	case version > rawStateVersion:
		return fmt.Errorf(
			"state format version %d is newer than this build of tiv understands; update tiv", version)
	}
	return nil
}

// Meta describes provenance details of state input, useful for reporting
// where state came from. Serial and Lineage are only present in raw
// terraform.tfstate content.
type Meta struct {
	// Raw reports whether the content was a raw terraform.tfstate file
	// rather than the `terraform show -json` representation.
	Raw              bool   `json:"raw"`
	Serial           uint64 `json:"serial,omitempty"`
	Lineage          string `json:"lineage,omitempty"`
	TerraformVersion string `json:"terraform_version,omitempty"`
}

// Probe inspects state input (before normalization) and reports its
// provenance details. It never fails. Unknown input yields a zero Meta.
func Probe(content []byte) Meta {
	var probe struct {
		FormatVersion    string `json:"format_version"`
		TerraformVersion string `json:"terraform_version"`
		Serial           uint64 `json:"serial"`
		Lineage          string `json:"lineage"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(content), &probe); err != nil {
		return Meta{}
	}

	return Meta{
		Raw:              probe.FormatVersion == "" && probe.Lineage != "",
		Serial:           probe.Serial,
		Lineage:          probe.Lineage,
		TerraformVersion: probe.TerraformVersion,
	}
}

func errNotState() error {
	return fmt.Errorf(
		"input is not Terraform state JSON; generate it with:\n" +
			"  terraform show -json > state.json\n" +
			"or pipe it directly:\n" +
			"  terraform show -json | tiv state")
}

// rawState models the parts of a raw terraform.tfstate file (state format
// version 4) needed to build the canonical representation.
type rawState struct {
	TerraformVersion string               `json:"terraform_version"`
	Resources        []rawResource        `json:"resources"`
	Outputs          map[string]rawOutput `json:"outputs"`
}

type rawResource struct {
	Module    string        `json:"module"`
	Mode      string        `json:"mode"`
	Type      string        `json:"type"`
	Name      string        `json:"name"`
	Provider  string        `json:"provider"`
	Instances []rawInstance `json:"instances"`
}

type rawInstance struct {
	IndexKey            any             `json:"index_key"`
	Attributes          map[string]any  `json:"attributes"`
	SensitiveAttributes []sensitivePath `json:"sensitive_attributes"`
	Dependencies        []string        `json:"dependencies"`
}

type rawOutput struct {
	Value     any  `json:"value"`
	Sensitive bool `json:"sensitive"`
}

// sensitivePath is one entry in a raw instance's sensitive_attributes list:
// an ordered walk from the attribute root to a sensitive leaf.
type sensitivePath []sensitiveStep

// sensitiveStep is one step within a sensitivePath. Terraform emits two
// kinds: `get_attr` (Value is a JSON string naming an attribute) and
// `index` (Value is the collection key, typically a string or number).
type sensitiveStep struct {
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value"`
}

const (
	sensitiveGetAttr = "get_attr"
)

// repResource is a resource in the state representation format.
type repResource struct {
	Address         string         `json:"address"`
	Mode            string         `json:"mode"`
	Type            string         `json:"type"`
	Name            string         `json:"name"`
	Index           any            `json:"index,omitempty"`
	ProviderName    string         `json:"provider_name"`
	Values          map[string]any `json:"values"`
	SensitiveValues map[string]any `json:"sensitive_values,omitempty"`
	DependsOn       []string       `json:"depends_on,omitempty"`
}

// transformRaw converts raw terraform.tfstate content into the canonical
// state representation format. Resources from child modules are flattened
// into the root module, keeping their full address.
func transformRaw(content []byte) ([]byte, error) {
	var raw rawState
	if err := json.Unmarshal(content, &raw); err != nil {
		return nil, fmt.Errorf("parsing raw Terraform state: %w", err)
	}

	resources := make([]repResource, 0)
	for _, r := range raw.Resources {
		base := r.Type + "." + r.Name
		if r.Mode == "data" {
			base = "data." + base
		}
		if r.Module != "" {
			base = r.Module + "." + base
		}

		for _, inst := range r.Instances {
			address := base
			if inst.IndexKey != nil {
				address = base + "[" + indexKey(inst.IndexKey) + "]"
			}

			resources = append(resources, repResource{
				Address:         address,
				Mode:            r.Mode,
				Type:            r.Type,
				Name:            r.Name,
				Index:           inst.IndexKey,
				ProviderName:    providerName(r.Provider),
				Values:          inst.Attributes,
				SensitiveValues: buildSensitiveValues(inst.SensitiveAttributes, inst.Attributes),
				DependsOn:       inst.Dependencies,
			})
		}
	}

	outputs := map[string]any{}
	for name, output := range raw.Outputs {
		outputs[name] = map[string]any{
			"value":     output.Value,
			"sensitive": output.Sensitive,
		}
	}

	rep := map[string]any{
		"format_version":    "1.0",
		"terraform_version": raw.TerraformVersion,
		"values": map[string]any{
			"outputs": outputs,
			"root_module": map[string]any{
				"resources": resources,
			},
		},
	}

	out, err := json.Marshal(rep)
	if err != nil {
		return nil, fmt.Errorf("encoding state representation: %w", err)
	}
	return out, nil
}

// indexKey spells an instance key the way Terraform does in an address: a
// for_each string key is quoted, a count index is not. Anything else would
// fail to match depends_on entries, graph node IDs and plan addresses.
func indexKey(key any) string {
	if s, ok := key.(string); ok {
		return strconv.Quote(s)
	}
	return fmt.Sprintf("%v", key)
}

// providerName extracts the provider source address from a raw state
// provider string such as `provider["registry.terraform.io/hashicorp/aws"]`.
func providerName(provider string) string {
	start := strings.Index(provider, `["`)
	end := strings.LastIndex(provider, `"]`)
	if start == -1 || end == -1 || start+2 > end {
		return provider
	}
	return provider[start+2 : end]
}

// buildSensitiveValues converts the raw sensitive_attributes list into the
// sensitive_values tree that `terraform show -json` emits: a structure
// mirroring the attribute shape with `true` at each sensitive leaf.
//
// Each path is walked step-by-step against the attributes. Pure get_attr
// chains descending through object attributes are mirrored exactly. Any
// step that cannot be resolved cleanly (an index into a list, a missing
// attribute, a type mismatch) falls back to marking the top-level
// attribute wholly sensitive. Masking too much is safe; too little is not.
func buildSensitiveValues(paths []sensitivePath, attrs map[string]any) map[string]any {
	if len(paths) == 0 {
		return nil
	}
	tree := map[string]any{}
	for _, path := range paths {
		markSensitivePath(tree, attrs, path)
	}
	if len(tree) == 0 {
		return nil
	}
	return tree
}

// markSensitivePath places `true` markers into tree for one sensitive
// path, using attrs to keep the sensitive-values tree shaped the same as
// the attribute tree.
func markSensitivePath(tree, attrs map[string]any, path sensitivePath) {
	if len(path) == 0 {
		return
	}
	firstName, ok := getAttrName(path[0])
	if !ok {
		// Terraform state paths always begin with get_attr against the
		// attribute map. Anything else is malformed; skip it.
		return
	}
	// A branch already flagged fully sensitive cannot be refined by a
	// deeper path on the same branch.
	if existing, isBool := tree[firstName].(bool); isBool && existing {
		return
	}
	child, exists := attrs[firstName]
	if !exists || len(path) == 1 {
		tree[firstName] = true
		return
	}
	if !descendSensitive(tree, firstName, child, path[1:]) {
		tree[firstName] = true
	}
}

// descendSensitive follows the remaining path steps, mirroring the
// attribute shape into the sensitive-values tree. Returns false when a
// step can't be resolved cleanly and the caller should fall back to
// masking a wider subtree.
func descendSensitive(parent map[string]any, key string, child any, rest sensitivePath) bool {
	if len(rest) == 0 {
		parent[key] = true
		return true
	}
	step := rest[0]
	// Only descend through get_attr into an object attribute. Index steps
	// (list/map indices) and non-object children fall back to the
	// safe-superset mask handled by the caller.
	if step.Type != sensitiveGetAttr {
		return false
	}
	childMap, isMap := child.(map[string]any)
	if !isMap {
		return false
	}
	name, ok := getAttrName(step)
	if !ok {
		return false
	}
	nested, isMap := parent[key].(map[string]any)
	if !isMap {
		nested = map[string]any{}
		parent[key] = nested
	}
	if existing, isBool := nested[name].(bool); isBool && existing {
		return true
	}
	nextChild, exists := childMap[name]
	if !exists {
		nested[name] = true
		return true
	}
	return descendSensitive(nested, name, nextChild, rest[1:])
}

// getAttrName reads the attribute name from a get_attr step. Returns
// ok=false when the step is a different kind or its value is not a JSON
// string.
func getAttrName(step sensitiveStep) (string, bool) {
	if step.Type != sensitiveGetAttr {
		return "", false
	}
	var name string
	if err := json.Unmarshal(step.Value, &name); err != nil {
		return "", false
	}
	return name, true
}
