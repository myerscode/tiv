// Package terraform runs the terraform binary via hashicorp/terraform-exec
// and returns raw output. Parsing that output belongs to the plan, state,
// and graph packages.
package terraform

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/hashicorp/terraform-exec/tfexec"
)

// Runner executes terraform commands in a working directory.
type Runner struct {
	tf         *tfexec.Terraform
	execPath   string
	workingDir string
}

// New creates a Runner for workingDir, defaulting to the current working
// directory. It fails if the terraform binary is not available.
func New(workingDir string) (*Runner, error) {
	if workingDir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("resolving working directory: %w", err)
		}
		workingDir = wd
	}

	execPath, err := exec.LookPath("terraform")
	if err != nil {
		return nil, fmt.Errorf("terraform binary not found in PATH")
	}

	tf, err := tfexec.NewTerraform(workingDir, execPath)
	if err != nil {
		return nil, fmt.Errorf("initializing terraform runner: %w", err)
	}

	return &Runner{tf: tf, execPath: execPath, workingDir: workingDir}, nil
}

// ShowState runs `terraform show -json`, returning the JSON state
// representation. Terraform reads through the configured backend, so this
// covers both local and remote state.
func (r *Runner) ShowState(ctx context.Context) ([]byte, error) {
	return r.showJSON(ctx)
}

// ShowPlan runs `terraform show -json <planFile>`, returning the JSON plan
// representation of a saved plan file.
func (r *Runner) ShowPlan(ctx context.Context, planFile string) ([]byte, error) {
	return r.showJSON(ctx, planFile)
}

// showJSON returns terraform's own `show -json` output byte for byte. Decoding
// it into terraform-json's structs and encoding it again, as terraform-exec's
// Show does, would drop every field the library does not model (a plan's
// errored flag among them) and refuse a format version newer than it knows.
func (r *Runner) showJSON(ctx context.Context, args ...string) ([]byte, error) {
	//nolint:gosec // G204: the binary is terraform from PATH, the args our own plan file
	cmd := exec.CommandContext(ctx, r.execPath, append([]string{"show", "-json", "-no-color"}, args...)...)
	cmd.Dir = r.workingDir
	cmd.Env = append(os.Environ(), "TF_IN_AUTOMATION=1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("terraform show failed: %w\n%s", err, msg)
		}
		return nil, fmt.Errorf("terraform show failed: %w", err)
	}
	return out, nil
}

// PlanOptions are optional arguments passed through to `terraform plan`.
// Zero-value fields are omitted from the terraform invocation.
type PlanOptions struct {
	// Vars are -var values, e.g. "region=eu-west-1".
	Vars []string
	// VarFiles are -var-file paths.
	VarFiles []string
}

// Plan runs `terraform plan` into a temporary plan file and returns its
// JSON plan representation.
func (r *Runner) Plan(ctx context.Context, opts PlanOptions) ([]byte, error) {
	tmp, err := os.CreateTemp("", "tiv-*.tfplan")
	if err != nil {
		return nil, fmt.Errorf("creating temporary plan file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return nil, fmt.Errorf("creating temporary plan file: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // best-effort cleanup

	planOpts := []tfexec.PlanOption{tfexec.Out(tmp.Name())}
	for _, v := range opts.Vars {
		planOpts = append(planOpts, tfexec.Var(v))
	}
	for _, f := range opts.VarFiles {
		planOpts = append(planOpts, tfexec.VarFile(f))
	}

	if _, err := r.tf.Plan(ctx, planOpts...); err != nil {
		return nil, fmt.Errorf("terraform plan failed: %w", err)
	}

	return r.ShowPlan(ctx, tmp.Name())
}

// Graph runs `terraform graph`, returning raw DOT output.
func (r *Runner) Graph(ctx context.Context) ([]byte, error) {
	graph, err := r.tf.Graph(ctx)
	if err != nil {
		return nil, fmt.Errorf("terraform graph failed: %w", err)
	}
	return []byte(graph), nil
}
