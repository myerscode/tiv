package cmd

import (
	"context"
	"fmt"

	"github.com/myerscode/tiv/internal/markdown"
	"github.com/myerscode/tiv/internal/plan"
	"github.com/myerscode/tiv/internal/terraform"
	"github.com/myerscode/tiv/internal/ui"
	"github.com/myerscode/tiv/internal/view"
	"github.com/spf13/cobra"
)

var (
	planFilePath string
	planVars     []string
	planVarFiles []string
	planFlags    reportFlags
)

var planCmd = &cobra.Command{
	Use:   "plan",
	Short: "Visualize a Terraform plan in the browser or the terminal",
	Long: "Visualize a Terraform plan in the browser: what will be added,\n" +
		"changed, and destroyed, with attribute diffs and a dependency graph.\n\n" +
		"The plan is read from (in order of precedence):\n" +
		"  1. the --plan flag\n" +
		"  2. piped stdin, e.g. terraform show -json plan.out | tiv plan\n" +
		"  3. " + plan.DefaultFileName + " in the --chdir directory (default: current)\n" +
		"  4. running terraform plan for you in the --chdir directory\n\n" +
		"Pass --console to read the report in the terminal instead of the browser.",
	RunE: func(cmd *cobra.Command, _ []string) error {
		cmd.SilenceUsage = true

		if planFlags.output != "" {
			if err := validateOutput(planFlags.output, inputFlagPath(cmd, planInput())); err != nil {
				return err
			}
		}

		report, err := resolvePlanReport(cmd.Context(), cmd)
		if err != nil {
			return err
		}

		return planFlags.present(cmd, report, markdown.Plan)
	},
}

func init() {
	planCmd.Flags().StringVar(&planFilePath, "plan", "", "path to the Terraform plan JSON file")
	planFlags.register(planCmd)
	planCmd.Flags().StringArrayVar(&planVars, "var", nil, "set a Terraform input variable, e.g. --var 'region=eu-west-1' (repeatable, passed through to terraform plan)")
	planCmd.Flags().StringArrayVar(&planVarFiles, "var-file", nil, "path to a Terraform variable file (repeatable, passed through to terraform plan)")

	rootCmd.AddCommand(planCmd)
}

// planInput describes where the plan command looks for its input.
func planInput() inputSource {
	return inputSource{noun: "plan", flag: "plan", flagPath: &planFilePath, defaults: []string{plan.DefaultFileName}}
}

// resolvePlanReport resolves the plan source and returns a report: an explicit
// --plan flag wins, then piped stdin, then the default plan file in the current
// directory, and finally running terraform ourselves. A flag, stdin or default
// file that holds a saved tiv report is reopened directly instead of being
// parsed as a plan; terraform is never run to reopen one.
func resolvePlanReport(ctx context.Context, cmd *cobra.Command) (*view.Report, error) {
	projectPath, err := projectPath(planFlags.chdir)
	if err != nil {
		return nil, err
	}

	input := planInput()
	if report, err := reportFromInput(cmd, input, projectPath, func(raw []byte) (*view.Report, error) {
		return planReportFromBytes(raw, projectPath)
	}); report != nil || err != nil {
		return report, err
	}

	runner, err := terraform.New(planFlags.chdir)
	if err != nil {
		return nil, fmt.Errorf("no plan input found and cannot run terraform: %w", err)
	}

	ui.Debug("running terraform plan", "chdir", planFlags.chdir, "vars", len(planVars), "var-files", len(planVarFiles))
	var content []byte
	err = ui.Spin(ctx, "No plan input found; running terraform plan…", func(ctx context.Context) error {
		var planErr error
		content, planErr = runner.Plan(ctx, terraform.PlanOptions{Vars: planVars, VarFiles: planVarFiles})
		return planErr
	})
	if err != nil {
		return nil, err
	}
	normalized, err := plan.Normalize(content)
	if err != nil {
		return nil, err
	}
	return view.BuildPlan(normalized, projectPath)
}

// planReportFromBytes reopens a saved tiv report when raw holds one, or else
// normalizes raw as plan JSON and builds a report from it. A saved report of
// the wrong kind is refused, naming the command that opens it.
func planReportFromBytes(raw []byte, projectPath string) (*view.Report, error) {
	if report, handled, err := reopenArtifact(raw, "plan"); handled {
		return report, err
	}
	normalized, err := plan.Normalize(raw)
	if err != nil {
		return nil, err
	}
	return view.BuildPlan(normalized, projectPath)
}
